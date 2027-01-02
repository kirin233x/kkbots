package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/mention"
	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

var (
	errStopped  = errors.New("用户停止")
	errShutdown = errors.New("应用退出")
	errTimeout  = errors.New("任务超时")
	errAside    = errors.New("回话超时")
)

// quiet 是 bot 表示「没什么要说」的记号。
const quiet = "[静默]"

type active struct {
	meter  string // 额度记在哪个后端的哪个账号上
	runID  string
	chatID string
	botID  string
	taskID string
	cancel context.CancelCauseFunc
	token  string
	text   strings.Builder
	parts  []string
	follow chan backend.Followup
	dirty  bool
	group  bool
	steps  []ActivityStep
	doing  string
	seq    int64 // 这次带给 bot 的最后一条消息

	waiting int // 正在等用户批准的请求数
	worked  time.Duration
	touched map[string]bool // 本次用命令建过或更新过的任务
	woke    map[string]bool // 本次已经派了活的 bot
	asked   bool            // 本次问过用户问题

	msg     *model.Message // 正在写的那条，位置从第一个字起就定了
	said    []saying       // 已经发出去的每一段
	replyTo string         // 现在回的是用户的哪条消息
	greet   bool           // 还没跟用户打招呼，不让动手
	hello   bool           // 第一段话是回用户的，后台任务的也要马上发出去
	nudged  time.Time      // 什么时候提醒过它先开口
	nudges  int            // 提醒了几个操作
	took    []int64        // 中途带给它的追问
	held    []string       // 后台任务做的过程中说的，做完一起发
	aside   bool           // 抽空回话的小窗口
	told    []*told        // 中途转给这个任务的话

	snap     sync.Mutex     // 留底时别的动手请求等着
	before   []model.Change // 第一次动手前的样子
	changes  []model.Change // 这一轮改了什么
	compared bool           // 算出来了
	outer    bool           // 动过文件以外的东西：推送、提权、外部工具
	mixed    bool           // 别的成员也在同一个目录里改
	dir      string         // 实际在哪里干活
	origin   string         // 有独立副本时，原来的仓库
}

func (a *active) stream() Stream {
	return Stream{RunID: a.runID, ChatID: a.chatID, BotID: a.botID, TaskID: a.taskID, Text: a.visible(a.text.String()), Activity: a.doing}
}

// nothing 说确实什么文件都没改。算不准的不算。
func (a *active) nothing() bool {
	if !a.compared || len(a.changes) > 0 || a.outer {
		return false
	}
	for _, x := range a.before {
		if x.Dir == "" {
			return false
		}
	}
	return true
}

func (a *active) liveStream() Stream {
	s := a.stream()
	s.Steps = slices.Clone(a.steps)
	if a.taskID == "" {
		s.Text = ""
	}
	if a.msg != nil {
		s.MsgID, s.Text = a.msg.ID, a.now()
	}
	return s
}

// tick 每 100 毫秒合并推送一次流式输出，并累计任务用时。
func (c *Core) tick() {
	defer c.wg.Done()
	const step = 100 * time.Millisecond
	t := time.NewTicker(step)
	defer t.Stop()
	for n := 0; ; n++ {
		if n%50 == 0 || c.opt.Now != nil { // 5 秒看一次有没有到点的
			c.due()
			c.nightly()
			if n%36000 == 0 {
				c.forgetOld()
			}
			c.looking()
		}
		select {
		case <-c.stop:
			return
		case <-t.C:
		}
		c.openSayings(n%10 == 0)
		if n%10 == 0 {
			c.overdue()
			c.carryOn()
		}
		c.mu.Lock()
		limit := time.Duration(c.settings.TimeoutMinutes) * c.opt.Minute
		for _, a := range c.active {
			if a.dirty {
				a.dirty = false
				s := a.liveStream()
				c.emit(Event{Type: "stream", Stream: &s})
			}
			if a.taskID != "" && a.waiting == 0 {
				a.worked += step
				if limit > 0 && a.worked >= limit {
					a.cancel(errTimeout)
				}
			}
		}
		c.mu.Unlock()
	}
}

func (c *Core) root(b *batch, id, chat string) *model.Root {
	r := c.roots[id]
	if r == nil {
		r = &model.Root{ID: id, ChatID: chat, Limit: c.settings.ChainLimit}
		c.roots[id] = r
		b.put("root", id, r)
	}
	return r
}

