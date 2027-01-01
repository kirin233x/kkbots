package core

// 用户在界面上的操作。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/mention"
	"github.com/kirin233x/kkbots/internal/model"
)

func (c *Core) members(chat *model.Chat) []mention.Member {
	var out []mention.Member
	for _, id := range chat.Members {
		if b := c.bots[id]; b != nil {
			out = append(out, mention.Member{ID: id, Name: b.Name})
		}
	}
	return out
}

// Send 发一条用户消息。@某个 bot 由它回答，@所有人 每个都回答，没有 @ 由主 bot 回答。
func (c *Core) Send(chatID, text string, files ...string) error {
	text = strings.TrimSpace(text)
	if text == "" && len(files) == 0 {
		return errors.New("消息是空的")
	}
	return c.do(func(b *batch) error {
		chat := c.chats[chatID]
		if chat == nil {
			return errors.New("这个会话不存在了")
		}
		attached, err := c.take(b, chatID, files)
		if err != nil {
			return err
		}
		m := c.message(chatID, model.UserID, model.Text, text)
		m.RootID, m.Files = m.ID, attached
		var targets []string
		if chat.Kind == model.Direct {
			targets = chat.Members
		} else {
			res := mention.Parse(text, c.members(chat))
			switch {
			case res.Everyone:
				targets = chat.Members
			case len(res.IDs) > 0:
				targets = res.IDs
			case chat.Leader != "":
				targets = []string{chat.Leader}
			}
		}
		c.nameTopic(b, chat, text)
		b.add = append(b.add, m)
		c.root(b, m.ID, chatID)
		for _, id := range targets {
			if c.bots[id] != nil {
				q := c.enqueue(b, &model.Run{BotID: id, ChatID: chatID, RootID: m.ID, Trigger: m.ID, Kind: model.ChatRun})
				c.offer(b, q, m)
				if chat.Kind == model.Group && id == chat.Leader && wantsUpdates(text) {
					for _, other := range c.runs {
						if other.ChatID == chatID && other.BotID != id && other.RootID != m.ID && other.Kind != model.ReportRun && (other.Status == model.Running || other.Status == model.Queued) {
							if !slices.Contains(q.Following, other.BotID) {
								q.Following = append(slices.Clone(q.Following), other.BotID)
							}
							other.Watcher = id
							b.put("run", other.ID, other)
						}
					}
				}
			}
		}
		if len(targets) == 0 {
			c.notice(b, chatID, "群里没有人能回答，先加个成员。")
		}
		return nil
	})
}

// Stop 让一个会话里的所有活立刻停手，之后的连锁也不再触发。
func (c *Core) Stop(chatID string) error {
	return c.do(func(b *batch) error {
		if c.chats[chatID] == nil {
			return errors.New("这个会话不存在了")
		}
		if c.stopChat(b, chatID) {
			c.notice(b, chatID, "已停止")
		}
		return nil
	})
}

// stopChat 返回是否真的停了什么。
func (c *Core) stopChat(b *batch, chatID string) bool {
	stopped := false
	for _, a := range c.active {
		if a.chatID == chatID {
			a.cancel(errStopped)
			stopped = true
		}
	}
	for _, r := range c.runs {
		if r.ChatID == chatID && (r.Status == model.Queued || r.Status == model.Held) {
			r.Status, r.Ended = model.Stopped, time.Now()
			b.put("run", r.ID, r)
			stopped = true
			if t := c.tasks[r.TaskID]; t != nil && t.Status != model.Done && t.Status != model.InCheck {
				c.setStatus(b, t, model.Todo)
				t.Note = "已停止"
			}
		}
	}
	for _, r := range c.roots {
		if r.ChatID == chatID && !r.Stopped {
			r.Stopped = true
			b.put("root", r.ID, r)
		}
	}
	for _, card := range c.cardList() {
		if card.ChatID == chatID && (card.Kind == model.Permission || card.Kind == model.Limit) {
			c.closeCard(b, card.ID, model.CardExpired, "")
		}
	}
	return stopped
}

