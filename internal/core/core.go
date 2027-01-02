// Package core 是应用的引擎：谁来回答、排队、上限、任务状态、记忆和重启恢复。
// 它不依赖窗口框架，也不区分后端种类。
package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/store"
)

// Options 是打开引擎需要的东西。
type Options struct {
	DataDir  string
	Backends map[string]backend.Backend
	BaseEnv  []string         // 后端进程的环境变量
	ToolBin  string           // bot 调应用命令用的可执行文件
	ToolURL  string           // 命令接口地址
	Workdir  string           // 默认工作目录
	Copies   string           // 任务的独立副本放哪，空表示数据目录旁边
	Now      func() time.Time // 测试里换成假的时钟
	Awake    func(on bool)    // 有活在做时不让电脑睡着，可以为空
	// Minute 是任务超时的时间单位，测试里调短。
	Minute time.Duration
}

// Notification 是一条桌面通知。只有「要你决定、做完了、出错了」三种。
type Notification struct {
	Kind   string `json:"kind"` // decide, done, error
	Title  string `json:"title"`
	Body   string `json:"body"`
	ChatID string `json:"chatId"`
}

// Stream 是一个 bot 正在打的字。
type Stream struct {
	Steps    []ActivityStep `json:"steps,omitempty"`
	RunID    string         `json:"runId"`
	ChatID   string         `json:"chatId"`
	BotID    string         `json:"botId"`
	TaskID   string         `json:"taskId,omitempty"`
	Text     string         `json:"text"`
	Activity string         `json:"activity"`
	MsgID    string         `json:"msgId,omitempty"` // 正在写的是哪条消息，Text 是它的内容
}

// Event 推给界面。
type Event struct {
	Type    string         `json:"type"` // state, message, stream, notify
	State   *State         `json:"state,omitempty"`
	Message *model.Message `json:"message,omitempty"`
	Stream  *Stream        `json:"stream,omitempty"`
	Notify  *Notification  `json:"notify,omitempty"`
}

// PendingCard 是一张等用户处理的卡片。
type PendingCard struct {
	Seq    int64             `json:"seq,omitempty"`
	ID     string            `json:"id"` // 消息 id
	ChatID string            `json:"chatId"`
	Kind   model.MessageKind `json:"kind"`
	BotID  string            `json:"botId"`
	RunID  string            `json:"runId"`
	TaskID string            `json:"taskId"`
	RootID string            `json:"rootId"`
	Title  string            `json:"title"`
	At     time.Time         `json:"at,omitzero"`
}

// State 是界面需要的全部状态（不含消息和日志）。
type State struct {
	Recent   []RunEnd                 `json:"recent,omitempty"`
	Bots     []model.Bot              `json:"bots"`
	Chats    []model.Chat             `json:"chats"`
	Tasks    []model.Task             `json:"tasks"`
	Runs     []model.Run              `json:"runs"` // 只含没结束的
	Routines []model.Routine          `json:"routines"`
	Folders  []model.Folder           `json:"folders"`
	Looks    []Look                   `json:"looks"`
	Quotas   map[string]backend.Quota `json:"quotas"` // 后端 → 现在这个账号的额度，没查过就没有
	Logins   map[string]Login         `json:"logins"`
	Trusts   map[string]Trust         `json:"trusts"` // 正在放手的会话
	Allows   []Allow                  `json:"allows"` // 总是允许的
	Cards    []PendingCard            `json:"cards"`
	Settings model.Settings           `json:"settings"`
	Backends []BackendInfo            `json:"backends"`
	DataDir  string                   `json:"dataDir"`
}

type session struct {
	Key     string  `json:"key"`
	ID      string  `json:"id"`
	Backend string  `json:"backend"`
	Workdir string  `json:"workdir"`
	Cursor  int64   `json:"cursor"`         // 已经带给 bot 的最后一条消息
	Floor   int64   `json:"floor"`          // 「新话题」的分界线，之前的不再带
	Took    []int64 `json:"took,omitempty"` // 分界线之后、但已经在上一轮中途带给它的
}

