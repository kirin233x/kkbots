package core

// 放手：用户说了「直接搞、别问我、我睡了」，就是事先点过头。
// 不提问、不弹授权、不等验收，做完直接合进用户的目录（每件都能事后退回），出错自己再试，
// 做完一件接着做下一件，直到对照用户的原话都做完，留一份汇总。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/change"
	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

const (
	trustChain  = 100                 // 放手时 bot 互相叫的上限，仍然有上限
	trustNudges = 80                  // 最多催这么多次
	trustIdle   = 3                   // 连着催几次都没有新动静就收工
	trustTries  = 12                  // 一件活出错最多再试几次
	plainTries  = 2                   // 用户在的时候，出错先自己试这么多次再找他
	plainTurns  = 4                   // 用户在的时候，到时限最多自己接着做几轮
	trustKeep   = 14 * 24 * time.Hour // 直接合进来的改动，多久以内能退回
)

// hopeless 是再试也没用、要用户处理的错。
var hopeless = regexp.MustCompile(`(?i)登录|找不到|没有叫|不支持|请先安装|路径用不了|log ?in|sign ?in|unauthorized|authentication|invalid api key|credit balance`)

var retryAfter = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour}

// trust 是一个会话的放手记录。
type trust struct {
	ChatID string    `json:"chatId"`
	On     bool      `json:"on"`
	Since  time.Time `json:"since"`
	Asks   []string  `json:"asks"` // 用户原话是哪几条
	Push   bool      `json:"push"` // 原话里说了要推送
	Boss   string    `json:"boss"` // 用户点名交给谁，空着就是牵头的
	Nudges int       `json:"nudges"`
	Idle   int       `json:"idle"`
	Seen   string    `json:"seen"`  // 上次催的时候做到哪
	Notes  []string  `json:"notes"` // 自己定的、跳过的
	Final  string    `json:"final"` // 汇总，等手上的都合进来再发
	By     string    `json:"by"`    // 谁写的汇总
	Run    string    `json:"run"`
}

// 事先放手的说法。「不要直接改」这类不算。
var (
	trustWords = regexp.MustCompile(`(不要|别|不用|无需|不必|甭)(再|一直|老是|老|总是|总|每次|每步|都|来|反复)*(问|找|等|烦|打扰)(我|权限)|(不要|别|不用|无需|不必)(我|再|都|等我|让我|找我)*(验收|确认|点头|授权|审批)|直接(搞|做|干|弄|改|上|开搞|开干|全)|全权|放手(做|去|干|搞)|你(自己)?(看着办|做主|定就行)|我(先|要|去|准备|得|马上|就)*(睡|下班|出门|休息)`)
	trustNot   = regexp.MustCompile(`(不要|别|先不|不能|不许)(直接|放手)|(睡|下班)(醒|前|不着)|(做|改|写)完?(了)?(再|先)?(给我|让我)(看|验收|确认)|等我(看|确认|回来|点头|验收)`)
	pushWords  = regexp.MustCompile(`推(送|上去|到|代码)|(?i)\bpush\b`)
)

func handsOff(text string) bool { return trustWords.MatchString(text) && !trustNot.MatchString(text) }

// away 说用户在这个会话里放手了。需要持有锁。
func (c *Core) away(chatID string) *trust {
	if t := c.trusts[chatID]; t != nil && t.On {
		return t
	}
	return nil
}

// waived 说这个会话做完的事不用等验收。默认就不用，除非用户在设置里要求每件都等他点头。需要持有锁。
func (c *Core) waived(chatID string) bool { return !c.settings.Careful || c.away(chatID) != nil }

func (c *Core) saveTrust(b *batch, t trust) *trust {
	c.trusts[t.ChatID] = &t
	b.put("trust", t.ChatID, &t)
	return &t
}