// MarkRead 把会话标为已读。
func (c *Core) MarkRead(chatID string) error {
	return c.do(func(b *batch) error {
		if chat := c.chats[chatID]; chat != nil && chat.ReadSeq != chat.LastSeq {
			chat.ReadSeq = chat.LastSeq
			b.put("chat", chat.ID, chat)
		}
		return nil
	})
}

// NewTopic 让这个会话里的 bot 忘掉之前的对话，从现在开始。聊天记录保留。
func (c *Core) NewTopic(chatID string) error {
	return c.do(func(b *batch) error {
		chat := c.chats[chatID]
		if chat == nil {
			return errors.New("这个会话不存在了")
		}
		c.stopChat(b, chatID)
		m := c.message(chatID, model.SystemID, model.Notice, "新话题：成员不再带着上面的对话")
		b.add = append(b.add, m)
		for _, id := range chat.Members {
			key := chatKey(chatID, id)
			s := c.sessions[key]
			if s == nil {
				s = &session{Key: key}
				c.sessions[key] = s
			}
			s.ID, s.Cursor, s.Floor = "", chat.LastSeq, chat.LastSeq
			b.put("session", key, s)
		}
		return nil
	})
}

// AnswerCard 处理卡片。yes 表示允许、同意、继续或通过；text 是附言、回答或打回原因。
func (c *Core) AnswerCard(id string, yes bool, text string) error {
	text = strings.TrimSpace(text)
	c.mu.Lock()
	card := c.cards[id]
	review := card != nil && card.Kind == model.Review && yes && c.tasks[card.TaskID] != nil
	c.mu.Unlock()
	if review {
		return c.accept(card.TaskID)
	}
	return c.do(func(b *batch) error {
		card := c.cards[id]
		if card == nil {
			return errors.New("这张卡片已经处理过了")
		}
		m, err := c.st.Message(id)
		if err != nil || m.Card == nil {
			return errors.New("找不到这张卡片")
		}
		status := model.CardNo
		if yes {
			status = model.CardYes
		}
		switch card.Kind {
		case model.Permission:
			ch := c.pending[id]
			if ch == nil {
				c.closeCard(b, id, model.CardExpired, "")
				return nil
			}
			delete(c.pending, id)
			ch <- decision{ok: yes, note: text}
		case model.Question:
			if !yes {
				break // 不回答，关掉卡片
			}
			if text == "" {
				return errors.New("请填写回答")
			}
			c.answerQuestion(b, card, m, text)
		case model.Proposal:
			if yes {
				if text == "" {
					text = m.Card.Detail
				}
				if err := c.appendCommon(text); err != nil {
					return err
				}
			}
		case model.Idea:
			if err := c.answerIdea(b, card, m, yes); err != nil {
				return err
			}
		case model.NewBot:
			if yes {
				if err := c.answerNewBot(b, card, m); err != nil {
					return err
				}
			}
		case model.ShareSkill:
			if yes {
				if err := c.moveSkill(card.BotID, m.Card.Title); err != nil {
					return err
				}
			}
		case model.Schedule:
			if yes && m.Card.Routine != nil {
				r := *m.Card.Routine
				if err := c.checkRoutine(&r); err != nil {
					return err
				}
				r.ID, r.Created, r.On = newID("s"), time.Now(), true
				r.Next = nextTime(&r, c.now())
				c.routines[r.ID] = &r
				b.put("routine", r.ID, &r)
			}
		case model.Limit:
			c.answerLimit(b, card.RootID, yes)
		case model.Timeout:
			c.answerTimeout(b, card, yes)
		case model.Review:
			t := c.tasks[card.TaskID]
			if t == nil {
				c.closeCard(b, id, model.CardExpired, "")
				return nil
			}
			if c.merging[t.ID] {
				return errors.New("正在处理这个任务的改动，稍等一下")
			}
			if text == "" {
				return errors.New("打回时写一句原因")
			}
			c.reject(b, t, text)
		}
		c.closeCard(b, id, status, text)
		return nil
	})
}

