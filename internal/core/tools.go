package core

// bot 通过 `kkbots tool …` 调用的命令。身份只认一次性令牌。

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
)

type toolArgs struct {
	Title    string `json:"title"`
	Name     string `json:"name"`
	Intro    string `json:"intro"`
	Soul     string `json:"soul"`
	Detail   string `json:"detail"`
	Assignee string `json:"assignee"`
	Num      int    `json:"num"`
	Status   string `json:"status"`
	Note     string `json:"note"`
	Text     string `json:"text"`
	Path     string `json:"path"`

	Time       string   `json:"time"`
	Days       string   `json:"days"`
	Date       string   `json:"date"`
	EveryHours int      `json:"every_hours"`
	Question   string   `json:"question"`
	Options    []string `json:"options"`
}

// Tool 执行一条 bot 命令，返回给 bot 看的文字。
func (c *Core) Tool(token, name string, raw json.RawMessage) (string, error) {
	var in toolArgs
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return "", fmt.Errorf("参数不是合法的 JSON: %w", err)
		}
	}
	if name == "share_file" { // 要读写文件，不能占着锁
		return c.share(token, in.Path, in.Text)
	}
	var out string
	var logRun string
	err := c.do(func(b *batch) error {
		var a *active
		for _, x := range c.active {
			if token != "" && x.token == token {
				a = x
			}
		}
		if a == nil {
			return errors.New("令牌无效，或者这一轮已经结束")
		}
		r, chat, bot := c.runs[a.runID], c.chats[a.chatID], c.bots[a.botID]
		if r == nil || chat == nil || bot == nil {
			return errors.New("会话已经不存在")
		}
		logRun = a.runID
		var err error
		out, err = c.tool(b, a, r, chat, bot, name, in)
		return err
	})
	if logRun != "" {
		c.log(logRun, fmt.Sprintf("应用命令 %s %s → %s", name, clip(string(raw), 500), clip(out, 300)))
	}
	return out, err
}

func (c *Core) member(chat *model.Chat, name string) (string, error) {
	name = strings.TrimPrefix(strings.TrimSpace(name), "@")
	var names []string
	for _, id := range chat.Members {
		if b := c.bots[id]; b != nil {
			if strings.EqualFold(b.Name, name) || id == name {
				return id, nil
			}
			names = append(names, b.Name)
		}
	}
	return "", fmt.Errorf("群里没有叫「%s」的成员。成员有：%s", name, strings.Join(names, "、"))
}