// heed 看用户这句话是不是在放手；已经放手的，把新说的也算进要做的事。
func (c *Core) heed(b *batch, chat *model.Chat, m *model.Message, targets []string) {
	old := c.away(chat.ID)
	boss := ""
	if len(targets) == 1 {
		boss = targets[0]
	}
	switch {
	case old != nil:
		t := *old
		t.Asks, t.Idle, t.Push = append(slices.Clone(t.Asks), m.ID), 0, t.Push || pushWords.MatchString(m.Text)
		t.Final = "" // 又有新的事，还不能收工
		c.saveTrust(b, t)
	case handsOff(m.Text):
		c.saveTrust(b, trust{ChatID: chat.ID, On: true, Since: c.now(), Asks: []string{m.ID}, Push: pushWords.MatchString(m.Text), Boss: boss})
		c.notice(b, chat.ID, "已放手：不问你、不用验收，做完直接合进来，都能退回。要收回点顶上的「放手中」。")
	}
}

// SetTrust 用户自己打开或收回。
func (c *Core) SetTrust(chatID string, on bool) error {
	return c.do(func(b *batch) error {
		chat := c.chats[chatID]
		if chat == nil {
			return errors.New("这个会话不存在了")
		}
		now := c.away(chatID)
		if on == (now != nil) {
			return nil
		}
		if !on {
			c.endTrust(b, chatID)
			c.notice(b, chatID, "收回了放手，之后照常问你。正在做的继续做完。")
			return nil
		}
		t := trust{ChatID: chatID, On: true, Since: c.now()}
		// 打开时手上正在做的，就是要做完的事。
		for _, r := range c.runs {
			if r.ChatID == chatID && r.Trigger != "" && r.Trigger == r.RootID && !slices.Contains(t.Asks, r.Trigger) {
				t.Asks = append(t.Asks, r.Trigger)
			}
		}
		c.saveTrust(b, t)
		c.notice(b, chatID, "已放手：不问你、不用验收，做完直接合进来，都能退回。")
		// 卡在半路等用户的，接着走。
		for _, card := range c.cardList() {
			if card.ChatID == chatID && card.Kind == model.Review {
				c.closeCard(b, card.ID, model.CardExpired, "")
			}
		}
		return nil
	})
}

func (c *Core) endTrust(b *batch, chatID string) {
	if old := c.away(chatID); old != nil {
		t := *old
		t.On = false
		c.saveTrust(b, t)
	}
}

// jot 记下不在的时候自己定了什么、跳过了什么。
func (c *Core) jot(b *batch, chatID, note string) {
	if old := c.away(chatID); old != nil && !slices.Contains(old.Notes, note) && len(old.Notes) < 60 {
		t := *old
		t.Notes = append(slices.Clone(t.Notes), clip(strings.Join(strings.Fields(note), " "), 300))
		c.saveTrust(b, t)
	}
}

// pass 用户不在时处理要问他的操作：说过要推送的就推，别的跳过，记下来。
func (c *Core) pass(a *active, call policy.Call, v policy.Verdict) (policy.Verdict, bool) {
	c.mu.Lock()
	t := c.away(a.chatID)
	c.mu.Unlock()
	if t == nil || v.Action != policy.Ask {
		return v, false
	}
	if v.Category == policy.CatPush && t.Push {
		v.Action, v.Category = policy.Allow, ""
		return v, true
	}
	_ = c.do(func(b *batch) error {
		c.jot(b, a.chatID, fmt.Sprintf("跳过了「%s」：%s", v.Category, policy.Describe(call)))
		return nil
	})
	return policy.Verdict{Action: policy.Deny, Reason: "用户放手让你做，但" + v.Category + "这一步必须他本人同意，他现在不在。跳过它，想个不用这一步的办法，或者先做别的。应用已经记下来，他回来会看到。不要换个写法再试。"}, true
}

// asked 是用户的原话。
func (c *Core) askedFor(t *trust) string {
	var out []string
	for _, id := range t.Asks {
		if m, err := c.st.Message(id); err == nil {
			out = append(out, "- "+clip(m.Text, 3000))
		}
	}
	return orNone(strings.Join(out, "\n"))
}

// trustRules 加在设定里。
func (c *Core) trustRules(t *trust) string {
	return `
# 用户放手了（这一段优先于上面的规矩）

用户不在，也不会回答。他已经同意你们直接做完。

- 不要问、不要等、不要停在半路说「等你确认」。拿不准就选最稳妥、能退回的做法，在汇总里说你怎么定的。
- 改完的东西应用会直接合进他的目录，不用他验收，别再说「待验收」。
- 做完一件马上做下一件。大事拆开，一件件做到底，做完自己检查：能跑的跑一遍，能测的测一遍。
- 这条路走不通就换一条；实在做不下去的记下来，先做别的。
- 他要的全部做完、也检查过了，才运行 all_done {"text": "汇总"}。汇总写给刚睡醒的他看：做成了什么、怎么确认的、哪些没做成和为什么、你替他定了什么。没做完不要运行它。

他的原话：

` + c.askedFor(t)
}