func (c *Core) answerQuestion(b *batch, card *PendingCard, m model.Message, answer string) {
	note := fmt.Sprintf("你之前问用户：「%s」\n用户回答：「%s」", m.Card.Title, answer)
	root := newID("u")
	if t := c.tasks[card.TaskID]; t != nil && t.Status != model.Done {
		c.setStatus(b, t, model.Todo)
		t.RootID, t.Note, t.Reported = root, "", false
		c.root(b, root, t.ChatID)
		c.enqueue(b, &model.Run{BotID: t.Assignee, ChatID: t.ChatID, TaskID: t.ID, RootID: root, Kind: model.TaskRun, Note: note})
		return
	}
	if c.bots[card.BotID] != nil && c.chats[card.ChatID] != nil {
		next := c.root(b, root, card.ChatID)
		next.From = card.RootID
		if old := c.roots[card.RootID]; old != nil && old.From != "" {
			next.From = old.From
		}
		c.enqueue(b, &model.Run{BotID: card.BotID, ChatID: card.ChatID, RootID: root, Kind: model.ChatRun, Note: note})
	}
}

func (c *Core) answerLimit(b *batch, rootID string, yes bool) {
	root := c.roots[rootID]
	if root == nil {
		return
	}
	root.Card = ""
	if yes {
		root.Limit = root.Count + c.settings.ChainLimit
	} else {
		root.Stopped = true
	}
	b.put("root", root.ID, root)
	for _, r := range c.runs {
		if r.RootID != rootID || r.Status != model.Held {
			continue
		}
		if yes {
			r.Status = model.Queued
		} else {
			r.Status, r.Ended = model.Stopped, time.Now()
			if t := c.tasks[r.TaskID]; t != nil {
				t.Note = "到了互相点名上限，没有开工"
				b.put("task", t.ID, t)
			}
		}
		b.put("run", r.ID, r)
	}
}

func (c *Core) answerTimeout(b *batch, card *PendingCard, yes bool) {
	old := c.runs[card.RunID]
	t := c.tasks[card.TaskID]
	if !yes {
		if t != nil && t.Status == model.Waiting {
			c.setStatus(b, t, model.Todo)
		}
		if t == nil && old != nil && len(old.Changes) > 0 && c.chats[old.ChatID] != nil {
			// 不再继续，但已经改了的要让用户看到。
			c.autoTask(b, &active{changes: old.Changes}, old, "没做完，这是出错之前改的。")
			old.Changes = nil
			b.put("run", old.ID, old)
		}
		return
	}
	if old == nil || c.bots[old.BotID] == nil || c.chats[old.ChatID] == nil {
		return
	}
	root := newID("u")
	c.root(b, root, old.ChatID)
	next := &model.Run{BotID: old.BotID, ChatID: old.ChatID, TaskID: old.TaskID, RootID: root, Trigger: old.Trigger, Kind: old.Kind, Changed: old.Changed, Before: old.Before,
		Note: "上一次没有做完（超时或出错）。先检查现状，接着做，不要重复做已经做过的事。"}
	if t != nil {
		c.setStatus(b, t, model.Todo)
		t.Note, t.RootID, t.Reported = "", root, false
	}
	c.enqueue(b, next)
}

// ---- 任务 ----

func (c *Core) newTask(b *batch, chat, title, detail, assignee, creator, root string) *model.Task {
	num := 0
	for _, t := range c.tasks {
		num = max(num, t.Num)
		for _, old := range t.Merged {
			num = max(num, old.Num)
		}
	}
	id := newID("t")
	t := &model.Task{ID: id, Num: num + 1, ChatID: chat, Title: title, Detail: detail, Assignee: assignee, Creator: creator,
		Status: model.Todo, RootID: root, Session: "task:" + id, Created: time.Now(), Updated: time.Now()}
	c.tasks[id] = t
	b.put("task", id, t)
	return t
}

// Created 是建任务的结果。Existing 表示已经有一件同样的，没有另建。
type Created struct {
	ID       string `json:"id"`
	Num      int    `json:"num"`
	Existing bool   `json:"existing"`
}

