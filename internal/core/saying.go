package core

// bot 说的话怎么进聊天：一段话一条消息，从第一个字起位置就定了，后面只往里写字，不再挪动。
// 用户在等的时候，先开口再动手。

import (
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

// saying 是已经发出去的一段。
type saying struct{ id, text string }

// silentSoFar 说这段是不是（或者可能会是）「没什么要说的」。
func silentSoFar(text string) bool { return strings.HasPrefix(quiet, strings.Trim(text, " 。.\n")) }

// openSayings 给刚开口的 bot 占好位置。flush 时把写到一半的也存一下，突然退出不会全丢。
func (c *Core) openSayings(flush bool) {
	c.mu.Lock()
	need := false
	for _, a := range c.active {
		need = need || a.dirty && a.taskID == "" && (flush && a.msg != nil || a.msg == nil && !silentSoFar(a.now()))
	}
	c.mu.Unlock()
	if !need {
		return
	}
	_ = c.do(func(b *batch) error {
		for _, a := range c.active {
			c.openSaying(b, a)
			if text := a.now(); flush && a.msg != nil && a.dirty && a.msg.Text != text && !b.adds(a.msg) {
				a.msg.Text = text
				b.update = append(b.update, a.msg)
			}
		}
		return nil
	})
}

func (b *batch) adds(m *model.Message) bool {
	for _, x := range b.add {
		if x == m {
			return true
		}
	}
	return false
}

// openSaying 需要持有锁。后台任务的过程不进聊天，做完一起说。
func (c *Core) openSaying(b *batch, a *active) {
	text := a.now()
	if a.msg != nil || a.taskID != "" && !a.hello || silentSoFar(text) || strings.HasPrefix(a.last(), text) {
		return // 有的后端会把上一段原样重发，等它说出不一样的再占位置
	}
	a.open(b, c, text)
}

func (a *active) last() string {
	if len(a.said) == 0 {
		return ""
	}
	return a.said[len(a.said)-1].text
}

func (a *active) open(b *batch, c *Core, text string) {
	a.greet, a.hello = false, false
	a.msg = c.newSaying(a, text)
	a.msg.Live = true
	b.add = append(b.add, a.msg)
}

func (c *Core) newSaying(a *active, text string) *model.Message {
	m := c.message(a.chatID, a.botID, model.Text, text)
	m.RunID, m.TaskID, m.ReplyTo, m.Aside = a.runID, a.taskID, a.replyTo, a.aside
	if r := c.runs[a.runID]; r != nil {
		m.RootID = r.RootID
	}
	return m
}

// endSaying 一段说完了。last 表示整轮结束，final 是后端给的最终回复。需要持有锁。
func (c *Core) endSaying(b *batch, a *active, final string, last bool) {
	if c.runs[a.runID] == nil || c.chats[a.chatID] == nil {
		return // bot 或会话已经删了
	}
	now := a.now()
	text := now
	if silentSoFar(text) || a.msg == nil && text == a.last() {
		text = ""
	}
	if last {
		if final == "" {
			final = text
		}
		text = a.rest(final)
	}
	switch {
	case a.msg != nil:
		if text == "" {
			text = now
		}
		a.msg.Text, a.msg.Live = text, false
		if !b.adds(a.msg) {
			b.update = append(b.update, a.msg)
			if ch := c.chats[a.chatID]; ch.LastSeq == a.msg.Seq {
				ch.Preview = c.preview(a.msg)
				b.put("chat", ch.ID, ch)
			}
		}
		a.said = append(a.said, saying{a.msg.ID, text})
		a.msg = nil
	case text == "":
		return
	case a.taskID != "" && !last && !a.hello:
		a.held = append(a.held, text) // 任务做完再一起说
	default:
		a.greet, a.hello = false, false
		m := c.newSaying(a, text)
		b.add = append(b.add, m)
		a.said = append(a.said, saying{m.ID, text})
	}
	a.parts = append(a.parts, text)
}

// rest 是最终回复里还没说过的部分。有的后端会把前面说过的又给一遍。
func (a *active) rest(final string) string {
	prefix := strings.Join(a.parts, "\n\n")
	switch {
	case prefix == "":
	case final == prefix || strings.HasSuffix(prefix, "\n\n"+final):
		final = ""
	case strings.HasPrefix(final, prefix):
		final = strings.TrimSpace(final[len(prefix):])
	}
	if len(a.held) > 0 {
		final = strings.TrimSpace(strings.Join(a.held, "\n\n") + "\n\n" + final)
		a.held = nil
		a.parts = nil
	}
	return final
}

// manners 用户还在等、bot 一个字没说就要动手时，返回提醒它的话。只拦一次。
func (c *Core) manners(a *active, call policy.Call) string {
	_ = c.do(func(b *batch) error { c.openSaying(b, a); return nil }) // 先占好位置，再出卡片和文件
	c.mu.Lock()
	defer c.mu.Unlock()
	if !a.greet || len(a.said) > 0 || strings.Contains(call.Command, " tool ask_user") {
		return ""
	}
	// 同一批的几个操作一起拦；之后再来就是不听劝，放它过去，不能没完没了地拦。
	if a.nudges >= 5 || a.nudges > 0 && time.Since(a.nudged) > 700*time.Millisecond {
		a.greet = false
		return ""
	}
	if a.nudges++; a.nudges == 1 {
		a.nudged = time.Now()
	}
	return "用户还在等你回应，你一句话都没说。先写一句话告诉用户你听懂了什么、打算怎么做，写完马上接着做刚才这一步。不是不让你做。"
}

// closeSayings 收掉上次突然退出时没写完的消息。
func (c *Core) closeSayings(b *batch) error {
	list, err := c.st.Live()
	for i := range list {
		list[i].Live = false
		b.update = append(b.update, &list[i])
	}
	return err
}
