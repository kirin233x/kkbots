package core

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

func (h *harness) looks() (n int) {
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	for _, c := range h.f.calls {
		if c.req.Trigger == "看一圈" {
			n++
		}
	}
	return n
}

func (h *harness) ideas() (out []PendingCard) {
	for _, k := range h.c.State().Cards {
		if k.Kind == model.Idea {
			out = append(out, k)
		}
	}
	return out
}

func (h *harness) look(id string) Look {
	for _, l := range h.c.State().Looks {
		if l.BotID == id {
			return l
		}
	}
	h.t.Fatal("没有")
	return Look{}
}

const threeIdeas = "看完了。\n<ideas>\n```json\n" + `[{"title":"补上登录限流","why":"昨天说过要做","task":"在 login.ts 里加"},{"title":"删掉旧接口","why":"没人用","task":"删 v1"},` +
	`{"title":"用 ghp_abcdefghijklmnopqrstuvwxyz0123 部署","why":"x","task":"x"},{"title":"补上 登录限流","why":"重复","task":"x"}]` + "\n```\n</ideas>"

func TestLookAround(t *testing.T) {
	var reply atomic.Value
	reply.Store(threeIdeas)
	var first atomic.Bool
	first.Store(true)
	h := setup(t, func(c call) (string, error) {
		if c.req.Trigger != "看一圈" {
			return "做好了", nil
		}
		if !c.req.ReadOnly || c.req.SessionID != "" || first.Swap(false) && !strings.Contains(c.req.Prompt, "帮我想想登录") {
			t.Error("要只读、不占会话、带上最近的对话")
		}
		for _, bad := range []policy.Call{{Tool: "Write", Path: h0(c)}, {Tool: "Bash", Command: "npm test"}, {Tool: "Bash", Command: "rm x"}} {
			if c.obs.Check(bad).Action != policy.Deny {
				t.Error("该拒绝", bad)
			}
		}
		if c.obs.Check(policy.Call{Tool: "Bash", Command: "git log -3"}).Action != policy.Allow {
			t.Error("该让它看")
		}
		backend.Report(c.obs, backend.Quota{Windows: []backend.Window{{Name: "本周", Used: 7}}})
		return reply.Load().(string), nil
	})
	h.send("@开发 帮我想想登录")
	h.idle()
	dev := h.bot("开发").ID
	out, err := h.c.LookAround(dev)
	must(t, err)
	list := h.ideas()
	if q := h.c.State().Quotas["claude"]; len(q.Windows) != 1 {
		t.Fatal("看的时候报的额度也要收", q)
	}
	if out.Found != 2 || len(list) != 2 || list[0].ChatID != "dm-"+dev || len(h.c.State().Tasks) != 0 {
		t.Fatal(out, list)
	}
	byTitle := map[string]string{list[0].Title: list[0].ID, list[1].Title: list[1].ID}
	must(t, h.c.AnswerCard(byTitle["补上登录限流"], true, ""))
	must(t, h.c.AnswerCard(byTitle["删掉旧接口"], false, ""))
	h.idle()
	tasks := h.c.State().Tasks
	if len(tasks) != 1 || tasks[0].Assignee != dev || tasks[0].Creator != model.UserID || !strings.Contains(tasks[0].Detail, "login.ts") {
		t.Fatal("点了才变成任务", tasks)
	}
	// 说过的、已经有的任务都不再提；要告诉它哪些不要。
	out, err = h.c.LookAround(dev)
	must(t, err)
	last := h.f.calls[len(h.f.calls)-1].req
	if out.Found != 0 || len(h.ideas()) != 0 || !strings.Contains(last.Prompt, "删掉旧接口（用户说不用）") {
		t.Fatal(out)
	}
	reply.Store("随便说说")
	if out, err = h.c.LookAround(dev); err == nil || out.Problem == "" {
		t.Fatal("格式不对要说出来")
	}
	reply.Store("<ideas>[]</ideas>")
	if out, err = h.c.LookAround(dev); err != nil || out.Problem != "" || out.Found != 0 {
		t.Fatal(out, err)
	}
}

func h0(c call) string { return c.req.Workdir + "/a.txt" }

func TestLookSchedule(t *testing.T) {
	h, k := timed(t, "2027-01-02 06:00", func(c call) (string, error) {
		if c.req.Trigger == "看一圈" {
			return `<ideas>[{"title":"做点事","why":"w","task":"t"}]</ideas>`, nil
		}
		return "好", nil
	})
	must(t, h.c.SaveSettings(func() model.Settings { s := h.c.State().Settings; s.NoUpkeep = true; return s }()))
	git(t, h.work, "init", "-q")
	git(t, h.work, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "x")
	h.send("@开发 你好")
	h.idle()
	dev := h.bot("开发").ID
	pause := func() { time.Sleep(600 * time.Millisecond); h.idle() }
	k.set("2027-01-02 10:00")
	time.Sleep(4 * time.Second)
	if h.looks() != 0 {
		t.Fatal("没打开就看了")
	}
	k.set("2027-01-02 06:00")
	must(t, h.c.SetLook(dev, true))
	pause()
	if h.looks() != 0 {
		t.Fatal("太早了")
	}
	k.set("2027-01-02 10:00")
	h.wait("到点看一次", func() bool { return h.looks() == 1 && len(h.ideas()) == 1 })
	h.c.Close()
	h.open()
	pause()
	k.set("2027-01-02 15:00")
	pause()
	if h.looks() != 1 {
		t.Fatal("建议还没处理，不该再看；重启也不能重看")
	}
	must(t, h.c.AnswerCard(h.ideas()[0].ID, false, ""))
	time.Sleep(3500 * time.Millisecond)
	if h.looks() != 1 {
		t.Fatal("什么都没变，不该花钱再看")
	}
	k.set("2027-01-02 19:30")
	put(t, h.work, "新文件", "x")
	h.wait("有变化才看", func() bool { return h.looks() == 2 })
	h.idle()
	must(t, h.c.SetLook(dev, false))
	put(t, h.work, "又一个", "x")
	k.set("2027-01-03 10:00")
	pause()
	if h.looks() != 2 || h.look(dev).On {
		t.Fatal("关了还在看")
	}
}

// 看到一半 bot 被删、应用关掉，都不能留下东西。
func TestLookInterrupted(t *testing.T) {
	started := make(chan bool, 1)
	h := setup(t, func(c call) (string, error) {
		started <- true
		<-c.ctx.Done()
		return "", c.ctx.Err()
	})
	dev := h.bot("开发").ID
	done := make(chan error, 1)
	go func() { _, err := h.c.LookAround(dev); done <- err }()
	<-started
	if !h.look(dev).Busy {
		t.Fatal("要看得出正在看")
	}
	if _, err := h.c.LookAround(dev); err == nil {
		t.Fatal("同时看两遍")
	}
	must(t, h.c.DeleteBot(dev))
	if <-done == nil || len(h.ideas()) != 0 || len(h.c.State().Looks) != 2 {
		t.Fatal("删了还留着")
	}
}
