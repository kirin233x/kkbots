package core

// 搜聊天记录，以及输入 / 时能选的技能。

import (
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/mention"
	"github.com/kirin233x/kkbots/internal/model"
)

// Hit 是一条搜到的消息。
type Hit struct {
	ID      string    `json:"id"`
	ChatID  string    `json:"chatId"`
	Seq     int64     `json:"seq"`
	Sender  string    `json:"sender"`
	Text    string    `json:"text"` // 命中的地方前后一小段
	Created time.Time `json:"created"`
}

// Search 找聊天记录。空格隔开的几个词要同时出现，新的排前面。
func (c *Core) Search(query string) ([]Hit, error) {
	words := strings.Fields(query)
	if len(words) == 0 {
		return []Hit{}, nil
	}
	msgs, err := c.st.Search(words, 60)
	if err != nil {
		return nil, err
	}
	out := []Hit{}
	for _, m := range msgs {
		text := m.Text
		if m.Card != nil {
			text = m.Card.Title + " " + m.Card.Detail
		}
		out = append(out, Hit{ID: m.ID, ChatID: m.ChatID, Seq: m.Seq, Sender: m.Sender, Text: around(text, words[0]), Created: m.Created})
	}
	return out, nil
}

// around 截出命中处前后的一段。
func around(text, word string) string {
	text = strings.Join(strings.Fields(markup.Replace(text)), " ")
	r := []rune(text)
	at := 0
	if i := strings.Index(strings.ToLower(text), strings.ToLower(word)); i >= 0 {
		at = len([]rune(text[:min(i, len(text))]))
	}
	from := max(0, at-24)
	to := min(len(r), from+120)
	s := string(r[from:to])
	if from > 0 {
		s = "…" + s
	}
	if to < len(r) {
		s += "…"
	}
	return s
}

// Since 返回从某条消息往后的全部，跳到很早的消息时用。
func (c *Core) Since(chat string, seq int64) ([]model.Message, error) {
	return c.st.After(chat, seq-20, 5000)
}

// Usable 是这个会话里能用的技能：大家共用的，加上会回答的那个 bot 自己的。
type Usable struct {
	Skill
	Owner string `json:"owner"` // bot id，共用的为空
}

// SkillsFor 列出在一个会话里输入 / 能选的技能。text 是已经打的字，用来看点了谁的名。
func (c *Core) SkillsFor(chatID, text string) []Usable {
	c.mu.Lock()
	var who []string
	if chat := c.chats[chatID]; chat != nil {
		if who = mention.Parse(text, c.members(chat)).IDs; len(who) == 0 {
			if chat.Kind == model.Direct {
				who = append(who, chat.Members...)
			} else if chat.Leader != "" {
				who = []string{chat.Leader}
			}
		}
	}
	c.mu.Unlock()
	out := []Usable{}
	for _, id := range who {
		for _, s := range c.skills(id) {
			out = append(out, Usable{s, id})
		}
	}
	for _, s := range c.skills("") {
		out = append(out, Usable{s, ""})
	}
	return out
}

// Names 是一个会话里成员的名字，语音识别拿去当提示。
func (c *Core) Names(chatID string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	if chat := c.chats[chatID]; chat != nil {
		for _, m := range c.members(chat) {
			out = append(out, m.Name)
		}
	}
	return out
}
