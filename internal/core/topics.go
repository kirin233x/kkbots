package core

// 话题和侧栏的整理：同一个 bot 或群可以开几个聊天，各聊各的，记忆共用。

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/mention"
	"github.com/kirin233x/kkbots/internal/model"
)

const freshTopic = "新话题"

// topics 是挂在一个会话下面的话题。
func (c *Core) topics(id string) []*model.Chat {
	var out []*model.Chat
	for _, ch := range c.chats {
		if ch.Parent == id {
			out = append(out, ch)
		}
	}
	slices.SortFunc(out, func(a, b *model.Chat) int { return a.Created.Compare(b.Created) })
	return out
}

// NewChat 在一个 bot 或群下面开个新话题。从话题里再开，和它并排。
func (c *Core) NewChat(id string) (string, error) {
	var made string
	err := c.do(func(b *batch) error {
		from := c.chats[id]
		if from != nil && from.Parent != "" {
			from = c.chats[from.Parent]
		}
		if from == nil {
			return errors.New("这个会话不存在了")
		}
		// 刚开的还没说过话，就接着用它，不攒一堆空的。
		for _, t := range c.topics(from.ID) {
			if t.LastSeq == 0 && t.AutoName {
				made = t.ID
				return nil
			}
		}
		now := time.Now()
		ch := &model.Chat{ID: newID("c"), Kind: from.Kind, Name: freshTopic, AutoName: true, Parent: from.ID,
			Members: slices.Clone(from.Members), Leader: from.Leader, Created: now, LastAt: now}
		c.chats[ch.ID] = ch
		b.put("chat", ch.ID, ch)
		made = ch.ID
		return nil
	})
	return made, err
}

// nameTopic 用第一句话给话题起名。需要持有锁。
func (c *Core) nameTopic(b *batch, ch *model.Chat, text string) {
	if !ch.AutoName {
		return
	}
	ch.AutoName = false
	line := strings.TrimSpace(strings.SplitN(mention.TrimLead(text, c.members(ch)), "\n", 2)[0])
	if line != "" {
		ch.Name = clip(line, 24)
	}
	b.put("chat", ch.ID, ch)
}

// topic 找一个话题。主会话不算。
func (c *Core) topic(id string, fn func(*batch, *model.Chat) error) error {
	return c.do(func(b *batch) error {
		ch := c.chats[id]
		if ch == nil || ch.Parent == "" {
			return errors.New("这个话题不存在了")
		}
		return fn(b, ch)
	})
}

// RenameChat 给话题改名。
func (c *Core) RenameChat(id, name string) error {
	name = strings.TrimSpace(name)
	return c.topic(id, func(b *batch, ch *model.Chat) error {
		if name == "" {
			return errors.New("给话题起个名字")
		}
		ch.Name, ch.AutoName = clip(name, 40), false
		b.put("chat", id, ch)
		return nil
	})
}

// DeleteChat 删掉一个话题和它的聊天记录、任务。
func (c *Core) DeleteChat(id string) error {
	return c.topic(id, func(b *batch, ch *model.Chat) error {
		c.deleteChat(b, ch)
		return nil
	})
}

// chatTitle 是说给 bot 听的名字。
func (c *Core) chatTitle(ch model.Chat) string {
	if p := c.chats[ch.Parent]; p != nil {
		return p.Name + "」里的话题「" + ch.Name
	}
	return ch.Name
}

// PinChat 置顶或取消。
func (c *Core) PinChat(id string, on bool) error {
	return c.do(func(b *batch) error {
		ch := c.chats[id]
		if ch == nil || ch.Parent != "" {
			return errors.New("这个会话不存在了")
		}
		ch.Pinned = time.Time{}
		if on {
			ch.Pinned = time.Now()
		}
		b.put("chat", id, ch)
		return nil
	})
}

// MoveChat 把会话放进文件夹。folder 空着表示拿出来。
func (c *Core) MoveChat(id, folder string) error {
	return c.do(func(b *batch) error {
		ch := c.chats[id]
		if ch == nil || ch.Parent != "" {
			return errors.New("这个会话不存在了")
		}
		if folder != "" && c.folders[folder] == nil {
			return errors.New("这个文件夹不存在了")
		}
		ch.Folder = folder
		b.put("chat", id, ch)
		return nil
	})
}

// SaveFolder 新建或改名。
func (c *Core) SaveFolder(id, name string) (string, error) {
	name = strings.TrimSpace(name)
	err := c.do(func(b *batch) error {
		if name == "" {
			return errors.New("给文件夹起个名字")
		}
		for _, f := range c.folders {
			if f.ID != id && f.Name == clip(name, 30) {
				return errors.New("已经有同名的文件夹")
			}
		}
		f := c.folders[id]
		if id == "" {
			f = &model.Folder{ID: newID("d"), Created: time.Now()}
			id = f.ID
			c.folders[id] = f
		} else if f == nil {
			return errors.New("这个文件夹不存在了")
		}
		f.Name = clip(name, 30)
		b.put("folder", id, f)
		return nil
	})
	return id, err
}

// DeleteFolder 删文件夹，里面的会话拿出来。
func (c *Core) DeleteFolder(id string) error {
	return c.do(func(b *batch) error {
		if c.folders[id] == nil {
			return errors.New("这个文件夹不存在了")
		}
		for _, ch := range c.chats {
			if ch.Folder == id {
				ch.Folder = ""
				b.put("chat", ch.ID, ch)
			}
		}
		delete(c.folders, id)
		b.del("folder", id)
		return nil
	})
}

// ClearGroupHistory 仅清当前会话。确认期间收到新消息时要求重新确认。
func (c *Core) ClearGroupHistory(id string, lastSeq int64) error {
	return c.do(func(b *batch) error {
		ch := c.chats[id]
		if ch == nil || ch.Kind != model.Group {
			return errors.New("这个群不存在了")
		}
		if ch.LastSeq != lastSeq {
			return errors.New("聊天记录已更新，请查看后重新确认")
		}
		for _, r := range c.runs {
			if r.ChatID == id && (r.Status == model.Running || r.Status == model.Queued || r.Status == model.Held) {
				return errors.New("成员还有工作未结束，请完成或停止后再清空")
			}
		}
		for _, card := range c.cards {
			if card.ChatID == id {
				return errors.New("请先处理当前聊天里的待确认事项")
			}
		}
		if lastSeq == 0 {
			return nil
		}
		for key := range c.sessions {
			if strings.HasPrefix(key, "chat:"+id+":") {
				delete(c.sessions, key)
				b.del("session", key)
			}
		}
		c.recent = slices.DeleteFunc(c.recent, func(v RunEnd) bool { return v.ChatID == id })
		b.wipe = append(b.wipe, id)
		ch.ClearedSeq = lastSeq
		ch.LastSeq, ch.ReadSeq, ch.Preview, ch.LastAt = 0, 0, "", ch.Created
		b.put("chat", id, ch)
		return nil
	})
}
