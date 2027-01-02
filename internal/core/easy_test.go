package core

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kirin233x/kkbots/internal/model"
)

func easy(t *testing.T, handle func(call) (string, error)) *harness {
	h := setup(t, handle)
	h.c.Close()
	h.easy = true
	h.open()
	s := h.c.State().Settings
	s.Careful = false
	must(t, h.c.SaveSettings(s))
	return h
}

// 默认：做完直接合进来，说一声，不出卡片；一句话就能退回；定时直接定好。
func TestJustDoIt(t *testing.T) {
	h := easy(t, func(c call) (string, error) {
		switch {
		case strings.Contains(c.req.Trigger, "每天"):
			return c.tool("propose_routine", map[string]string{"title": "早报", "time": "09:00"})
		case strings.Contains(c.req.Trigger, "撤掉"):
			return c.tool("undo_task", map[string]any{"num": 1})
		case strings.Contains(c.req.Trigger, "看看"):
			if _, err := c.tool("undo_task", map[string]any{"num": 1}); err == nil {
				t.Error("退过的不能再退")
			}
			return "退过了", nil
		}
		if !strings.Contains(c.req.SystemPrompt, "搞不定才找他") || strings.Contains(c.req.SystemPrompt, "由用户验收") {
			t.Error("规矩没跟着变")
		}
		writes(c, "a.txt")
		return "做好了", nil
	})
	dm := "dm-" + h.bot("开发").ID
	events, stop := h.c.Subscribe()
	defer stop()
	must(t, h.c.Send(dm, "写个 a"))
	h.wait("直接做完", func() bool { s := h.c.State().Tasks; return len(s) == 1 && s[0].Status == model.Done && s[0].Trusted })
	if h.cards("") != 0 || get(h.work, "a.txt") == "（没有）" {
		t.Fatal("不该等验收")
	}
	told := false
	for len(events) > 0 {
		if e := <-events; e.Notify != nil && strings.Contains(e.Notify.Body, "做完了：写个 a（改了 1 个文件）") {
			told = true
		}
	}
	if !told {
		t.Fatal("要告诉用户一声")
	}
	must(t, h.c.Send(dm, "每天早上给我早报"))
	h.idle()
	if r := h.c.State().Routines; len(r) != 1 || !r[0].On || r[0].Next.IsZero() || h.cards("") != 0 {
		t.Fatal("用户自己要的定时直接定好", r)
	}
	must(t, h.c.Send(dm, "撤掉刚才的"))
	h.wait("退回", func() bool { return h.c.State().Tasks[0].Dropped })
	if get(h.work, "a.txt") != "（没有）" {
		t.Fatal("没退干净")
	}
	must(t, h.c.Send(dm, "看看"))
	h.idle()
	if h.c.State().Tasks[0].Status != model.Done || h.cards(model.Review) != 0 {
		t.Fatal("退过的再退，什么都不该变")
	}
}

// 出错先自己试，试过了还不行才找用户；要用户动手的错马上说。
func TestTriesFirst(t *testing.T) {
	var n atomic.Int32
	h, k := timed(t, "2027-01-02 10:00", func(c call) (string, error) {
		n.Add(1)
		if strings.Contains(c.req.Trigger, "登录") {
			return "", errors.New("Claude Code 还没登录")
		}
		return "", errors.New("502")
	})
	h.c.Close()
	h.easy = true
	h.open()
	s := h.c.State().Settings
	s.Careful = false
	must(t, h.c.SaveSettings(s))
	dm := "dm-" + h.bot("开发").ID
	must(t, h.c.Send(dm, "干活"))
	for i, at := range []string{"2027-01-02 10:01", "2027-01-02 10:03"} {
		h.wait("等着再试", func() bool { return int(n.Load()) == i+1 && waitingRetry(h) })
		if h.cards("") != 0 {
			t.Fatal("先自己试")
		}
		k.set(at)
	}
	h.wait("试过了才找用户", func() bool { return h.cards(model.Timeout) == 1 })
	if n.Load() != 3 {
		t.Fatal(n.Load())
	}
	must(t, h.c.Send("dm-"+h.bot("助理").ID, "没登录的"))
	h.wait("马上说", func() bool { return h.cards(model.Timeout) == 2 })
	if n.Load() != 4 {
		t.Fatal("再试也没用的别试")
	}
}

// 老设置里的「自动判断」是以前的默认值，升级后换成新的默认；用户之后自己选的不再动。
func TestSettingsMigrate(t *testing.T) {
	h := setup(t, nil)
	must(t, h.c.do(func(b *batch) error {
		h.c.settings.Version, h.c.settings.PermissionMode, h.c.settings.Careful = 0, "auto", true
		b.put("settings", "settings", &h.c.settings)
		return nil
	}))
	h.c.Close()
	h.easy = true
	h.open()
	s := h.c.State().Settings
	if s.PermissionMode != "all" || s.Careful {
		t.Fatal(s)
	}
	s.PermissionMode, s.Version = "auto", 0
	must(t, h.c.SaveSettings(s))
	h.c.Close()
	h.open()
	if h.c.State().Settings.PermissionMode != "auto" {
		t.Fatal("用户自己选的被改了")
	}
}