// CreateTask 是用户自己建任务并指派。
func (c *Core) CreateTask(chatID, title, detail, assignee string) (Created, error) {
	title = strings.TrimSpace(title)
	var out Created
	err := c.do(func(b *batch) error {
		chat := c.chats[chatID]
		switch {
		case chat == nil:
			return errors.New("这个会话不存在了")
		case title == "":
			return errors.New("任务要有标题")
		case !slices.Contains(chat.Members, assignee) || c.bots[assignee] == nil:
			return errors.New("请从群成员里选一个执行者")
		}
		if t := c.duplicate(chatID, assignee, title, detail); t != nil {
			out = Created{ID: t.ID, Num: t.Num, Existing: true}
			return nil // 用户重复提交时幂等返回，不再派发
		}
		t := c.startTask(b, chatID, title, strings.TrimSpace(detail), assignee)
		out = Created{ID: t.ID, Num: t.Num}
		return nil
	})
	return out, err
}

// startTask 以用户的名义建任务并开工。需要持有锁。
func (c *Core) startTask(b *batch, chatID, title, detail, assignee string) *model.Task {
	root := newID("u")
	t := c.newTask(b, chatID, title, detail, assignee, model.UserID, root)
	c.root(b, root, chatID)
	c.dispatched(b, c.settings.UserName, t, c.botName(assignee))
	c.enqueue(b, &model.Run{BotID: assignee, ChatID: chatID, TaskID: t.ID, RootID: root, Kind: model.TaskRun})
	return t
}

func (c *Core) hasLiveRun(taskID string) bool {
	for _, r := range c.runs {
		if r.TaskID == taskID && (r.Status == model.Queued || r.Status == model.Running || r.Status == model.Held) {
			return true
		}
	}
	return false
}

func (c *Core) userTask(id string, fn func(*batch, *model.Task) error) error {
	return c.do(func(b *batch) error {
		t := c.tasks[id]
		if t == nil {
			return errors.New("这个任务不存在了")
		}
		if c.merging[id] {
			return errors.New("正在处理这个任务的改动，稍等一下")
		}
		return fn(b, t)
	})
}

func (c *Core) approve(b *batch, t *model.Task) {
	c.setStatus(b, t, model.Done)
	c.discardCopy(b, t)
	if parent := c.tasks[t.ParentID]; parent != nil {
		c.report(b, parent)
	}
	t.Note = ""
	for _, card := range c.cardList() {
		if card.TaskID == t.ID {
			c.closeCard(b, card.ID, model.CardYes, "")
		}
	}
}

func (c *Core) reject(b *batch, t *model.Task, reason string) {
	for _, card := range c.cardList() {
		if card.TaskID == t.ID {
			c.closeCard(b, card.ID, model.CardNo, brief(reason))
		}
	}
	c.restart(b, t, "用户打回了上次的结果。原因："+reason)
	t.Note = "打回：" + brief(reason)
}

// brief 把可能带着逐行批注的长原因缩成一行，给卡片和备注用。完整的已经交给执行者了。
func brief(s string) string {
	return clip(strings.Join(strings.Fields(s), " "), 160)
}

// restart 让任务接着原来的会话再做一次。
func (c *Core) restart(b *batch, t *model.Task, note string) {
	root := newID("u")
	c.root(b, root, t.ChatID)
	c.setStatus(b, t, model.Todo)
	t.RootID = root
	c.enqueue(b, &model.Run{BotID: t.Assignee, ChatID: t.ChatID, TaskID: t.ID, RootID: root, Kind: model.TaskRun, Note: note})
}

// ApproveTask 把任务标为完成。只有用户能这么做。
func (c *Core) ApproveTask(id string) error {
	return c.accept(id)
}