// Core 是引擎。
type Core struct {
	found    []BackendInfo
	catalogs map[string]cachedCatalog
	opt      Options
	st       *store.Store

	mu       sync.Mutex
	bots     map[string]*model.Bot
	chats    map[string]*model.Chat
	tasks    map[string]*model.Task
	runs     map[string]*model.Run
	roots    map[string]*model.Root
	cards    map[string]*PendingCard
	sessions map[string]*session
	settings model.Settings
	active   map[string]*active
	recent   []RunEnd
	pending  map[string]chan decision // 授权卡片
	merging  map[string]bool          // 正在合并或退回的任务
	files    map[string]*savedFile
	routines map[string]*model.Routine
	folders  map[string]*model.Folder
	upkeeps  map[string]*upkeep
	looks    map[string]*look
	trusts   map[string]*trust
	allows   map[string]*Allow
	asks     map[string]*asking // 授权卡片 → 要问的事
	accounts map[string]*model.Account
	usages   map[string]*usage
	quotas   map[string]backend.Quota // 后端/账号 → 最近一次的额度
	logins   map[string]*login
	tidying  map[string]context.CancelFunc // 正在整理记忆或者看一圈的 bot
	subs     map[chan Event]bool
	order    int64
	closed   bool
	wg       sync.WaitGroup
	stop     chan struct{}
}

func newID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