// allDone 收工，留一份汇总。需要持有锁。
func (c *Core) allDone(b *batch, r *model.Run, chat *model.Chat, bot *model.Bot, text string) (string, error) {
	t := c.away(chat.ID)
	if t == nil {
		return "", errors.New("用户没有放手，直接回复结果就行")
	}
	if text == "" {
		return "", errors.New("text 里写清汇总：做成了什么、怎么确认的、没做成什么、替他定了什么")
	}
	for _, x := range c.tasks {
		if x.ChatID == chat.ID && x.ID != r.TaskID && (x.Status == model.Doing || c.hasLiveRun(x.ID)) {
			return "", fmt.Errorf("#%d「%s」还在做，等它做完再收工", x.Num, x.Title)
		}
	}
	// 这一轮的改动还没合进来，先记着，都合完了再发。
	x := *t
	x.Final, x.By, x.Run = text, bot.ID, r.ID
	c.saveTrust(b, x)
	return "记下了，这一轮结束后汇总会发给用户。不用再回复别的，只回复 [静默]。", nil
}

// digest 发汇总并结束放手。需要持有锁。
func (c *Core) digest(b *batch, chatID, botID, runID, text string) {
	t := c.away(chatID)
	if t == nil {
		return
	}
	var tasks []*model.Task
	for _, x := range c.tasks {
		if x.ChatID == chatID && !x.Updated.Before(t.Since) && len(x.Changes) > 0 && !x.Dropped {
			tasks = append(tasks, x)
		}
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].Num < tasks[j].Num })
	m := c.message(chatID, botID, model.Digest, "")
	m.RunID = runID
	m.Card = &model.Card{Title: "放手期间做的", Detail: clip(text, 12000), Options: t.Notes, Status: model.CardYes}
	for _, x := range tasks {
		m.Card.Tasks = append(m.Card.Tasks, x.ID)
	}
	b.add = append(b.add, m)
	b.notifies = append(b.notifies, Notification{Kind: "done", Title: c.botName(botID), Body: "都做完了：" + clip(strings.Join(strings.Fields(text), " "), 120), ChatID: chatID})
	c.endTrust(b, chatID)
}

// retry 放手时出错或超时，过一会儿自己再试。返回假表示试够了，照常问用户。需要持有锁。
func (c *Core) retry(b *batch, r *model.Run, t *model.Task, why string) bool {
	if c.bots[r.BotID] == nil || c.chats[r.ChatID] == nil {
		return false
	}
	tries, steps := trustTries, retryAfter
	if c.away(r.ChatID) == nil {
		tries, steps = plainTries, []time.Duration{10 * time.Second, time.Minute}
		if why == "" {
			tries = plainTurns
		}
		if c.settings.Careful || hopeless.MatchString(why) {
			return false // 要用户动手才能好的，马上说
		}
	}
	if r.Tries >= tries {
		return false
	}
	when := c.now().Add(steps[min(r.Tries, len(steps)-1)])
	said := ""
	if why == "" { // 只是到了时限，马上接着做
		when = time.Time{}
	} else if at := c.refill(c.bots[r.BotID].Backend); at.After(when) {
		if at.Sub(c.now()) > 12*time.Hour {
			return false
		}
		when, said = at, "额度用完了，"
	}
	next := &model.Run{BotID: r.BotID, ChatID: r.ChatID, TaskID: r.TaskID, RootID: r.RootID, Trigger: r.Trigger, Kind: r.Kind, Asks: r.Asks, Changed: r.Changed, Before: r.Before, Tries: r.Tries + 1, After: when,
		Note: "上一次没有做完（超时或出错）。先检查现状，接着做，不要重复做已经做过的事。"}
	if t != nil {
		c.setStatus(b, t, model.Todo)
		t.Note = ""
	}
	// 直接进队，不和别的合并，次数要记准。
	c.order++
	next.ID, next.Status, next.Order, next.Created = newID("run"), model.Queued, c.order, time.Now()
	c.runs[next.ID] = next
	b.put("run", next.ID, next)
	if why != "" {
		at := when.Format("15:04") + " "
		if when.Sub(c.now()) < 2*time.Minute {
			at = "马上"
		}
		c.notice(b, r.ChatID, fmt.Sprintf("%s 这次没跑成，%s%s再试一次。", c.botName(r.BotID), said, at))
	}
	return true
}