// RejectTask 打回任务。
func (c *Core) RejectTask(id, reason string) error {
	reason = strings.TrimSpace(reason)
	return c.userTask(id, func(b *batch, t *model.Task) error {
		switch {
		case reason == "":
			return errors.New("打回时写一句原因")
		case c.hasLiveRun(id):
			return errors.New("任务还在进行")
		case c.bots[t.Assignee] == nil:
			return errors.New("执行者已经删除")
		}
		c.reject(b, t, reason)
		return nil
	})
}

// StartTask 开始或继续一个停着的任务。
func (c *Core) StartTask(id string) error {
	return c.userTask(id, func(b *batch, t *model.Task) error {
		switch {
		case c.hasLiveRun(id):
			return errors.New("任务已经在排队或进行中")
		case c.bots[t.Assignee] == nil:
			return errors.New("执行者已经删除")
		case c.chats[t.ChatID] == nil:
			return errors.New("会话已经删除")
		}
		for _, card := range c.cardList() {
			if card.TaskID == id {
				c.closeCard(b, card.ID, model.CardExpired, "")
			}
		}
		t.Note = ""
		c.restart(b, t, "用户让你接着做。先检查现状。")
		return nil
	})
}

// StopTask 只停这一个任务。
func (c *Core) StopTask(id string) error {
	return c.userTask(id, func(b *batch, t *model.Task) error {
		for _, a := range c.active {
			if a.taskID == id {
				a.cancel(errStopped)
			}
		}
		for _, r := range c.runs {
			if r.TaskID == id && (r.Status == model.Queued || r.Status == model.Held) {
				r.Status = model.Stopped
				b.put("run", r.ID, r)
				c.setStatus(b, t, model.Todo)
				t.Note = stoppedNote
				c.report(b, t)
			}
		}
		return nil
	})
}

func (c *Core) deleteTask(b *batch, t *model.Task) {
	for _, a := range c.active {
		if a.taskID == t.ID {
			a.cancel(errStopped)
		}
	}
	for _, r := range c.runs {
		if r.TaskID == t.ID && (r.Status == model.Queued || r.Status == model.Held) {
			r.Status = model.Stopped
			b.put("run", r.ID, r)
		}
	}
	for _, card := range c.cardList() {
		if card.TaskID == t.ID {
			c.closeCard(b, card.ID, model.CardExpired, "")
		}
	}
	if t.Copy != nil {
		c.removeCopy(b, t.ID, *t.Copy)
	}
	delete(c.tasks, t.ID)
	b.del("task", t.ID)
}

// DeleteTask 删除任务。
func (c *Core) DeleteTask(id string) error {
	return c.userTask(id, func(b *batch, t *model.Task) error {
		c.deleteTask(b, t)
		c.report(b, t)
		return nil
	})
}

// ---- bot 与群 ----

// BotInput 是新建或修改 bot 时填的内容。
type BotInput struct {
	Name    string `json:"name"`
	Avatar  string `json:"avatar"`
	Color   string `json:"color"`
	Intro   string `json:"intro"`
	Backend string `json:"backend"`
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	Workdir string `json:"workdir"`
}

func (c *Core) checkBot(id string, in *BotInput) error {
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case in.Name == "":
		return errors.New("给它起个名字")
	case len([]rune(in.Name)) > 20:
		return errors.New("名字太长了，20 个字以内")
	case strings.ContainsAny(in.Name, "@＠ \t\n/`"):
		return errors.New("名字里不能有空格、@ 或斜杠")
	case slices.Contains([]string{"所有人", "全体", "all", "everyone", "user", "system", "系统"}, strings.ToLower(in.Name)):
		return errors.New("这个名字是保留的")
	}
	for _, b := range c.bots {
		if b.ID != id && strings.EqualFold(b.Name, in.Name) {
			return errors.New("已经有同名的 bot")
		}
	}
	if c.opt.Backends[in.Backend] == nil {
		return errors.New("请选择后端")
	}
	in.Model, in.Effort = strings.TrimSpace(in.Model), strings.TrimSpace(in.Effort)
	if in.Color == "" {
		in.Color = "#5b7bf0"
	}
	if strings.TrimSpace(in.Workdir) == "" {
		in.Workdir = c.opt.Workdir
	}
	if rest, ok := strings.CutPrefix(in.Workdir, "~/"); ok {
		in.Workdir = filepath.Join(homeOf(c.opt.BaseEnv), rest)
	}
	if !filepath.IsAbs(in.Workdir) {
		return errors.New("工作目录要填完整路径")
	}
	in.Workdir = filepath.Clean(in.Workdir)
	if r, err := filepath.Rel(c.opt.DataDir, in.Workdir); err == nil && !strings.HasPrefix(r, "..") {
		return errors.New("工作目录不能放在应用数据目录里")
	}
	if err := os.MkdirAll(in.Workdir, 0o755); err != nil {
		return fmt.Errorf("工作目录建不出来: %w", err)
	}
	return nil
}