// Open 打开数据目录，恢复上次的状态。调用 Start 后才开始干活。
func Open(opt Options) (*Core, error) {
	if opt.Minute == 0 {
		opt.Minute = time.Minute
	}
	if opt.Copies == "" {
		opt.Copies = opt.DataDir + "-copies"
	}
	for _, d := range []string{opt.DataDir, filepath.Join(opt.DataDir, "bots"), filepath.Join(opt.DataDir, "shared")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	st, err := store.Open(filepath.Join(opt.DataDir, "kkbots.db"))
	if err != nil {
		return nil, err
	}
	c := &Core{
		opt: opt, st: st,
		bots: map[string]*model.Bot{}, chats: map[string]*model.Chat{}, tasks: map[string]*model.Task{},
		runs: map[string]*model.Run{}, roots: map[string]*model.Root{}, cards: map[string]*PendingCard{},
		sessions: map[string]*session{}, active: map[string]*active{}, pending: map[string]chan decision{}, merging: map[string]bool{}, files: map[string]*savedFile{}, routines: map[string]*model.Routine{}, upkeeps: map[string]*upkeep{}, looks: map[string]*look{}, trusts: map[string]*trust{}, allows: map[string]*Allow{}, asks: map[string]*asking{}, accounts: map[string]*model.Account{}, usages: map[string]*usage{}, quotas: map[string]backend.Quota{}, logins: map[string]*login{}, folders: map[string]*model.Folder{}, tidying: map[string]context.CancelFunc{},
		subs: map[chan Event]bool{}, stop: make(chan struct{}),
		settings: model.Settings{ChainLimit: 8, Concurrency: 3, TimeoutMinutes: 30, PermissionMode: "all", Version: settingsVersion, Notify: true, UserName: "我", Theme: "system"},
	}
	err = errors.Join(
		store.Load(st, "bot", func(v model.Bot) { c.bots[v.ID] = &v }),
		store.Load(st, "chat", func(v model.Chat) { c.chats[v.ID] = &v }),
		store.Load(st, "task", func(v model.Task) { c.tasks[v.ID] = &v }),
		store.Load(st, "run", func(v model.Run) { c.runs[v.ID] = &v }),
		store.Load(st, "root", func(v model.Root) { c.roots[v.ID] = &v }),
		store.Load(st, "card", func(v PendingCard) { c.cards[v.ID] = &v }),
		store.Load(st, "session", func(v session) { c.sessions[v.Key] = &v }),
		store.Load(st, "routine", func(v model.Routine) { c.routines[v.ID] = &v }),
		store.Load(st, "account", func(v model.Account) { c.accounts[v.ID] = &v }),
		store.Load(st, "usage", func(v usage) { c.usages[v.ID] = &v }),
		store.Load(st, "allow", func(v Allow) { c.allows[v.ID] = &v }),
		store.Load(st, "trust", func(v trust) { c.trusts[v.ChatID] = &v }),
		store.Load(st, "look", func(v look) { c.looks[v.BotID] = &v }),
		store.Load(st, "upkeep", func(v upkeep) { c.upkeeps[v.BotID] = &v }),
		store.Load(st, "folder", func(v model.Folder) { c.folders[v.ID] = &v }),
		store.Load(st, "file", func(v savedFile) { c.files[v.ID] = &v }),
		store.Load(st, "settings", func(v savedSettings) { c.settings = migrate(v.current()) }),
	)
	if err != nil {
		st.Close()
		return nil, err
	}
	for _, r := range c.runs {
		c.order = max(c.order, r.Order)
	}
	// 早先的待办卡没有消息序号。升级后从工作动态跳到旧卡片时也要能补齐历史。
	for _, card := range c.cards {
		if card.Seq == 0 {
			if m, err := st.Message(card.ID); err == nil {
				card.Seq = m.Seq
				if card.At.IsZero() {
					card.At = m.Created
				}
			}
		}
	}
	c.locate()
	if len(c.bots) == 0 && len(c.chats) == 0 {
		if err := c.seed(); err != nil {
			st.Close()
			return nil, err
		}
	}
	return c, nil
}

// settingsVersion 1：默认改成直接做完、搞不定才找用户。以前存下的「自动判断」是老的默认值，一起换掉。
const settingsVersion = 1

func migrate(s model.Settings) model.Settings {
	if s.Version < 1 {
		s.PermissionMode, s.Careful = "all", false
	}
	s.Version = settingsVersion
	return s
}

// Start 处理上次没做完的事，开始调度。
func (c *Core) Start() {
	c.wg.Add(1)
	go c.tick()
	c.do(func(b *batch) error {
		if err := c.closeSayings(b); err != nil {
			log.Printf("收尾没写完的消息失败: %v", err)
		}
		c.recover(b)
		c.reconcileTasks(b)
		return nil
	})
	c.sweep()
	c.sweepFiles()
}

// Close 停掉正在干的活（下次打开接着做）并关闭数据库。
func (c *Core) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	for _, a := range c.active {
		a.cancel(errShutdown)
	}
	for _, l := range c.logins {
		l.cancel()
	}
	for _, cancel := range c.tidying {
		cancel()
	}
	c.mu.Unlock()
	if c.opt.Awake != nil {
		c.opt.Awake(false)
	}
	close(c.stop)
	done := make(chan struct{})
	go func() { c.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		log.Print("有后端进程没能及时退出")
	}
	c.mu.Lock()
	for ch := range c.subs {
		delete(c.subs, ch)
		close(ch)
	}
	c.mu.Unlock()
	_ = c.st.Close()
}

