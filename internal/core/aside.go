package core

// 忙的时候也能聊：bot 手上的活还没做完，用户又说了一句，就另开一个小窗口马上回他，手上的活不停。
// 小窗口只能看不能改。用户是在问，答完就结束；是要改变手上的活，就转给正在做的那一轮；叫停就停。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

const (
	asideAfter = 8 * time.Second  // 刚开工、还没开口的，直接把话带给它，不另开
	asideLimit = 90 * time.Second // 小窗口最多等这么久
	workLines  = 24               // 给它看手上的活最近多少步
	talkLines  = 16
)

// 小窗口第一行写的标记。
const (
	markAnswer = "[答]"
	markPass   = "[转]"
	markStop   = "[停]"
)

// spoken 拆开标记和要说的话。标记还没写全时什么都不说。
func spoken(text string) (mark, say string) {
	text = strings.TrimSpace(text)
	for _, m := range []string{markAnswer, markPass, markStop} {
		if rest, ok := strings.CutPrefix(text, m); ok {
			return m, strings.TrimSpace(rest)
		}
		if strings.HasPrefix(m, text) {
			return "", ""
		}
	}
	return markPass, text // 没按格式来，当作要转，宁可多做不漏掉
}

// now 是正在说的这一段，去掉标记。
func (a *active) now() string {
	text := strings.TrimSpace(a.text.String())
	if a.aside {
		_, text = spoken(text)
	}
	return text
}

// engaged 找 bot 在这个会话里正忙着的那一轮对话。后台任务有自己的会话，不算。
func (c *Core) engaged(chatID, botID string) *active {
	for _, a := range c.active {
		if r := c.runs[a.runID]; a.chatID == chatID && a.botID == botID && a.taskID == "" && !a.aside && r != nil && r.Status == model.Running {
			return a
		}
	}
	return nil
}

// reach 把用户的一条消息交给一个 bot：闲着就开工；忙着就另开小窗口先回他。
func (c *Core) reach(b *batch, chat *model.Chat, botID string, m *model.Message) {
	if a := c.engaged(chat.ID, botID); a != nil && (a.spoke() || time.Since(c.runs[a.runID].Started) > asideAfter) {
		c.ask(b, chat.ID, botID, m.ID)
		return
	}
	q := c.enqueue(b, &model.Run{BotID: botID, ChatID: chat.ID, RootID: m.ID, Trigger: m.ID, Kind: model.ChatRun})
	c.offer(b, q, []model.Message{*m}, "")
	c.watch(b, chat, q, m)
}

func (a *active) spoke() bool { return a.msg != nil || len(a.said) > 0 }

// ask 排一个小窗口。上一个还没开始的话，一起回。
func (c *Core) ask(b *batch, chatID, botID string, ids ...string) {
	last := ids[len(ids)-1]
	for _, q := range c.runs {
		if q.Kind == model.AsideRun && q.Status == model.Queued && q.ChatID == chatID && q.BotID == botID {
			q.Asks, q.Trigger, q.RootID = append(slices.Clone(q.Asks), ids...), last, last
			b.put("run", q.ID, q)
			return
		}
	}
	c.enqueue(b, &model.Run{BotID: botID, ChatID: chatID, RootID: last, Trigger: last, Kind: model.AsideRun, Asks: ids})
}

// overdue 把等了一会儿还没等到回应的话改成小窗口来回。例如它正卡在一条很久的命令里。
func (c *Core) overdue() {
	c.mu.Lock()
	var late []*model.Run
	for _, q := range c.runs {
		if q.Kind == model.ChatRun && q.Status == model.Queued && len(q.Asks) == 0 && q.Trigger != "" && q.Trigger == q.RootID && time.Since(q.Created) > asideAfter && c.engaged(q.ChatID, q.BotID) != nil {
			late = append(late, q)
		}
	}
	c.mu.Unlock()
	if len(late) == 0 {
		return
	}
	_ = c.do(func(b *batch) error {
		for _, q := range late {
			a := c.engaged(q.ChatID, q.BotID)
			if a == nil || c.runs[q.ID] != q || q.Status != model.Queued {
				continue
			}
			for len(a.follow) > 0 { // 还没看到的就不再塞给它，免得回两遍
				select {
				case <-a.follow:
				default:
				}
			}
			delete(c.runs, q.ID)
			b.del("run", q.ID)
			c.ask(b, q.ChatID, q.BotID, q.Trigger)
		}
		return nil
	})
}