// refill 额度用完时返回什么时候恢复。
func (c *Core) refill(id string) time.Time {
	var at time.Time
	for _, w := range c.quotas[c.quotaKey(id)].Windows {
		if w.Used >= 99 && w.Resets.After(c.now()) && w.Resets.After(at) {
			at = w.Resets.Add(time.Minute)
		}
	}
	return at
}

// carryOn 每秒看一次：把不用验收的合进来，没人干活了就对照原话催一下。
func (c *Core) carryOn() {
	c.mu.Lock()
	var take []*model.Task
	var push []string
	due := false
	for _, t := range c.tasks {
		if t.Status == model.InCheck && c.waived(t.ChatID) && !c.merging[t.ID] && !c.hasLiveRun(t.ID) && !c.carded(t.ID) {
			take = append(take, t)
		}
	}
	for _, r := range c.runs {
		due = due || r.Status == model.Queued && !r.After.IsZero() && !r.After.After(c.now()) && c.active[r.ID] == nil
	}
	for id, t := range c.trusts {
		if t.On && !c.busyChat(id) && len(take) == 0 && len(c.merging) == 0 {
			push = append(push, id)
		}
	}
	closed := c.closed
	on := len(c.active) > 0
	for _, t := range c.trusts {
		on = on || t.On
	}
	c.mu.Unlock()
	if c.opt.Awake != nil {
		c.opt.Awake(on && !closed)
	}
	if closed {
		return
	}
	if due {
		_ = c.do(func(*batch) error { return nil }) // 到点了，让调度再看一遍
	}
	sort.Slice(take, func(i, j int) bool { return take[i].Num < take[j].Num })
	for _, t := range take {
		c.takeIn(t.ID)
	}
	for _, id := range push {
		c.nudge(id)
	}
}

func (c *Core) carded(taskID string) bool {
	for _, k := range c.cards {
		if k.TaskID == taskID {
			return true
		}
	}
	return false
}

// busyChat 说会话里还有活在做、在排队，或者刚停下还没坐稳。
func (c *Core) busyChat(chatID string) bool {
	for _, a := range c.active {
		if a.chatID == chatID {
			return true
		}
	}
	for _, r := range c.runs {
		if r.ChatID == chatID && (r.Status == model.Queued || r.Status == model.Running || r.Status == model.Held) {
			return true
		}
	}
	ch := c.chats[chatID]
	return ch == nil || time.Since(ch.LastAt) < c.opt.Minute/20
}

// nudge 没人在干活了，叫牵头的对照原话检查，没做完就接着做。
func (c *Core) nudge(chatID string) {
	err := c.do(func(b *batch) error {
		old, chat := c.away(chatID), c.chats[chatID]
		if old == nil || chat == nil || c.busyChat(chatID) {
			return nil
		}
		if old.Final != "" {
			c.digest(b, chatID, old.By, old.Run, old.Final)
			return nil
		}
		boss := old.Boss
		if c.bots[boss] == nil || !slices.Contains(chat.Members, boss) {
			boss = chat.Leader
		}
		if c.bots[boss] == nil {
			c.endTrust(b, chatID)
			return nil
		}
		t := *old
		if seen := c.footprint(chatID); seen != t.Seen {
			t.Seen, t.Idle = seen, 0
		} else {
			t.Idle++
		}
		t.Nudges++
		c.saveTrust(b, t) // 先记下催过了，中途退出也不会从头再来
		if t.Idle >= trustIdle || t.Nudges > trustNudges {
			c.digest(b, chatID, boss, "", "催了几次都没有新进展，先停在这里。做到哪了看下面的清单和聊天。")
			return nil
		}
		root := newID("u")
		if len(t.Asks) > 0 {
			root = t.Asks[len(t.Asks)-1]
		}
		c.enqueue(b, &model.Run{BotID: boss, ChatID: chatID, RootID: root, Kind: model.ReportRun,
			Note: "现在没有人在干活了。对照用户的原话一条条检查：没做完的马上接着做（或者派给成员做），不要只汇报；都做完了也检查过了，就运行 all_done。确实做不下去的，在 all_done 的汇总里说清楚为什么。"})
		return nil
	})
	if err != nil {
		log.Printf("催进度没成: %v", err)
	}
}