func (c *Core) directChat(b *batch, bot *model.Bot) {
	ch := &model.Chat{ID: "dm-" + bot.ID, Kind: model.Direct, Name: bot.Name, Members: []string{bot.ID}, Leader: bot.ID, Created: time.Now(), LastAt: time.Now()}
	c.chats[ch.ID] = ch
	b.put("chat", ch.ID, ch)
}

// CreateBot 新建 bot，返回它的 id。soul 为空时用模板。
func (c *Core) CreateBot(in BotInput, soul string) (id string, err error) {
	err = c.do(func(b *batch) error {
		id, err = c.createBot(b, in, soul)
		return err
	})
	return id, err
}

// createBot 需要持有锁。
func (c *Core) createBot(b *batch, in BotInput, soul string) (string, error) {
	if err := c.checkBot("", &in); err != nil {
		return "", err
	}
	bot := &model.Bot{ID: newID("b"), Name: in.Name, Avatar: in.Avatar, Color: in.Color, Intro: in.Intro,
		Backend: in.Backend, Model: in.Model, Effort: in.Effort, Workdir: in.Workdir, Created: time.Now()}
	if strings.TrimSpace(soul) == "" {
		soul = starterSoul(bot.Name, bot.Intro)
	}
	if err := c.ensureDirs(*bot); err != nil {
		return "", err
	}
	if err := writeFile(filepath.Join(c.botDir(bot.ID), "SOUL.md"), soul); err != nil {
		return "", err
	}
	c.bots[bot.ID] = bot
	b.put("bot", bot.ID, bot)
	c.directChat(b, bot)
	return bot.ID, nil
}

// UpdateBot 修改 bot。
func (c *Core) UpdateBot(id string, in BotInput) error {
	return c.do(func(b *batch) error {
		bot := c.bots[id]
		if bot == nil {
			return errors.New("这个 bot 不存在了")
		}
		if err := c.checkBot(id, &in); err != nil {
			return err
		}
		bot.Name, bot.Avatar, bot.Color, bot.Intro = in.Name, in.Avatar, in.Color, in.Intro
		bot.Backend, bot.Model, bot.Effort, bot.Workdir = in.Backend, in.Model, in.Effort, in.Workdir
		b.put("bot", id, bot)
		if ch := c.chats["dm-"+id]; ch != nil {
			ch.Name = bot.Name
			b.put("chat", ch.ID, ch)
		}
		return nil
	})
}

func (c *Core) deleteChat(b *batch, chat *model.Chat) {
	for _, t := range c.topics(chat.ID) {
		c.deleteChat(b, t)
	}
	c.stopChat(b, chat.ID)
	for _, a := range c.active {
		if a.chatID == chat.ID {
			delete(c.runs, a.runID)
			b.del("run", a.runID)
		}
	}
	for _, t := range c.tasks {
		if t.ChatID == chat.ID {
			c.deleteTask(b, t)
		}
	}
	for _, card := range c.cardList() {
		if card.ChatID == chat.ID {
			delete(c.cards, card.ID)
			b.del("card", card.ID)
		}
	}
	for key, s := range c.sessions {
		if strings.HasPrefix(key, "chat:"+chat.ID+":") {
			delete(c.sessions, s.Key)
			b.del("session", key)
		}
	}
	b.wipe = append(b.wipe, chat.ID)
	c.dropFiles(b, chat.ID)
	for id, r := range c.routines {
		if r.ChatID == chat.ID {
			delete(c.routines, id)
			b.del("routine", id)
		}
	}
	delete(c.chats, chat.ID)
	b.del("chat", chat.ID)
}