// enqueue 记一次叫醒。同一个 bot 在同一会话里还没开工的聊天叫醒会合并。
func (c *Core) enqueue(b *batch, r *model.Run) *model.Run {
	if r.Kind != model.TaskRun && r.Kind != model.AsideRun && r.Status != model.Held {
		for _, q := range c.runs {
			if q.Status == model.Queued && q.Kind != model.TaskRun && q.Kind != model.AsideRun && q.BotID == r.BotID && q.ChatID == r.ChatID {
				q.RootID, q.Trigger, q.Note = r.RootID, r.Trigger, join(q.Note, r.Note)
				q.Asks = nil
				if len(r.Asks) > 0 {
					q.Asks = r.Asks
				}
				if r.Kind == model.ReportRun {
					q.Kind = r.Kind
				}
				b.put("run", q.ID, q)
				return q
			}
		}
	}
	if r.Status == "" {
		r.Status = model.Queued
	}
	if r.ID == "" {
		r.ID = newID("run")
	}
	c.order++
	r.Order, r.Created = c.order, time.Now()
	c.runs[r.ID] = r
	b.put("run", r.ID, r)
	return r
}

// wake 是由 bot 引起的叫醒（点名、派活、交回结果），受上限约束。by 是引起它的 bot。
func (c *Core) wake(b *batch, by string, r *model.Run) {
	root := c.root(b, r.RootID, r.ChatID)
	if root.Stopped {
		return
	}
	root.Count++
	b.put("root", root.ID, root)
	if limit := root.Limit; root.Count <= limit || c.away(r.ChatID) != nil && root.Count <= trustChain {
		c.enqueue(b, r)
		return
	}
	r.Status = model.Held
	c.enqueue(b, r)
	if root.Card != "" && c.cards[root.Card] != nil {
		return
	}
	m := c.message(r.ChatID, by, model.Limit, "")
	m.RootID = root.ID
	m.Card = &model.Card{
		Title:  fmt.Sprintf("成员之间已经互相叫了 %d 次，先停下来问你", root.Limit),
		Detail: fmt.Sprintf("接下来想叫「%s」。继续会再放行 %d 次。", c.botName(r.BotID), c.settings.ChainLimit),
	}
	root.Card = m.ID
	c.addCard(b, m, "decide")
}

func (c *Core) sessionKey(r *model.Run) string {
	if r.Kind == model.AsideRun {
		return "aside:" + r.ChatID + ":" + r.BotID // 不存，只用来排队
	}
	if t := c.tasks[r.TaskID]; t != nil {
		return t.Session
	}
	return chatKey(r.ChatID, r.BotID)
}

func chatKey(chat, bot string) string { return "chat:" + chat + ":" + bot }

func overlap(a, b string) bool {
	in := func(p, dir string) bool {
		r, err := filepath.Rel(dir, p)
		return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
	}
	return in(a, b) || in(b, a)
}

// schedule 挑能开工的叫醒：同一会话串行；任务受并发上限约束。
// 有独立副本的任务互不影响，直接在工作目录里做的，同一个目录要串行。
func (c *Core) schedule(b *batch) {
	busy := map[string]bool{}
	var dirs []string
	tasks := 0
	var queued []*model.Run
	for _, r := range c.runs {
		switch r.Status {
		case model.Queued:
			queued = append(queued, r)
		case model.Running:
			busy[c.sessionKey(r)] = true
			if r.Kind == model.TaskRun {
				tasks++
				if bot := c.bots[r.BotID]; bot != nil && !c.isolated(bot, c.tasks[r.TaskID]) {
					dirs = append(dirs, bot.Workdir)
				}
			}
		}
	}
	// 刚结束状态还没清掉的进程也占着会话。
	for _, a := range c.active {
		if r := c.runs[a.runID]; r != nil {
			busy[c.sessionKey(r)] = true
		}
	}
	sort.Slice(queued, func(i, j int) bool { return queued[i].Order < queued[j].Order })
	for _, r := range queued {
		bot, chat, task := c.bots[r.BotID], c.chats[r.ChatID], c.tasks[r.TaskID]
		if bot == nil || chat == nil || r.TaskID != "" && task == nil {
			r.Status = model.Stopped
			b.put("run", r.ID, r)
			continue
		}
		key := c.sessionKey(r)
		if busy[key] || r.After.After(c.now()) {
			continue
		}
		if r.Kind == model.TaskRun {
			alone := !c.isolated(bot, task)
			if tasks >= max(c.settings.Concurrency, 1) || alone && slices.ContainsFunc(dirs, func(d string) bool { return overlap(d, bot.Workdir) }) || c.merging[task.ID] {
				continue
			}
			tasks++
			if alone {
				dirs = append(dirs, bot.Workdir)
			}
		}
		busy[key] = true
		c.begin(b, r, bot, chat, task)
	}
}