const asideRules = `你正在忙手上的活。用户这时发来消息，你抽空马上回他一句。手上的活照常在做，这里不管它，也改不了任何东西。

第一行只写一个标记，第二行起写回复：

- [答] 他在问你、跟你聊。问进展就说清：做完了什么、正在做什么、还差什么。
- [转] 他要改变或者增加手上的活。用一句话说你听懂了什么、打算怎么排。应用会把他的话原样交给正在干活的那个你，不用你做。
- [停] 他明确叫你整个停下、别做了。只是让你别动某一处，用 [转]。

怎么回：一两句，像同事说话，先说他最想知道的。只说下面看得到依据的，没有依据的时间和进度不要编。多数时候下面的内容就够了，实在要查再看一两个文件。不要提「标记」「小窗口」「另一个你」这些。

# 你手上的活

%s

# 最近的对话

%s

# 他刚发来的，还没人回

%s`

// runAside 组出小窗口的内容并跑一次。不接原来的会话，所以不影响手上的活。
func (c *Core) runAside(ctx context.Context, a *active, r model.Run, bot model.Bot, chat model.Chat, be backend.Backend, req backend.Request) (backend.Result, error) {
	var none backend.Result
	if be == nil {
		return none, fmt.Errorf("没有叫 %q 的后端", bot.Backend)
	}
	if err := c.ensureDirs(bot); err != nil {
		return none, err
	}
	work := c.working(bot.ID, chat.ID, false)
	if work == "" {
		work = "（刚刚做完了）"
	}
	msgs, err := c.st.Before(chat.ID, 0, talkLines)
	if err != nil {
		return none, err
	}
	var talk, asks []string
	c.mu.Lock()
	for _, m := range msgs {
		if m.Kind != model.Text || m.Live {
			continue
		}
		line := fmt.Sprintf("[%s] %s", c.botName(m.Sender), clip(c.said(m), 1400))
		if slices.Contains(r.Asks, m.ID) {
			asks = append(asks, line)
		} else {
			talk = append(talk, line)
		}
	}
	req.SystemPrompt = c.persona(bot)
	for _, m := range c.catalogs[bot.Backend].value.Models { // 要快，用最省的思考强度
		if m.ID == bot.Model && len(m.Efforts) > 0 {
			req.Effort = m.Efforts[0]
		}
	}
	c.mu.Unlock()
	req.ReadOnly, req.Auto, req.SessionID, req.Followups = true, false, "", nil
	req.Prompt = fmt.Sprintf(asideRules, work, orNone(strings.Join(talk, "\n")), orNone(strings.Join(asks, "\n")))
	req.Trigger, req.Images = "", c.triggerImages(r)
	c.log(a.runID, "提示词\n"+req.Prompt)
	return be.Run(ctx, req, &observer{c: c, a: a, ctx: ctx, bot: bot})
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "（没有）"
	}
	return s
}

// persona 是不带应用命令的设定：人格、记忆和通识。
func (c *Core) persona(bot model.Bot) string {
	return fmt.Sprintf("你是「%s」。用户叫「%s」。%s\n\n# 你是谁\n\n%s\n\n# 你的记忆\n\n%s\n\n# 通识\n\n%s", bot.Name, c.settings.UserName, bot.Intro,
		clip(readFile(filepath.Join(c.botDir(bot.ID), "SOUL.md")), 12000), orNone(clip(readFile(c.memoryPath(bot.ID)), 8000)), orNone(clip(c.Common(), 6000)))
}