// recover 在启动时运行：上次还在跑的标为中断，另开一次「接着做」。
// 排队中的原样保留，各执行一次。
func (c *Core) recover(b *batch) {
	// 授权请求依附的进程已经没了。
	for _, card := range c.cardList() {
		if card.Kind == model.Permission {
			c.closeCard(b, card.ID, model.CardExpired, "")
		}
	}
	var broken []*model.Run
	for _, r := range c.runs {
		if r.Status == model.Running || r.Status == model.Interrupted && c.runs["r-"+r.ID] == nil {
			broken = append(broken, r)
		}
	}
	sort.Slice(broken, func(i, j int) bool { return broken[i].Order < broken[j].Order })
	for _, r := range broken {
		r.Status = model.Interrupted
		b.put("run", r.ID, r)
		t := c.tasks[r.TaskID]
		if r.Attempt >= 2 {
			if t != nil && t.Status != model.Done {
				c.setStatus(b, t, model.Waiting)
				t.Note = "连续中断了几次，没有自动接着做"
			}
			c.notice(b, r.ChatID, "「"+c.botName(r.BotID)+"」的活连续中断了几次，先停下了。")
			r.Status = model.Failed
			continue
		}
		next := *r
		next.ID, next.Status, next.Attempt = "r-"+r.ID, model.Queued, r.Attempt+1
		next.Started, next.Ended, next.Activity = time.Time{}, time.Time{}, ""
		next.Note = join(r.Note, "上次执行到一半应用就退出了。上次的命令可能已经做完，也可能还在运行。先检查现状，不要重复做已经做过的事。")
		c.order++
		next.Order = c.order
		c.runs[next.ID] = &next
		b.put("run", next.ID, &next)
		if t != nil && (t.Status == model.Doing || t.Status == model.Waiting) {
			c.setStatus(b, t, model.Todo)
		}
	}
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" || strings.Contains(a, b) {
		return a
	}
	return a + "\n" + b
}

// Subscribe 订阅事件。跟不上时通道会被关闭，重新订阅即可。
func (c *Core) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 512)
	c.mu.Lock()
	c.subs[ch] = true
	c.mu.Unlock()
	return ch, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.subs[ch] {
			delete(c.subs, ch)
			close(ch)
		}
	}
}

func (c *Core) emit(e Event) {
	for ch := range c.subs {
		select {
		case ch <- e:
		default:
			delete(c.subs, ch)
			close(ch)
		}
	}
}

// batch 收集一次操作的全部改动，一个事务写入，写完再通知界面。
type batch struct {
	tell     bool // 只改了内存里的状态，也要推给界面
	puts     map[[2]string]any
	keys     [][2]string
	dels     [][2]string
	add      []*model.Message
	update   []*model.Message
	wipe     []string
	notifies []Notification
	after    []func()
}

func (b *batch) put(kind, id string, v any) {
	k := [2]string{kind, id}
	if _, ok := b.puts[k]; !ok {
		b.keys = append(b.keys, k)
	}
	b.puts[k] = v
}

func (b *batch) del(kind, id string) {
	delete(b.puts, [2]string{kind, id})
	b.dels = append(b.dels, [2]string{kind, id})
}

var errClosed = errors.New("应用正在退出")

// do 在锁内执行一次操作。fn 返回错误时不能已经改过内存状态。
func (c *Core) do(fn func(*batch) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := &batch{puts: map[[2]string]any{}}
	if err := fn(b); err != nil {
		return err
	}
	if !c.closed {
		c.schedule(b)
	}
	return c.commit(b)
}