// footprint 说明做到哪了，用来判断催了以后有没有新动静。
func (c *Core) footprint(chatID string) string {
	n, files := 0, 0
	var last time.Time
	for _, t := range c.tasks {
		if t.ChatID == chatID {
			n++
			for _, x := range t.Changes {
				files += len(x.Files)
			}
			if t.Updated.After(last) {
				last = t.Updated
			}
		}
	}
	return fmt.Sprintf("%d/%d/%d", n, files, last.Unix())
}

// takeIn 不等验收，直接把做完的合进来，并留好退路。
func (c *Core) takeIn(id string) {
	c.mu.Lock()
	t := c.tasks[id]
	if t == nil || t.Status != model.InCheck || c.merging[id] {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		if err := c.acceptAs(id, true); err != nil {
			log.Printf("没能直接合进来: %v", err)
			_ = c.do(func(b *batch) error { // 合不进来的，还是要用户看
				t := c.tasks[id]
				if t == nil || t.Status != model.InCheck || c.carded(id) {
					return nil
				}
				c.jot(b, t.ChatID, fmt.Sprintf("#%d「%s」没能自动合进来：%v", t.Num, t.Title, err))
				c.cardFor(b, &model.Run{ID: t.LastRun, ChatID: t.ChatID, RootID: t.RootID}, t)
				c.report(b, t)
				return nil
			})
		}
	}()
}

// landed 记下直接合进来的这一件，聊天里留一行。需要持有锁。
func (c *Core) landed(b *batch, t *model.Task, list []model.Change) {
	t.Changes, t.Trusted = list, true
	b.put("task", t.ID, t)
	if len(list) > 0 {
		m := c.message(t.ChatID, t.Assignee, model.Review, "")
		m.TaskID, m.RunID, m.RootID = t.ID, t.LastRun, t.RootID
		m.Card = &model.Card{Title: t.Title, Status: model.CardAuto}
		b.add = append(b.add, m)
		if c.away(t.ChatID) == nil { // 放手时等汇总，不一件件打扰
			n := 0
			for _, x := range list {
				n += len(x.Files) + x.More
			}
			b.notifies = append(b.notifies, Notification{Kind: "done", Title: c.botName(t.Assignee), Body: fmt.Sprintf("做完了：%s（改了 %d 个文件）", t.Title, n), ChatID: t.ChatID})
		}
	}
	c.report(b, t)
}

// shadowed 给用户的目录留一份底，合进来之前和之后各一次，以后退得回去。
func (c *Core) shadowed(ctx context.Context, dir string) (*change.Space, string, error) {
	s, err := change.Shadow(ctx, c.shadows(), dir)
	if err != nil {
		return nil, "", err
	}
	id, err := s.Snapshot(ctx)
	return s, id, err
}

// forget 太久以前直接合进来的，不再留底。
func (c *Core) forgetOld() {
	_ = c.do(func(b *batch) error {
		for _, t := range c.tasks {
			if !t.Trusted || t.Status != model.Done || c.now().Sub(t.Updated) < trustKeep {
				continue
			}
			for i := range t.Changes {
				t.Changes[i].Base, t.Changes[i].After = "", ""
			}
			t.Trusted = false
			b.put("task", t.ID, t)
		}
		return nil
	})
}

// Trust 是给界面看的。
type Trust struct {
	Since time.Time `json:"since"`
	Notes int       `json:"notes"`
}

// plainLine 取第一行有内容的话，去掉 Markdown 记号。
func plainLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(strings.NewReplacer("**", "", "`", "", "##", "", "#", "").Replace(l))
		if l = strings.TrimRight(strings.TrimLeft(l, "-* >"), "：:。"); l != "" && !strings.HasPrefix(l, "|") {
			return l
		}
	}
	return ""
}