// DeleteBot 删除 bot。它的文件夹挪到回收目录，不直接抹掉。
func (c *Core) DeleteBot(id string) error {
	return c.do(func(b *batch) error {
		bot := c.bots[id]
		if bot == nil {
			return errors.New("这个 bot 不存在了")
		}
		for _, a := range c.active {
			if a.botID == id {
				a.cancel(errStopped)
			}
		}
		for _, r := range c.runs {
			if r.BotID == id && (r.Status == model.Queued || r.Status == model.Held) {
				r.Status = model.Stopped
				b.put("run", r.ID, r)
			}
		}
		for key, r := range c.routines {
			if r.BotID == id {
				delete(c.routines, key)
				b.del("routine", key)
			}
		}
		if cancel := c.tidying[id]; cancel != nil {
			cancel()
		}
		if cancel := c.tidying[lookKey(id)]; cancel != nil {
			cancel()
		}
		delete(c.upkeeps, id)
		b.del("upkeep", id)
		delete(c.looks, id)
		b.del("look", id)
		var gone []*model.Task
		for _, t := range c.tasks {
			if t.Assignee == id && t.Status != model.Done {
				c.deleteTask(b, t)
				gone = append(gone, t)
			}
		}
		for _, t := range gone {
			c.report(b, t)
		}
		for _, card := range c.cardList() {
			if card.BotID == id {
				c.closeCard(b, card.ID, model.CardExpired, "")
			}
		}
		if dm := c.chats["dm-"+id]; dm != nil {
			c.deleteChat(b, dm)
		}
		for _, ch := range c.chats {
			if i := slices.Index(ch.Members, id); i >= 0 {
				ch.Members = slices.Delete(slices.Clone(ch.Members), i, i+1)
				if ch.Leader == id {
					ch.Leader = ""
					if len(ch.Members) > 0 {
						ch.Leader = ch.Members[0]
					}
				}
				b.put("chat", ch.ID, ch)
			}
		}
		trash := filepath.Join(c.opt.DataDir, "trash")
		if err := os.MkdirAll(trash, 0o700); err == nil {
			_ = os.Rename(c.botDir(id), filepath.Join(trash, id+"-"+time.Now().Format("20060102-150405")))
		}
		delete(c.bots, id)
		b.del("bot", id)
		return nil
	})
}

// SaveGroup 新建（id 为空）或修改一个群。
func (c *Core) SaveGroup(id, name string, members []string, leader string) (string, error) {
	name = strings.TrimSpace(name)
	err := c.do(func(b *batch) error {
		switch {
		case name == "":
			return errors.New("给群起个名字")
		case len(members) == 0:
			return errors.New("至少选一个成员")
		}
		var list []string
		for _, m := range members {
			if c.bots[m] == nil {
				return errors.New("有成员已经不存在了")
			}
			if !slices.Contains(list, m) {
				list = append(list, m)
			}
		}
		if !slices.Contains(list, leader) {
			return errors.New("主 bot 要从成员里选")
		}
		ch := c.chats[id]
		if id == "" {
			ch = &model.Chat{ID: newID("g"), Kind: model.Group, Created: time.Now(), LastAt: time.Now()}
			id = ch.ID
			c.chats[id] = ch
		} else if ch == nil || ch.Kind != model.Group || ch.Parent != "" {
			return errors.New("这个群不存在了")
		}
		ch.Name, ch.Members, ch.Leader = name, list, leader
		b.put("chat", ch.ID, ch)
		for _, t := range c.topics(ch.ID) { // 话题的成员跟着群走
			t.Members, t.Leader = slices.Clone(list), leader
			b.put("chat", t.ID, t)
		}
		return nil
	})
	return id, err
}