// working 说清一个 bot 在这个会话里手上都在做什么，做到哪一步。只有它自己看得到。tasks 为真时只说后台任务。
func (c *Core) working(botID, chatID string, tasks bool) string {
	type job struct{ head, run string }
	c.mu.Lock()
	var jobs []job
	for _, a := range c.active {
		r := c.runs[a.runID]
		if r == nil || a.botID != botID || a.chatID != chatID || a.aside || r.Status != model.Running || tasks && a.taskID == "" {
			continue
		}
		head := "正在回应的对话"
		if t := c.tasks[a.taskID]; t != nil {
			head = fmt.Sprintf("后台任务 #%d「%s」", t.Num, t.Title)
			if t.Detail != "" {
				head += "\n要求：" + clip(t.Detail, 600)
			}
		} else if m, err := c.st.Message(r.Trigger); err == nil {
			head = "用户交代的：" + clip(m.Text, 600)
		}
		head += fmt.Sprintf("\n已经做了 %s。", spent(time.Since(r.Started)))
		if a.waiting > 0 {
			head += "现在停着，等用户在卡片上点头。"
		} else if a.doing != "" {
			head += "此刻：" + a.doing + "。"
		}
		if said := strings.Join(a.parts, "\n"); said != "" {
			head += "\n做的过程中你说过：\n" + clip(said, 1500)
		}
		jobs = append(jobs, job{head, a.runID})
	}
	c.mu.Unlock()
	slices.SortFunc(jobs, func(x, y job) int { return strings.Compare(x.run, y.run) })
	var out []string
	for _, j := range jobs {
		lines, err := c.st.Logs(j.run)
		if err != nil {
			log.Printf("读过程失败: %v", err)
		}
		lines = slices.DeleteFunc(lines, func(l string) bool { return strings.HasPrefix(l, "提示词\n") || secret.MatchString(l) })
		n := len(lines)
		lines = lines[max(0, n-workLines):]
		for i, l := range lines {
			lines[i] = "- " + clip(strings.Join(strings.Fields(l), " "), 260)
		}
		if n > 0 {
			j.head += fmt.Sprintf("\n一共走了 %d 步，最近的：\n%s", n, strings.Join(lines, "\n"))
		}
		out = append(out, j.head)
	}
	return strings.Join(out, "\n\n")
}

func spent(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	}
	return fmt.Sprintf("%d 分钟", int(d.Minutes()))
}

// finishAside 收尾。需要持有锁。
func (c *Core) finishAside(b *batch, a *active, r *model.Run, res backend.Result, err, cause error) {
	if errors.Is(cause, errStopped) || errors.Is(cause, errShutdown) {
		c.endSaying(b, a, "", false)
		r.Status = model.Stopped
		if errors.Is(cause, errShutdown) {
			r.Status = model.Interrupted
		}
		return
	}
	mark, text := spoken(res.Text)
	if res.Text == "" {
		mark, text = spoken(a.text.String())
	}
	if text == quiet {
		text = ""
	}
	r.Status = model.Finished
	if err != nil {
		mark, text, r.Status, r.Error = markPass, "", model.Failed, err.Error()
	}
	c.endSaying(b, a, text, true)
	if mark == markStop {
		if x := c.engaged(r.ChatID, r.BotID); x != nil {
			x.cancel(errStopped)
			return
		}
	}
	if mark == markAnswer || mark == markStop {
		return
	}
	// 交给正在做的那一轮。它要是已经做完了，就接着开一轮做。
	var list []model.Message
	for _, id := range r.Asks {
		if m, err := c.st.Message(id); err == nil {
			list = append(list, m)
		}
	}
	chat := c.chats[r.ChatID]
	if len(list) == 0 || chat == nil {
		return
	}
	last := list[len(list)-1]
	q := &model.Run{BotID: r.BotID, ChatID: r.ChatID, RootID: last.ID, Trigger: last.ID, Kind: model.ChatRun}
	if text != "" {
		q.Asks = r.Asks // 已经回过了，不用再打招呼
	}
	q = c.enqueue(b, q)
	c.offer(b, q, list, text)
	c.watch(b, chat, q, &last)
}