func (c *Core) commit(b *batch) error {
	err := c.st.Update(func(tx *store.Tx) error {
		for _, chat := range b.wipe {
			if err := tx.DeleteChatMessages(chat); err != nil {
				return err
			}
		}
		for _, m := range b.add {
			if err := tx.AddMessage(m); err != nil {
				return err
			}
			if card := c.cards[m.ID]; card != nil {
				card.Seq = m.Seq
			}
			if ch := c.chats[m.ChatID]; ch != nil {
				ch.LastSeq, ch.LastAt, ch.Preview = m.Seq, m.Created, c.preview(m)
				if m.Sender == model.UserID {
					ch.ReadSeq = m.Seq
				}
				b.put("chat", ch.ID, ch)
			}
		}
		for _, m := range b.update {
			if err := tx.PutMessage(m); err != nil {
				return err
			}
		}
		for _, k := range b.dels {
			if err := tx.Delete(k[0], k[1]); err != nil {
				return err
			}
		}
		for _, k := range b.keys {
			if v, ok := b.puts[k]; ok {
				if err := tx.Put(k[0], k[1], v); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("写数据库失败: %v", err)
		return fmt.Errorf("保存失败: %w", err)
	}
	for _, m := range b.add {
		cp := *m
		c.emit(Event{Type: "message", Message: &cp})
	}
	for _, m := range b.update {
		cp := *m
		c.emit(Event{Type: "message", Message: &cp})
	}
	if b.tell || len(b.keys)+len(b.dels) > 0 {
		s := c.snapshot()
		c.emit(Event{Type: "state", State: &s})
	}
	for i := range b.notifies { // 弹不弹由各个窗口自己定
		c.emit(Event{Type: "notify", Notify: &b.notifies[i]})
	}
	for _, f := range b.after {
		f()
	}
	return nil
}

var markup = strings.NewReplacer("**", "", "```", "", "`", "", "\n# ", "\n", "\n## ", "\n", "\n- ", "\n")

func (c *Core) preview(m *model.Message) string {
	text := m.Text
	if m.Card != nil {
		text = m.Card.Title
	}
	if text == "" && len(m.Files) > 0 {
		text = "[" + m.Files[0].Name + "]"
	}
	// 列表里不显示 Markdown 记号。
	text = strings.Join(strings.Fields(markup.Replace(text)), " ")
	if r := []rune(text); len(r) > 60 {
		text = string(r[:60]) + "…"
	}
	if m.Sender == model.UserID || m.Sender == model.SystemID || m.Kind == model.Notice {
		return text
	}
	return c.botName(m.Sender) + "：" + text
}

func (c *Core) botName(id string) string {
	switch id {
	case model.UserID:
		return c.settings.UserName
	case model.SystemID:
		return "系统"
	}
	if b := c.bots[id]; b != nil {
		return b.Name
	}
	return "已删除的 bot"
}

func (c *Core) message(chat, sender string, kind model.MessageKind, text string) *model.Message {
	return &model.Message{ID: newID("m"), ChatID: chat, Sender: sender, Kind: kind, Text: text, Created: time.Now()}
}

func (c *Core) notice(b *batch, chat, text string) {
	if c.chats[chat] != nil {
		b.add = append(b.add, c.message(chat, model.SystemID, model.Notice, text))
	}
}

// dispatched 记一条派活，界面按任务把它们合成分工单。
func (c *Core) dispatched(b *batch, by string, t *model.Task, who string) {
	m := c.message(t.ChatID, model.SystemID, model.Notice, fmt.Sprintf("%s 建了任务 #%d「%s」，交给 %s", by, t.Num, t.Title, who))
	m.TaskID, m.RootID = t.ID, t.RootID
	b.add = append(b.add, m)
}

// addCard 发一张等用户处理的卡片，并弹「要你决定」类通知。
func (c *Core) addCard(b *batch, m *model.Message, notifyKind string) {
	m.Card.Status = model.CardPending
	b.add = append(b.add, m)
	card := &PendingCard{ID: m.ID, ChatID: m.ChatID, Kind: m.Kind, BotID: m.Sender, RunID: m.RunID, TaskID: m.TaskID, RootID: m.RootID, Title: m.Card.Title, At: c.now()}
	c.cards[m.ID] = card
	b.put("card", m.ID, card)
	b.notifies = append(b.notifies, Notification{Kind: notifyKind, Title: c.botName(m.Sender), Body: m.Card.Title, ChatID: m.ChatID})
}

func (c *Core) closeCard(b *batch, id, status, answer string) {
	if c.cards[id] == nil {
		return
	}
	delete(c.cards, id)
	b.del("card", id)
	// 本批次里新发的卡片还没入库。
	for _, m := range b.add {
		if m.ID == id {
			m.Card.Status, m.Card.Answer = status, answer
			return
		}
	}
	if m, err := c.st.Message(id); err == nil && m.Card != nil {
		m.Card.Status, m.Card.Answer = status, answer
		b.update = append(b.update, &m)
	}
}

func (c *Core) cardList() []*PendingCard {
	out := make([]*PendingCard, 0, len(c.cards))
	for _, v := range c.cards {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (c *Core) snapshot() State {
	s := State{Bots: []model.Bot{}, Chats: []model.Chat{}, Tasks: []model.Task{}, Runs: []model.Run{}, Cards: []PendingCard{}, Routines: []model.Routine{}, Folders: []model.Folder{}, Looks: []Look{}, Quotas: map[string]backend.Quota{}, Logins: map[string]Login{}, Trusts: map[string]Trust{}, Allows: c.allowList(), Settings: c.settings, DataDir: c.opt.DataDir}
	for _, v := range c.bots {
		s.Bots = append(s.Bots, *v)
	}
	for _, v := range c.chats {
		ch := *v
		ch.Members = slices.Clone(v.Members)
		s.Chats = append(s.Chats, ch)
	}
	statuses := c.progressMap()
	for _, v := range c.tasks {
		cp := *v
		if status := statuses[v.ID]; status != v.Status {
			cp.ChildStatus = status
		}
		cp.Merging = c.merging[v.ID]
		s.Tasks = append(s.Tasks, cp)
	}
	for _, v := range c.runs {
		if v.Status == model.Queued || v.Status == model.Running || v.Status == model.Held {
			s.Runs = append(s.Runs, *v)
		}
	}
	for _, v := range c.recent {
		if c.runs[v.ID] != nil && c.chats[v.ChatID] != nil && c.bots[v.BotID] != nil && time.Since(v.Ended) < 2*time.Minute {
			s.Recent = append(s.Recent, v)
		}
	}
	for _, v := range c.cardList() {
		s.Cards = append(s.Cards, *v)
	}
	for _, v := range c.routines {
		s.Routines = append(s.Routines, *v)
	}
	for id := range c.opt.Backends {
		if q, ok := c.quotas[c.quotaKey(id)]; ok {
			s.Quotas[id] = q
		}
	}
	for id, t := range c.trusts {
		if t.On {
			s.Trusts[id] = Trust{Since: t.Since, Notes: len(t.Notes)}
		}
	}
	for key, l := range c.logins {
		s.Logins[key] = l.Login
	}
	for id := range c.bots {
		s.Looks = append(s.Looks, c.lookState(id))
	}
	sort.Slice(s.Looks, func(i, j int) bool { return s.Looks[i].BotID < s.Looks[j].BotID })
	for _, v := range c.folders {
		s.Folders = append(s.Folders, *v)
	}
	sort.Slice(s.Folders, func(i, j int) bool { return s.Folders[i].Created.Before(s.Folders[j].Created) })
	sort.Slice(s.Routines, func(i, j int) bool { return s.Routines[i].Created.Before(s.Routines[j].Created) })
	sort.Slice(s.Bots, func(i, j int) bool { return s.Bots[i].Created.Before(s.Bots[j].Created) })
	sort.Slice(s.Chats, func(i, j int) bool { return s.Chats[i].Created.Before(s.Chats[j].Created) })
	sort.Slice(s.Tasks, func(i, j int) bool { return s.Tasks[i].Num > s.Tasks[j].Num })
	sort.Slice(s.Runs, func(i, j int) bool { return s.Runs[i].Order < s.Runs[j].Order })
	for _, v := range c.found {
		used := slices.ContainsFunc(s.Bots, func(b model.Bot) bool { return b.Backend == v.ID })
		if v.Found || !c.opt.Backends[v.ID].Info().Extra || used {
			s.Backends = append(s.Backends, v)
		}
	}
	return s
}

// State 返回当前状态。
func (c *Core) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshot()
}

// Streams 返回正在进行中的回复，界面重新连上时用。
func (c *Core) Streams() []Stream {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []Stream{}
	for _, a := range c.active {
		out = append(out, a.liveStream())
	}
	return out
}

// Messages 返回 before 之前的一页消息。
func (c *Core) Messages(chat string, before int64) ([]model.Message, error) {
	return c.st.Before(chat, before, 60)
}

// Logs 返回一次运行的完整日志。
func (c *Core) Logs(run string) ([]string, error) { return c.st.Logs(run) }