// DeleteGroup 删群，不删 bot。
func (c *Core) DeleteGroup(id string) error {
	return c.do(func(b *batch) error {
		ch := c.chats[id]
		if ch == nil || ch.Kind != model.Group || ch.Parent != "" {
			return errors.New("这个群不存在了")
		}
		c.deleteChat(b, ch)
		return nil
	})
}

// SaveSettings 保存设置。
func (c *Core) SaveSettings(s model.Settings) error {
	return c.do(func(b *batch) error {
		if s.ChainLimit < 1 || s.ChainLimit > 100 {
			return errors.New("互相点名上限要在 1 到 100 之间")
		}
		if s.Concurrency < 1 || s.Concurrency > 10 {
			return errors.New("同时进行的任务数要在 1 到 10 之间")
		}
		if s.TimeoutMinutes < 1 || s.TimeoutMinutes > 24*60 {
			return errors.New("任务时限要在 1 到 1440 分钟之间")
		}
		if s.PermissionMode != "auto" && s.PermissionMode != "all" {
			return errors.New("权限模式不对")
		}
		if strings.TrimSpace(s.UserName) == "" {
			s.UserName = "我"
		}
		for k, v := range s.Paths {
			if v = strings.TrimSpace(v); v == "" {
				delete(s.Paths, k)
			} else {
				s.Paths[k] = v
			}
		}
		s.Accounts = c.settings.Accounts // 换账号走 UseAccount，界面手里的可能是旧的
		c.settings = s
		c.locate()
		b.put("settings", "settings", &c.settings)
		return nil
	})
}

// ---- 文件 ----

// BotFiles 是 bot 文件夹里用户能看能改的东西。
type BotFiles struct {
	Dir    string  `json:"dir"`
	Soul   string  `json:"soul"`
	Memory string  `json:"memory"`
	Skills []Skill `json:"skills"`
	Tidied Tidied  `json:"tidied"`
}

func (c *Core) botDir(id string) string { return filepath.Join(c.opt.DataDir, "bots", id) }

func (c *Core) commonPath() string { return filepath.Join(c.opt.DataDir, "shared", "COMMON.md") }

func (c *Core) ensureDirs(b model.Bot) error {
	if err := os.MkdirAll(filepath.Join(c.botDir(b.ID), "skills"), 0o700); err != nil {
		return err
	}
	return os.MkdirAll(b.Workdir, 0o755)
}

func readFile(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

func writeFile(path, text string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (c *Core) exists(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bots[id] != nil
}

// BotFiles 读 bot 的人格、记忆和技能。
func (c *Core) BotFiles(id string) (BotFiles, error) {
	if !c.exists(id) {
		return BotFiles{}, errors.New("这个 bot 不存在了")
	}
	dir := c.botDir(id)
	return BotFiles{Dir: dir, Soul: readFile(filepath.Join(dir, "SOUL.md")), Memory: readFile(filepath.Join(dir, "MEMORY.md")), Skills: c.skills(id), Tidied: c.lastTidy(id)}, nil
}

// SaveBotFile 保存 SOUL.md 或 MEMORY.md。
func (c *Core) SaveBotFile(id, name, text string) error {
	if !c.exists(id) {
		return errors.New("这个 bot 不存在了")
	}
	if name != "SOUL.md" && name != "MEMORY.md" {
		return errors.New("只能改 SOUL.md 和 MEMORY.md")
	}
	return writeFile(filepath.Join(c.botDir(id), name), text)
}

// Common 返回通识。
func (c *Core) Common() string { return readFile(c.commonPath()) }

// SaveCommon 是用户直接改通识。
func (c *Core) SaveCommon(text string) error { return writeFile(c.commonPath(), text) }

func appendLine(path, line string) error {
	old := readFile(path)
	if old != "" && !strings.HasSuffix(old, "\n") {
		old += "\n"
	}
	return writeFile(path, old+"- "+strings.Join(strings.Fields(line), " ")+"\n")
}

func (c *Core) appendCommon(line string) error { return appendLine(c.commonPath(), line) }