// watch 用户让主管盯着别人时，记下要跟进谁。
func (c *Core) watch(b *batch, chat *model.Chat, q *model.Run, m *model.Message) {
	if chat.Kind != model.Group || q.BotID != chat.Leader || !wantsUpdates(m.Text) {
		return
	}
	for _, other := range c.runs {
		if other.ChatID == chat.ID && other.BotID != q.BotID && other.RootID != m.ID && other.Kind != model.ReportRun && other.Kind != model.AsideRun && (other.Status == model.Running || other.Status == model.Queued) {
			if !slices.Contains(q.Following, other.BotID) {
				q.Following = append(slices.Clone(q.Following), other.BotID)
			}
			if other.Watcher != q.BotID {
				other.WatchedAt = time.Now()
			}
			other.Watcher = q.BotID
			b.put("run", other.ID, other)
		}
	}
}

// told 是中途转给后台任务的一句话。
type told struct {
	text string
	got  bool
}

// tellTask 把一句话交给正在做的任务。没在做就写进任务说明。需要持有锁。
func (c *Core) tellTask(b *batch, t *model.Task, text string) string {
	for _, a := range c.active {
		if a.taskID != t.ID || c.runs[a.runID] == nil || c.runs[a.runID].Status != model.Running {
			continue
		}
		x := &told{text: text}
		a.told = append(a.told, x)
		f := backend.Followup{Text: "用户对手上这个任务的补充（照着调整，已经做好的不重做）：" + text, Accept: func() {
			_ = c.do(func(tx *batch) error {
				x.got, a.doing, a.dirty, tx.tell = true, "看到新的要求了", true, true
				return nil
			})
		}}
		b.after = append(b.after, func() {
			select {
			case a.follow <- f:
			default:
			}
		})
		return "已经转给正在做的那一轮，它做完手上这一步就会看到"
	}
	t.Detail = strings.TrimSpace(t.Detail + "\n\n用户补充：" + text)
	b.put("task", t.ID, t)
	return "任务现在没在跑，已经写进任务说明，开工时会照着做"
}

// unheard 任务做完了，还有没看到的补充，就接着做一轮。需要持有锁。
func (c *Core) unheard(b *batch, a *active, t *model.Task) {
	var left []string
	for _, x := range a.told {
		if !x.got {
			left = append(left, "- "+x.text)
		}
	}
	if len(left) == 0 || t == nil || c.tasks[t.ID] != t {
		return
	}
	for _, card := range c.cardList() {
		if card.TaskID == t.ID && card.Kind == model.Review {
			c.closeCard(b, card.ID, model.CardExpired, "")
		}
	}
	c.restart(b, t, "你做的过程中用户补充了要求，上一轮没来得及看到。接着做完：\n"+strings.Join(left, "\n"))
}

// stopTask 停掉一个任务。需要持有锁。
func (c *Core) stopTask(b *batch, t *model.Task) {
	for _, a := range c.active {
		if a.taskID == t.ID {
			a.cancel(errStopped)
		}
	}
	for _, r := range c.runs {
		if r.TaskID == t.ID && (r.Status == model.Queued || r.Status == model.Held) {
			r.Status = model.Stopped
			b.put("run", r.ID, r)
			c.setStatus(b, t, model.Todo)
			t.Note = stoppedNote
			c.report(b, t)
		}
	}
}

// glance 是小窗口里的规则：只许看，也不能用应用命令。
func (o *observer) glance(call policy.Call) policy.Verdict {
	if strings.Contains(call.Command, "KKBOTS_BIN") {
		return policy.Verdict{Action: policy.Deny, Reason: "这里只管回话，直接写回复"}
	}
	v := policy.ReadOnly(call, o.env())
	o.c.log(o.a.runID, policy.Describe(call))
	return v
}
