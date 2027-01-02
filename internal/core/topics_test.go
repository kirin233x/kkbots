package core

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
)

func (h *harness) chat(id string) *model.Chat {
	for _, c := range h.c.State().Chats {
		if c.ID == id {
			return &c
		}
	}
	return nil
}

// 同一个 bot 的几个话题同时聊，互相看不到，记忆是通的。
func TestTopics(t *testing.T) {
	var now, peak atomic.Int32
	h := setup(t, func(c call) (string, error) {
		n := now.Add(1)
		defer now.Add(-1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(80 * time.Millisecond)
		if strings.Contains(c.req.Trigger, "记") {
			_, _ = c.tool("remember", map[string]string{"text": "暗号是海底捞月"})
		}
		return "好", nil
	})
	dev := h.bot("开发").ID
	dm := "dm-" + dev
	a, err := h.c.NewChat(dm)
	must(t, err)
	if again, _ := h.c.NewChat(a); again != a {
		t.Fatal("空话题要接着用")
	}
	must(t, h.c.Send(a, "修登录页的\n第二行"))
	b, err := h.c.NewChat(a)
	must(t, err)
	must(t, h.c.Send(b, "记住暗号"))
	h.idle()
	if b == a || peak.Load() != 2 || h.chat(a).Name != "修登录页的" || h.chat(b).Parent != dm || h.chat(a).AutoName {
		t.Fatal("两个话题要能同时进行", peak.Load(), h.chat(a), h.chat(b))
	}
	must(t, h.c.Send(a, "暗号是什么"))
	h.idle()
	last := h.f.calls[len(h.f.calls)-1].req
	if strings.Contains(last.Prompt, "记住暗号") || !strings.Contains(last.SystemPrompt, "海底捞月") || last.SessionID == "" {
		t.Fatal("话题之间串了，或者记忆没通")
	}
	must(t, h.c.RenameChat(a, "登录页"))
	if h.c.RenameChat(dm, "x") == nil || h.c.DeleteChat(dm) == nil || h.c.RenameChat(a, " ") == nil {
		t.Fatal("主会话不能当话题改")
	}
	must(t, h.c.DeleteChat(b))
	if h.chat(b) != nil || h.chat(a) == nil {
		t.Fatal("删错了")
	}
	h.c.Close()
	h.open()
	if h.chat(a).Name != "登录页" {
		t.Fatal("重启后没了")
	}
	must(t, h.c.DeleteBot(dev))
	if h.chat(a) != nil || h.chat(dm) != nil {
		t.Fatal("bot 删了，话题还在")
	}
}

func TestGroupTopics(t *testing.T) {
	h := setup(t, nil)
	g := h.group()
	id, err := h.c.NewChat(g.ID)
	must(t, err)
	must(t, h.c.Send(id, "@开发 你好"))
	h.idle()
	if h.chat(id).Name != "你好" || !strings.Contains(h.f.calls[0].req.SystemPrompt, "里的话题") {
		t.Fatal(h.chat(id).Name)
	}
	dev, helper := h.bot("开发").ID, h.bot("助理").ID
	_, err = h.c.SaveGroup(g.ID, g.Name, []string{dev, helper}, helper)
	must(t, err)
	if c := h.chat(id); len(c.Members) != 2 || c.Leader != helper {
		t.Fatal("成员没跟着群走", c)
	}
	if _, err := h.c.SaveGroup(id, "x", []string{dev}, dev); err == nil {
		t.Fatal("话题不能当群改")
	}
	must(t, h.c.DeleteGroup(g.ID))
	if h.chat(id) != nil {
		t.Fatal("群解散了，话题还在")
	}
}

func TestFolders(t *testing.T) {
	h := setup(t, nil)
	g := h.group().ID
	id, err := h.c.SaveFolder("", "工作")
	must(t, err)
	if _, err := h.c.SaveFolder("", "工作"); err == nil {
		t.Fatal("重名")
	}
	must(t, h.c.MoveChat(g, id))
	must(t, h.c.PinChat(g, true))
	_, err = h.c.SaveFolder(id, "上班")
	must(t, err)
	h.c.Close()
	h.open()
	if c := h.chat(g); c.Folder != id || c.Pinned.IsZero() || h.c.State().Folders[0].Name != "上班" {
		t.Fatal(c, h.c.State().Folders)
	}
	topic, _ := h.c.NewChat(g)
	if h.c.MoveChat(topic, id) == nil || h.c.PinChat(topic, true) == nil || h.c.MoveChat(g, "没有") == nil {
		t.Fatal("话题跟着主会话，不能单独放")
	}
	must(t, h.c.DeleteFolder(id))
	if h.chat(g).Folder != "" || len(h.c.State().Folders) != 0 {
		t.Fatal("删文件夹不能删会话")
	}
}

func TestClearGroupHistory(t *testing.T) {
	h := setup(t, nil)
	g := h.group()
	topic, err := h.c.NewChat(g.ID)
	must(t, err)
	must(t, h.c.Send(topic, "@开发 保留话题"))
	must(t, h.c.Send(g.ID, "@开发 清掉这条"))
	h.idle()
	last := h.chat(g.ID).LastSeq
	if h.c.ClearGroupHistory(g.ID, last-1) == nil {
		t.Fatal("不能删掉未确认的新消息")
	}
	must(t, h.c.ClearGroupHistory(g.ID, last))
	ch := h.chat(g.ID)
	if ch == nil || ch.LastSeq != 0 || ch.ReadSeq != 0 || ch.Preview != "" || ch.ClearedSeq != last || len(ch.Members) != len(g.Members) {
		t.Fatal(ch)
	}
	msgs, err := h.c.Messages(g.ID, 0)
	must(t, err)
	if len(msgs) != 0 {
		t.Fatal(msgs)
	}
	other, err := h.c.Messages(topic, 0)
	must(t, err)
	if len(other) == 0 {
		t.Fatal("误删话题")
	}
	must(t, h.c.Send(g.ID, "@开发 继续聊"))
	h.idle()
	if h.chat(g.ID).LastSeq <= last {
		t.Fatal("清空后不能继续聊天")
	}
}