func (c *Core) tool(b *batch, a *active, r *model.Run, chat *model.Chat, bot *model.Bot, name string, in toolArgs) (string, error) {
	memory := filepath.Join(c.botDir(bot.ID), "MEMORY.md")
	text := strings.TrimSpace(in.Text)
	switch name {
	case "create_task":
		title := strings.TrimSpace(in.Title)
		if title == "" {
			return "", errors.New("title 不能为空")
		}
		assignee := bot.ID
		if in.Assignee != "" {
			id, err := c.member(chat, in.Assignee)
			if err != nil {
				return "", err
			}
			assignee = id
		}
		for _, id := range r.Following {
			if assignee == id {
				return "该成员已在处理原请求，已安排进展回报。请勿重复派活或催办。", nil
			}
		}
		if existing := c.duplicate(chat.ID, assignee, title, in.Detail); existing != nil && existing.ParentID == r.TaskID {
			a.woke[assignee] = true
			if existing.Status == model.InCheck {
				return fmt.Sprintf("任务 #%d 已经做完，在等用户验收，这次没有重新开工。告诉用户这一点；要返工请用户打回。", existing.Num), nil
			}
			return fmt.Sprintf("复用已有任务 #%d，不要再次派发或催办。", existing.Num), nil
		}
		for _, t := range c.tasks {
			if t.ChatID == chat.ID && t.RootID == r.RootID && t.Creator == bot.ID && t.Assignee == assignee && t.Title == title && t.Status != model.Done {
				return fmt.Sprintf("任务 #%d 已经建过了", t.Num), nil
			}
		}
		t := c.newTask(b, chat.ID, clip(title, 80), strings.TrimSpace(in.Detail), assignee, bot.ID, r.RootID)
		t.ParentID = r.TaskID
		a.touched[t.ID], a.woke[assignee] = true, true
		who := c.botName(assignee)
		if assignee == bot.ID {
			who = "自己"
		}
		c.dispatched(b, bot.Name, t, who)
		c.wake(b, bot.ID, &model.Run{BotID: assignee, ChatID: chat.ID, TaskID: t.ID, RootID: r.RootID, Trigger: r.Trigger, Kind: model.TaskRun})
		return fmt.Sprintf("已建任务 #%d，交给%s。应用会在后台叫起执行者，你不用等，做完这一轮就结束。", t.Num, who), nil

	case "update_task":
		var t *model.Task
		for _, x := range c.tasks {
			if x.ChatID == chat.ID && (in.Num != 0 && x.Num == in.Num || in.Num == 0 && x.ID == a.taskID) {
				t = x
			}
		}
		switch {
		case t == nil:
			return "", errors.New("没有这个任务")
		case t.Assignee != bot.ID && t.Creator != bot.ID:
			return "", errors.New("只能更新自己负责或自己派出的任务")
		case t.Status == model.Done:
			return "", errors.New("任务已经完成")
		}
		if in.Note != "" {
			previous := t.Note
			t.Note = clip(strings.TrimSpace(in.Note), 500)
			if t.ID == r.TaskID && t.Note != previous && t.Note != "" {
				a.progress("更新进度")
			}
			if r.Watcher != "" && chat.Leader == r.Watcher && t.ID == r.TaskID && t.Note != previous && t.Note != "" && in.Status == "doing" {
				c.wake(b, bot.ID, &model.Run{BotID: r.Watcher, ChatID: chat.ID, RootID: r.RootID, Kind: model.ReportRun, Note: fmt.Sprintf("任务 #%d 有新进展，请根据本群状态简短同步给用户，不再派活。", t.Num)})
			}
		}
		switch in.Status {
		case "", "doing":
		case "waiting":
			c.setStatus(b, t, model.Waiting)
		case "review":
			c.setStatus(b, t, model.InCheck)
			if a.taskID != t.ID {
				c.reviewCard(b, r, t)
			}
		default:
			return "", errors.New("status 只能是 waiting、review 或 doing；完成由用户决定")
		}
		a.touched[t.ID] = true
		b.put("task", t.ID, t)
		return "已更新", nil

	case "all_done":
		return c.allDone(b, r, chat, bot, text)

	case "tell_task", "stop_task":
		var t *model.Task
		for _, x := range c.tasks {
			if x.ChatID == chat.ID && x.Num == in.Num {
				t = x
			}
		}
		switch {
		case t == nil:
			return "", errors.New("没有这个任务")
		case t.Assignee != bot.ID && t.Creator != bot.ID && bot.ID != chat.Leader:
			return "", errors.New("只能管自己负责或自己派出的任务")
		case t.Status == model.Done || t.Status == model.InCheck:
			return "", errors.New("任务已经做完了。要改的话让用户打回，或者另建一个")
		case t.ID == a.taskID:
			return "", errors.New("这就是你正在做的任务，直接做")
		}
		if name == "tell_task" {
			if text == "" {
				return "", errors.New("text 不能为空")
			}
			return c.tellTask(b, t, text), nil
		}
		if r.Trigger == "" || r.Trigger != r.RootID {
			return "", errors.New("只有用户叫停时才能停")
		}
		c.stopTask(b, t)
		return "已停下", nil

	case "undo_task":
		var t *model.Task
		for _, x := range c.tasks {
			if x.ChatID == chat.ID && x.Num == in.Num {
				t = x
			}
		}
		switch {
		case r.Trigger == "" || r.Trigger != r.RootID:
			return "", errors.New("只有用户说要退回时才能退")
		case t == nil:
			return "", errors.New("没有这个任务。用 list_tasks 看编号")
		case len(t.Changes) == 0:
			return "", errors.New("它没有改过文件，不用退")
		case t.Dropped:
			return "", errors.New("已经退回过了")
		case c.hasLiveRun(t.ID):
			return "", errors.New("它还在做，先用 stop_task 停掉")
		}
		id, num, chatID := t.ID, t.Num, chat.ID
		b.after = append(b.after, func() {
			c.wg.Add(1)
			go func() {
				defer c.wg.Done()
				if err := c.DiscardTask(id); err != nil {
					_ = c.do(func(b *batch) error { c.notice(b, chatID, fmt.Sprintf("#%d 没能退回：%v", num, err)); return nil })
				}
			}()
		})
		return "正在退回，结果会显示在聊天里", nil

	case "list_tasks":
		statuses := c.progressMap()
		var list []*model.Task
		for _, t := range c.tasks {
			if t.ChatID == chat.ID {
				list = append(list, t)
			}
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Num < list[j].Num })
		var lines []string
		for _, t := range list {
			lines = append(lines, fmt.Sprintf("#%d [%s] %s（%s） %s", t.Num, statuses[t.ID], t.Title, c.botName(t.Assignee), t.Note))
		}
		if chat.Kind == model.Group {
			if live := c.liveChats(chat.ID, r.ID); live != "" {
				lines = append(lines, live)
			}
		}
		if len(lines) == 0 {
			return "还没有任务", nil
		}
		return strings.Join(lines, "\n"), nil

	case "ask_user":
		q := strings.TrimSpace(in.Question)
		if q == "" {
			return "", errors.New("question 不能为空")
		}
		if c.away(chat.ID) != nil {
			c.jot(b, chat.ID, bot.Name+" 本来想问你："+q)
			return "用户放手了，不会回答。你自己选最稳妥、能退回的做法接着做，把怎么定的写进最后的汇总。", nil
		}
		m := c.message(chat.ID, bot.ID, model.Question, "")
		m.RunID, m.TaskID, m.RootID = r.ID, r.TaskID, r.RootID
		m.Card = &model.Card{Title: q, Options: in.Options}
		if len(m.Card.Options) > 6 {
			m.Card.Options = m.Card.Options[:6]
		}
		a.asked = true
		if t := c.tasks[a.taskID]; t != nil {
			c.setStatus(b, t, model.Waiting)
		}
		c.addCard(b, m, "decide")
		return "问题已经发给用户。现在结束这一轮，用户回答后应用会再叫你。", nil

	case "remember":
		if text == "" {
			return "", errors.New("text 不能为空")
		}
		if secret.MatchString(text) {
			return "", errors.New("这像是密码或密钥，不能写进记忆。告诉用户放在环境变量或钥匙串里")
		}
		if strings.Contains(readFile(memory), "- "+strings.Join(strings.Fields(text), " ")+"\n") {
			return "已经记过了", nil
		}
		if err := appendLine(memory, text); err != nil {
			return "", err
		}
		// 记的内容只给用户和它自己看，发送者记成它，别的 bot 组上下文时跳过。
		m := c.message(chat.ID, bot.ID, model.Notice, fmt.Sprintf("%s 记住了：%s", bot.Name, clip(text, 80)))
		b.add = append(b.add, m)
		return "记住了", nil

	case "forget":
		if text == "" {
			return "", errors.New("text 不能为空")
		}
		lines := strings.Split(readFile(memory), "\n")
		kept := slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return strings.HasPrefix(l, "- ") && strings.Contains(l, text) })
		if len(kept) == len(lines) {
			return "", errors.New("记忆里没有找到这段")
		}
		if err := writeFile(memory, strings.Join(kept, "\n")); err != nil {
			return "", err
		}
		return fmt.Sprintf("删了 %d 条", len(lines)-len(kept)), nil

	case "propose_bot":
		return c.proposeBot(b, r, chat, bot, in)

	case "propose_skill":
		return c.proposeSkill(b, r, chat, bot, in.Name)

	case "propose_routine":
		return c.proposeRoutine(b, r, chat, bot, in)

	case "list_routines":
		var lines []string
		for _, x := range c.chatRoutines(chat.ID) {
			state := "下次 " + x.Next.Format("1月2日 15:04")
			if !x.On {
				state = "已暂停"
			}
			lines = append(lines, fmt.Sprintf("「%s」%s，交给%s，%s", x.Title, whenText(x), c.botName(x.BotID), state))
		}
		if len(lines) == 0 {
			return "这个会话还没有定时任务", nil
		}
		return strings.Join(lines, "\n"), nil

	case "pause_routine":
		for _, x := range c.chatRoutines(chat.ID) {
			if x.On && x.Title == strings.TrimSpace(in.Title) {
				x.On, x.Next = false, time.Time{}
				b.put("routine", x.ID, x)
				c.notice(b, chat.ID, fmt.Sprintf("%s 暂停了定时「%s」", bot.Name, x.Title))
				return "已暂停，用户可以在任务面板里恢复", nil
			}
		}
		return "", errors.New("没有正在生效的同名定时任务，先用 list_routines 看看")

	case "propose_common":
		if text == "" {
			return "", errors.New("text 不能为空")
		}
		m := c.message(chat.ID, bot.ID, model.Proposal, "")
		m.RunID, m.RootID = r.ID, r.RootID
		m.Card = &model.Card{Title: bot.Name + " 提议写进通识", Detail: text}
		c.addCard(b, m, "decide")
		return "已提议，用户同意后才会写入", nil
	}
	return "", fmt.Errorf("没有叫 %s 的命令", name)
}