// begin 把叫醒标为运行中。进程在记录写进数据库之后才启动。
func (c *Core) begin(b *batch, r *model.Run, bot *model.Bot, chat *model.Chat, task *model.Task) {
	r.Status, r.Started, r.Activity = model.Running, time.Now(), ""
	b.put("run", r.ID, r)
	if task != nil {
		task.LastRun = r.ID
		c.setStatus(b, task, model.Doing)
		b.put("task", task.ID, task)
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	a := &active{follow: make(chan backend.Followup, 16), runID: r.ID, chatID: r.ChatID, botID: r.BotID, taskID: r.TaskID, cancel: cancel, token: newID("") + newID(""),
		touched: map[string]bool{}, woke: map[string]bool{}, before: r.Before, dir: bot.Workdir}
	a.group = chat.Kind == model.Group
	for _, id := range r.Following {
		a.woke[id] = true
	}
	if r.Trigger != "" && r.Trigger == r.RootID { // 用户直接叫的
		a.replyTo = r.Trigger
		r.Greet = r.Greet || r.Kind == model.ChatRun && len(r.Asks) == 0
	}
	r.Greet = r.Greet && r.Attempt == 0
	a.hello = r.Greet
	if be := c.opt.Backends[bot.Backend]; be != nil && !be.Info().Curt {
		a.greet = r.Greet
	}
	c.active[r.ID] = a

	if a.aside = r.Kind == model.AsideRun; a.aside {
		time.AfterFunc(asideLimit, func() { cancel(errAside) })
	}
	key := c.sessionKey(r)
	s := c.sessions[key]
	if s == nil {
		s = &session{Key: key}
		if !a.aside {
			c.sessions[key] = s
		}
	}
	// 换了后端或工作目录，原来的会话接不上了。
	place := bot.Workdir
	copied := c.isolated(bot, task)
	if copied {
		place = c.copyRoot(task)
	}
	if s.Backend != bot.Backend || s.Workdir != place {
		s.Backend, s.Workdir, s.ID, s.Cursor = bot.Backend, place, "", s.Floor
		s.Took = nil
		if !a.aside {
			b.put("session", key, s)
		}
	}
	sessionID, cursor, took := s.ID, s.Cursor, slices.Clone(s.Took)
	be := c.opt.Backends[bot.Backend]
	run := *r
	botCopy, chatCopy := *bot, *chat
	chatCopy.Members = slices.Clone(chat.Members)
	req := backend.Request{
		SessionID: sessionID, Model: bot.Model, Effort: bot.Effort, Workdir: bot.Workdir, Dirs: []string{c.botDir(bot.ID)},
		Auto: c.settings.PermissionMode == "auto" && c.away(chat.ID) == nil, // 放手时应用自己把关，不让后端停下来问
		Env: append(c.envFor(bot.Backend),
			// 变量名不能带 TOKEN、KEY 之类的字样，有的后端会把它们从子进程里去掉。
			"KKBOTS_URL="+c.opt.ToolURL, "KKBOTS_TICKET="+a.token, "KKBOTS_BIN="+c.opt.ToolBin),
	}
	req.Followups = a.follow
	a.meter = c.quotaKey(bot.Backend)
	req.Binary = c.settings.Paths[bot.Backend]
	c.wg.Add(1)
	b.after = append(b.after, func() {
		go func() {
			defer c.wg.Done()
			var res backend.Result
			if copied {
				dir, err := c.prepare(ctx, a, botCopy)
				if cause := context.Cause(ctx); cause != nil {
					c.finish(a, res, cause, cause)
					return
				}
				if err != nil { // 建不了副本，回去排队，改成直接在原目录做
					cancel(nil)
					c.fallback(a, err)
					return
				}
				botCopy.Workdir, req.Workdir = dir, dir
			}
			if a.aside {
				res, err := c.runAside(ctx, a, run, botCopy, chatCopy, be, req)
				cause := context.Cause(ctx)
				cancel(nil)
				c.finish(a, res, err, cause)
				return
			}
			// 构造上下文要读数据库，放在锁外的协程里做。
			prompt, trigger, seq, err := c.buildPrompt(run, botCopy, chatCopy, cursor, took, sessionID == "")
			if err == nil {
				err = c.ensureDirs(botCopy)
			}
			switch {
			case err != nil:
			case be == nil:
				err = fmt.Errorf("没有叫 %q 的后端", botCopy.Backend)
			default:
				c.mu.Lock()
				a.seq = seq
				req.SystemPrompt = c.systemPrompt(botCopy, chatCopy)
				c.mu.Unlock()
				req.Prompt, req.Trigger, req.Images = prompt, trigger, c.triggerImages(run)
				c.log(a.runID, "提示词\n"+prompt)
				res, err = be.Run(ctx, req, &observer{c: c, a: a, ctx: ctx, bot: botCopy})
			}
			cause := context.Cause(ctx)
			cancel(nil)
			if !errors.Is(cause, errShutdown) {
				c.compare(a)
			}
			c.finish(a, res, err, cause)
		}()
	})
}

// triggerImages 是叫醒它的那条消息里的图片。
func (c *Core) triggerImages(r model.Run) []string {
	if r.Trigger == "" {
		return nil
	}
	m, err := c.st.Message(r.Trigger)
	if err != nil {
		return nil
	}
	return c.images(m.Files)
}

func (c *Core) log(run, line string) {
	if err := c.st.AddLog(run, line); err != nil {
		log.Printf("写日志失败: %v", err)
	}
}

// observer 接收一次运行里发生的事。
type observer struct {
	c   *Core
	a   *active
	ctx context.Context
	bot model.Bot
}

func (o *observer) Session(id string) {
	_ = o.c.do(func(b *batch) error {
		r := o.c.runs[o.a.runID]
		if r == nil {
			return nil
		}
		key := o.c.sessionKey(r)
		if s := o.c.sessions[key]; s != nil && s.ID != id {
			s.ID = id
			b.put("session", key, s)
		}
		return nil
	})
}

func (o *observer) Delta(text string) {
	o.c.mu.Lock()
	defer o.c.mu.Unlock()
	o.a.doing = ""
	o.a.text.WriteString(text)
	if text != "" {
		o.a.progress("回复")
	}
	o.a.dirty = true
}

func (o *observer) Reset() {
	_ = o.c.do(func(b *batch) error {
		o.c.endSaying(b, o.a, "", false)
		o.a.text.Reset()
		if o.a.nudges > 0 {
			o.a.greet = false // 提醒过了，不再拦第二次
		}
		if o.a.doing == "" {
			o.a.doing = "在想"
		}
		o.a.dirty = true
		return nil
	})
}

func (o *observer) Log(line string) {
	if strings.HasPrefix(line, "结果 ") {
		o.c.mu.Lock()
		o.a.progress("收到工具结果")
		o.c.mu.Unlock()
	}
	o.c.log(o.a.runID, line)
}

func (o *observer) env() policy.Env {
	return policy.Env{Workdir: o.bot.Workdir, Origin: o.a.origin, DataDir: o.c.opt.DataDir, BotDir: o.c.botDir(o.bot.ID), Home: homeOf(o.c.opt.BaseEnv), Temp: tempOf(o.c.opt.BaseEnv), ToolBin: o.c.opt.ToolBin}
}

// short 把活动那一行里的长路径缩短。
func (o *observer) short(line string) string {
	line = strings.ReplaceAll(line, o.bot.Workdir+string(filepath.Separator), "")
	if home := homeOf(o.c.opt.BaseEnv); home != "" {
		line = strings.ReplaceAll(line, home+string(filepath.Separator), "~"+string(filepath.Separator))
	}
	return line
}

func (o *observer) Check(call policy.Call) policy.Verdict {
	if o.a.aside {
		return o.glance(call)
	}
	if why := o.c.manners(o.a, call); why != "" {
		o.c.log(o.a.runID, policy.Describe(call)+"（先让它回用户一句）")
		return policy.Verdict{Action: policy.Deny, Reason: why}
	}
	first := policy.Check(call, o.env())
	v, _ := o.c.pass(o.a, call, o.relax(first))
	line := policy.Describe(call)
	if v.Action == policy.Deny {
		line += "（已拒绝：" + v.Reason + "）"
	}
	o.c.log(o.a.runID, line)
	if v.Action != policy.Deny && (first.Action == policy.Ask || policy.Outside(call) || v.Mutates && policy.Beyond(call, o.env())) {
		o.c.mu.Lock()
		o.a.outer = true
		o.c.mu.Unlock()
	}
	// 授权时也可能改东西，一并留底。
	if v.Mutates && v.Action != policy.Deny || v.Action == policy.Ask {
		o.c.remember(o.a)
	}
	_ = o.c.do(func(b *batch) error {
		o.a.doing, o.a.dirty = o.short(policy.Describe(call)), true
		if v.Action == policy.Allow {
			o.a.progress(toolAction(line))
		} else if v.Action == policy.Deny {
			o.a.progress("操作被拒绝")
		}
		if v.Action == policy.Allow && v.Mutates && !call.Hold {
			o.c.markChanged(b, o.a.runID)
		}
		return nil
	})
	return v
}

// markChanged 马上落库，应用中途退出也记得改过东西。
func (c *Core) markChanged(b *batch, runID string) {
	r := c.runs[runID]
	if r == nil || r.Changed {
		return
	}
	r.Changed = true
	b.put("run", r.ID, r)
	if t := c.tasks[r.TaskID]; t != nil {
		t.Changed = true
		b.put("task", t.ID, t)
	}
}

type decision struct {
	ok   bool
	note string
}

func (o *observer) Confirm(ctx context.Context, call policy.Call, v policy.Verdict) (bool, string) {
	c := o.c
	c.mu.Lock()
	off := c.away(o.a.chatID) != nil
	c.mu.Unlock()
	if off && v.Category == "" { // 后端自己想问的，用户已经放手了
		return true, ""
	}
	if w, ok := c.pass(o.a, call, v); ok {
		return w.Action == policy.Allow, w.Reason
	}
	ch := make(chan decision, 1)
	dir := o.place()
	var id string
	err := c.do(func(b *batch) error {
		if c.active[o.a.runID] != o.a || context.Cause(o.ctx) != nil {
			return errStopped
		}
		detail := call.Command
		if detail == "" {
			detail = call.Path
		}
		m := c.message(o.a.chatID, o.a.botID, model.Permission, "")
		m.RunID, m.TaskID = o.a.runID, o.a.taskID
		if r := c.runs[o.a.runID]; r != nil {
			m.RootID = r.RootID
		}
		m.Card = &model.Card{Title: "想要" + v.Category, Detail: detail, Category: v.Category}
		id = m.ID
		m.Card.Always = always(v.Asks)
		c.pending[id], c.asks[id] = ch, &asking{dir, v.Asks}
		o.a.waiting++
		o.a.progress("请求授权")
		if t := c.tasks[o.a.taskID]; t != nil {
			c.setStatus(b, t, model.Waiting)
		}
		c.addCard(b, m, "decide")
		return nil
	})
	if err != nil {
		return false, ""
	}
	var d decision
	select {
	case d = <-ch:
	case <-ctx.Done():
	case <-o.ctx.Done():
	}
	_ = c.do(func(b *batch) error {
		delete(c.pending, id)
		delete(c.asks, id)
		c.closeCard(b, id, model.CardExpired, "") // 还没回答就结束了
		o.a.waiting--
		if d.ok {
			o.a.progress("已获授权")
			o.a.progress(toolAction(policy.Describe(call)))
		} else if context.Cause(o.ctx) == nil && ctx.Err() == nil {
			o.a.progress("操作被拒绝")
		}
		if t := c.tasks[o.a.taskID]; t != nil && c.active[o.a.runID] == o.a && o.a.waiting == 0 && t.Status == model.Waiting && context.Cause(o.ctx) == nil {
			c.setStatus(b, t, model.Doing)
		}
		if d.ok && v.Mutates {
			c.markChanged(b, o.a.runID)
		}
		return nil
	})
	c.log(o.a.runID, fmt.Sprintf("用户%s：%s %s", map[bool]string{true: "允许", false: "拒绝"}[d.ok], v.Category, d.note))
	return d.ok, d.note
}

func (c *Core) setStatus(b *batch, t *model.Task, s model.TaskStatus) {
	t.Status, t.Updated = s, time.Now()
	b.put("task", t.ID, t)
}

// finish 在后端返回后收尾。回复、任务状态、下一批叫醒一起写入。
func (c *Core) finish(a *active, res backend.Result, err error, cause error) {
	if err != nil && cause == nil {
		c.log(a.runID, "出错 "+err.Error())
	}
	_ = c.do(func(b *batch) error {
		delete(c.active, a.runID)
		r := c.runs[a.runID]
		if r == nil { // bot 或会话已经删了
			return nil
		}
		for _, card := range c.cardList() {
			if card.RunID == r.ID && card.Kind == model.Permission {
				c.closeCard(b, card.ID, model.CardExpired, "")
			}
		}
		if err != nil && !a.aside {
			c.endSaying(b, a, "", false) // 说到一半停了，说过的留着
		}
		r.Ended, r.Activity = time.Now(), ""
		b.put("run", r.ID, r)
		c.spend(b, r.BotID, res.Tokens)
		if a.aside {
			c.finishAside(b, a, r, res, err, cause)
			return nil
		}
		t := c.tasks[r.TaskID]
		if len(a.changes) > 0 {
			r.Changed = true
			if t != nil {
				t.Changed = true
				c.record(t, a.changes)
				b.put("task", t.ID, t)
			}
		}
		// 每个目录都留了底、比过了，一个文件都没变，就没什么要验收的。
		if a.nothing() {
			r.Changed = false
			if t != nil && len(t.Changes) == 0 {
				t.Changed = false
			}
		}
		if t != nil && t.Copy != nil && a.compared && len(a.changes) == 0 {
			t.Changes = nil // 改了又改回去了
		}
		if t != nil && t.Copy != nil && !a.compared && !errors.Is(cause, errShutdown) {
			t.Changed = true // 算不出改了什么，不能当作没改
		}
		switch {
		case errors.Is(cause, errShutdown):
			r.Status = model.Interrupted
		case errors.Is(cause, errStopped):
			r.Status = model.Stopped
			if t != nil && (t.Status == model.Doing || t.Status == model.Waiting) {
				c.setStatus(b, t, model.Todo)
				t.Note = stoppedNote
				c.report(b, t)
			}
			if t == nil && len(a.changes) > 0 && c.chats[r.ChatID] != nil {
				// 停下来之前已经改了东西，也要让用户看到，能退回来。
				c.autoTask(b, a, r, "停下来之前改的，可能没做完。")
			}
		case errors.Is(cause, errTimeout):
			r.Status = model.Stopped
			if t != nil && !c.retry(b, r, t, "") {
				c.setStatus(b, t, model.Waiting)
				m := c.message(r.ChatID, r.BotID, model.Timeout, "")
				m.TaskID, m.RunID, m.RootID = t.ID, r.ID, r.RootID
				m.Card = &model.Card{Title: fmt.Sprintf("任务 #%d 已经跑了 %d 分钟，要继续吗？", t.Num, c.settings.TimeoutMinutes), Detail: t.Title}
				c.addCard(b, m, "decide")
			}
		case err != nil:
			r.Changes = a.changes
			c.fail(b, r, t, err)
		default:
			c.succeed(b, a, r, t, res)
			c.unheard(b, a, t)
		}
		c.recordEnd(r, a)
		if boss := r.Watcher; boss != "" && cause == nil && c.bots[boss] != nil && c.chats[r.ChatID] != nil && c.chats[r.ChatID].Leader == boss && (t == nil || t.Creator != boss) {
			note := c.botName(r.BotID) + " 这轮已有回复。请根据最新群消息简短汇报进展，未验收的不要说完成，不要重复派活。"
			if err != nil {
				note = c.botName(r.BotID) + " 执行失败，请通知用户。"
			}
			c.wake(b, r.BotID, &model.Run{BotID: boss, ChatID: r.ChatID, RootID: r.RootID, Kind: model.ReportRun, Note: note})
		}
		return nil
	})
}

func (c *Core) fail(b *batch, r *model.Run, t *model.Task, err error) {
	r.Status, r.Error = model.Failed, err.Error()
	if c.retry(b, r, t, err.Error()) {
		return
	}
	m := c.message(r.ChatID, r.BotID, model.Timeout, "")
	m.RunID, m.RootID = r.ID, r.RootID
	m.Card = &model.Card{Title: "这次没跑成，要重试吗？", Detail: err.Error(), Category: "error"}
	if t != nil {
		m.TaskID = t.ID
		c.setStatus(b, t, model.Waiting)
		t.Note = "出错了：" + err.Error()
	}
	c.addCard(b, m, "error")
	if t != nil {
		c.report(b, t)
	}
}

func (c *Core) succeed(b *batch, a *active, r *model.Run, t *model.Task, res backend.Result) {
	r.Status = model.Finished
	if s := c.sessions[c.sessionKey(r)]; s != nil {
		s.Cursor = max(s.Cursor, a.seq)
		s.Took = slices.DeleteFunc(append(s.Took, a.took...), func(q int64) bool { return q <= s.Cursor })
		b.put("session", s.Key, s)
	}
	text := strings.TrimSpace(res.Text)
	if strings.Trim(text, " 。.") == quiet {
		text = ""
	}
	chat := c.chats[r.ChatID]
	root := c.root(b, r.RootID, r.ChatID)

	// 用户看到的是整条回复，点名和结果都以它为准，不能只看最后一段。
	c.endSaying(b, a, text, true)
	if text == "" {
		text = a.visible("")
	}
	// 回复里点名别人，就把对方叫起来。@所有人 不触发任何人。
	if chat.Kind == model.Group && !root.Stopped {
		for _, x := range a.said {
			for _, id := range mention.Parse(x.text, c.members(chat)).IDs {
				if id != r.BotID && !a.woke[id] {
					a.woke[id] = true
					c.wake(b, r.BotID, &model.Run{BotID: id, ChatID: r.ChatID, RootID: r.RootID, Trigger: x.id, Kind: model.ChatRun})
				}
			}
		}
	}

	switch {
	case t != nil:
		if text != "" {
			t.Result = clip(text, 2000)
		}
		t.Changed = t.Changed || r.Changed
		// bot 自己用命令改过状态（等你决定、待验收）时保留。
		if t.Status == model.Doing {
			switch {
			case a.asked:
				c.setStatus(b, t, model.Waiting)
			case t.Changed:
				c.setStatus(b, t, model.InCheck)
			default:
				c.setStatus(b, t, model.Done)
				c.discardCopy(b, t)
				if c.progressMap()[t.ID] == model.Done {
					b.notifies = append(b.notifies, Notification{Kind: "done", Title: c.botName(r.BotID), Body: "做完了：" + t.Title, ChatID: r.ChatID})
				}
			}
		} else if t.Status == model.Done && t.Changed {
			c.setStatus(b, t, model.InCheck)
		}
		if t.Status == model.InCheck {
			c.reviewCard(b, r, t)
		}
		b.put("task", t.ID, t)
		c.report(b, t)
	case r.Changed:
		// 没建任务却改了东西：自动建一个待验收任务。
		c.autoTask(b, a, r, text)
	}
}

func (c *Core) autoTask(b *batch, a *active, r *model.Run, reply string) {
	// 本次已经把自己名下的某个任务交了验收，就不重复建。
	for id := range a.touched {
		if t := c.tasks[id]; t != nil && t.Assignee == r.BotID && t.Status == model.InCheck {
			t.Changed = true
			c.record(t, a.changes)
			b.put("task", t.ID, t)
			c.reviewCard(b, r, t)
			return
		}
	}
	title := ""
	from := r.Trigger
	if from == "" {
		from = c.root(b, r.RootID, r.ChatID).From
	}
	if m, err := c.st.Message(from); err == nil {
		title = mention.TrimLead(m.Text, c.members(c.chats[r.ChatID]))
	}
	did := reply
	if t := c.away(r.ChatID); t != nil && t.Run == r.ID {
		did = t.Final
	}
	if line := plainLine(did); title == "" || line != "" && handsOff(title) {
		title = line // 「我睡了直接搞」当不了标题，用它自己说做了什么
	}
	if title == "" {
		title = c.botName(r.BotID) + " 改动了东西"
	}
	match := c.duplicate(r.ChatID, r.BotID, title, "")
	if match == nil {
		match = c.trackedTask(&model.Task{Title: title, ChatID: r.ChatID, Assignee: r.BotID, Created: time.Now()}, r)
	}
	if t := match; t != nil && t.ParentID == "" && (t.Status == model.InCheck || t.Status == model.Doing || t.Status == model.Done) {
		t.Changed = true
		c.record(t, a.changes)
		t.Merged = append(t.Merged, model.Task{Title: title, Creator: r.BotID, Result: clip(reply, 2000), LastRun: r.ID, Created: r.Started})
		if t.Status == model.Done {
			c.setStatus(b, t, model.InCheck)
			c.reviewCard(b, r, t)
		}
		b.put("task", t.ID, t)
		return
	}
	title = clip(strings.TrimSpace(strings.SplitN(title, "\n", 2)[0]), 60)
	t := c.newTask(b, r.ChatID, title, "", r.BotID, r.BotID, r.RootID)
	t.Auto, t.Changed, t.Result, t.Reported = true, true, clip(reply, 2000), true
	c.record(t, a.changes)
	t.LastRun = r.ID
	t.Session = chatKey(r.ChatID, r.BotID)
	c.setStatus(b, t, model.InCheck)
	c.reviewCard(b, r, t)
}

// reviewCard 请用户验收。用户放了手的不出卡片，carryOn 会直接合进来。
func (c *Core) reviewCard(b *batch, r *model.Run, t *model.Task) {
	if !c.waived(t.ChatID) {
		c.cardFor(b, r, t)
	}
}

func (c *Core) cardFor(b *batch, r *model.Run, t *model.Task) {
	for _, card := range c.cardList() {
		if card.TaskID == t.ID && card.Kind == model.Review {
			return
		}
	}
	m := c.message(r.ChatID, t.Assignee, model.Review, "")
	m.TaskID, m.RunID, m.RootID = t.ID, r.ID, r.RootID
	m.Card = &model.Card{Title: fmt.Sprintf("任务 #%d 待验收：%s", t.Num, t.Title)}
	c.addCard(b, m, "done")
}

// report 在派出的任务都有结果后，叫派活的 bot 回来汇总。
// 任务做完、通过、停掉、删掉之后都要调它：别的任务可能就差这一件。
func (c *Core) report(b *batch, done *model.Task) {
	if parent := c.tasks[done.ParentID]; parent != nil && parent.Status == model.Done {
		c.report(b, parent)
	}
	boss := done.Creator
	if c.bots[boss] == nil || boss == done.Assignee {
		return
	}
	var list []*model.Task
	for _, t := range c.tasks {
		if t.RootID == done.RootID && t.Creator == boss && t.Assignee != boss && t.ChatID == done.ChatID {
			list = append(list, t)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Num < list[j].Num })
	statuses := c.progressMap()
	fresh := false
	var lines []string
	for _, t := range list {
		if statuses[t.ID] != t.Status || t.Status == model.Todo && !stopped(t) || t.Status == model.Doing || t.Status == model.InCheck && c.waived(t.ChatID) && !c.carded(t.ID) {
			return
		}
		fresh = fresh || !t.Reported && !stopped(t) // 只剩用户自己停掉的，不用汇报
		state := map[model.TaskStatus]string{model.InCheck: "待验收（用户还没确认）", model.Done: "完成", model.Waiting: "卡住了，等用户决定", model.Todo: "已停止"}[t.Status]
		if t.Copy != nil && len(t.Changes) > 0 && t.Status == model.InCheck {
			state += "。改动在独立副本 " + t.Copy.Path + "，通过后才合进用户的目录"
		}
		lines = append(lines, fmt.Sprintf("- #%d %s（%s）：%s\n  结果：%s", t.Num, t.Title, c.botName(t.Assignee), state, clip(join(t.Result, t.Note), 800)))
	}
	if !fresh {
		return
	}
	for _, t := range list {
		t.Reported = true
		b.put("task", t.ID, t)
	}
	ending := "请向用户汇总，说清楚哪些还没验收。除非确实要返工，不要再点名成员。"
	if c.waived(done.ChatID) {
		ending = "完成的都已经合进用户的目录，不用他验收。用户要的还有没做的就接着派；都做完了就向他汇总：做成了什么、怎么确认的、有什么要他知道。"
	}
	if c.away(done.ChatID) != nil {
		ending = "完成的都已经合进用户的目录。对照用户的原话，还有没做的就马上接着派，不要停下来汇报；全都做完、检查过了，就运行 all_done。"
	}
	c.wake(b, done.Assignee, &model.Run{BotID: boss, ChatID: done.ChatID, RootID: done.RootID, Kind: model.ReportRun,
		Note: "你派出的任务都有结果了：\n" + strings.Join(lines, "\n") + "\n\n" + ending})
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// tempOf 是系统给用户的临时目录。macOS 上在 /var/folders 里，每个用户不一样。
func tempOf(env []string) string {
	for _, k := range []string{"TMPDIR", "TEMP", "TMP"} {
		if v := backend.GetEnv(env, k); v != "" {
			return v
		}
	}
	return ""
}

func homeOf(env []string) string {
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "HOME="); ok {
			return v
		}
		if v, ok := strings.CutPrefix(e, "USERPROFILE="); ok {
			return v
		}
	}
	return ""
}
