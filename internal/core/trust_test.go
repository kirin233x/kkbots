package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

func TestHandsOffWords(t *testing.T) {
	for s, want := range map[string]bool{
		"你直接搞，不要一直问我权限": true, "我要睡了，把这几件做完": true, "别问我，做完就行": true, "你看着办": true, "不用我验收": true, "直接改 README": true, "放手去做": true, "我先下班了，你继续": true, "不要再问我了": true, "无需确认": true,
		"不要直接改，先给我看方案": false, "改完给我看": false, "帮我看看登录": false, "问我一个问题": false, "等我确认再动": false, "你为什么不问我": false, "睡眠功能怎么做": false, "做完先让我验收": false,
	} {
		if handsOff(s) != want {
			t.Errorf("%s: %v", s, !want)
		}
	}
}

func (h *harness) cards(kind model.MessageKind) (n int) {
	for _, k := range h.c.State().Cards {
		if kind == "" || k.Kind == kind {
			n++
		}
	}
	return n
}

func (h *harness) digest(chat string) *model.Card {
	msgs, _ := h.c.Messages(chat, 0)
	for _, m := range msgs {
		if m.Kind == model.Digest {
			return m.Card
		}
	}
	return nil
}

// 睡前说一句「直接搞」：不出一张卡片，东西都在用户的目录里，没做完会接着做，醒来有一份汇总，每件都退得回。
func TestNightShift(t *testing.T) {
	var step atomic.Int32
	h := setup(t, func(c call) (string, error) {
		write := func(name string) {
			c.obs.Check(policy.Call{Tool: "Write", Path: filepath.Join(c.req.Workdir, name)})
			_ = os.WriteFile(filepath.Join(c.req.Workdir, name), []byte(name), 0o644)
		}
		switch {
		case strings.HasPrefix(c.req.Prompt, "这是任务"):
			if c.req.Auto || !strings.Contains(c.req.SystemPrompt, "用户放手了") || !strings.Contains(c.req.SystemPrompt, "三件事") {
				t.Error("成员也要知道放手了、原话是什么")
			}
			write("b.txt")
			return "b 好了", nil
		case strings.Contains(c.req.Prompt, "对照用户的原话"):
			if step.Add(1) == 1 {
				write("c.txt")
				return "接着做了第三件", nil
			}
			_, err := c.tool("all_done", map[string]string{"text": "三件都好了"})
			return "[静默]", err
		}
		write("a.txt")
		if strings.Contains(c.req.Trigger, "再做一个") {
			return "好", nil
		}
		out, err := c.tool("ask_user", map[string]string{"question": "用蓝色还是绿色"})
		if err != nil || !strings.Contains(out, "不会回答") {
			t.Error("不能停下来问", out, err)
		}
		if v := c.obs.Check(policy.Call{Tool: "Bash", Command: "sudo rm -rf /opt/x"}); v.Action != policy.Deny || !strings.Contains(v.Reason, "先做别的") {
			t.Error("危险的跳过，不能卡住", v)
		}
		if _, err := c.tool("create_task", map[string]string{"title": "做 b", "assignee": "开发"}); err != nil {
			t.Error(err)
		}
		return "先做了 a，b 派出去了", nil
	})
	git(t, h.work, "init", "-q")
	put(t, h.work, "old.txt", "旧的")
	git(t, h.work, "add", "-A")
	git(t, h.work, "commit", "-qm", "x")
	g := h.group().ID
	must(t, h.c.Send(g, "我睡了，三件事直接搞，不要问我"))
	h.wait("收工", func() bool { return h.digest(g) != nil })
	h.idle()
	d := h.digest(g)
	notes := strings.Join(d.Options, "\n")
	if h.cards("") != 0 || d.Detail != "三件都好了" || len(d.Tasks) != 3 || !strings.Contains(notes, "蓝色还是绿色") || !strings.Contains(notes, "sudo") || len(h.c.State().Trusts) != 0 {
		t.Fatalf("%d 张卡片 %+v", h.cards(""), d)
	}
	for _, f := range []string{"a.txt", "b.txt", "c.txt"} {
		if get(h.work, f) != f {
			t.Error("没合进用户的目录：" + f)
		}
	}
	// 事后后悔，只退那一件；别的和自己后来加的都在。
	put(t, h.work, "mine.txt", "我的")
	for _, x := range h.c.State().Tasks {
		if x.Status != model.Done || !x.Trusted {
			t.Fatal(x)
		}
		if x.Title == "做 b" {
			if p, err := h.c.Diff(x.ID, 0, "b.txt"); err != nil || !strings.Contains(p.Text, "+b.txt") {
				t.Fatal("还要看得到差异", p, err)
			}
			must(t, h.c.DiscardTask(x.ID))
			if h.c.DiscardTask(x.ID) == nil {
				t.Fatal("退过的不能再退")
			}
		}
	}
	if get(h.work, "b.txt") != "（没有）" || get(h.work, "a.txt") != "a.txt" || get(h.work, "mine.txt") != "我的" || get(h.work, "old.txt") != "旧的" {
		t.Fatal("退错了")
	}
	// 收工之后恢复平常，要验收。
	put(t, h.work, "a.txt", "换掉")
	must(t, h.c.Send(g, "@开发 再做一个"))
	h.wait("平时照常验收", func() bool { return h.cards(model.Review) == 1 })
}

// 同一轮里改完就收工，这一轮的改动也要先合进来，不能又变成要验收。
func TestDoneInOneGo(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		writes(c, "a.txt")
		_, err := c.tool("all_done", map[string]string{"text": "好了"})
		return "[静默]", err
	})
	dm := "dm-" + h.bot("开发").ID
	must(t, h.c.Send(dm, "我睡了，直接搞"))
	h.wait("收工", func() bool { return h.digest(dm) != nil })
	if d := h.digest(dm); h.cards("") != 0 || len(d.Tasks) != 1 || h.c.State().Tasks[0].Status != model.Done || len(h.who()) != 1 {
		t.Fatal(d, h.c.State().Tasks, h.who())
	}
}

func waitingRetry(h *harness) bool {
	runs := h.c.State().Runs
	return len(runs) == 1 && runs[0].Status == model.Queued && !runs[0].After.IsZero()
}

// 出错自己再试，额度用完等恢复，重启不丢；试够了才叫用户。
func TestRetryOvernight(t *testing.T) {
	var fails atomic.Int32
	h, k := timed(t, "2027-01-02 23:00", func(c call) (string, error) {
		if fails.Add(1) <= 2 {
			return "", errors.New("usage limit reached")
		}
		if strings.Contains(c.req.Prompt, "对照用户的原话") {
			_, err := c.tool("all_done", map[string]string{"text": "好了"})
			return "[静默]", err
		}
		if !strings.Contains(c.req.Prompt, "上一次没有做完") {
			t.Error("要说明是接着做")
		}
		return "做完了", nil
	})
	dm := "dm-" + h.bot("开发").ID
	h.c.keepQuota("claude/", backend.Quota{Windows: []backend.Window{{Name: "5 小时", Used: 100, Resets: at("2027-01-03 01:30")}}})
	must(t, h.c.Send(dm, "直接搞完，别问我"))
	h.wait("记下一会儿再试", func() bool { return fails.Load() == 1 && waitingRetry(h) })
	h.c.Close()
	h.open()
	time.Sleep(1200 * time.Millisecond)
	k.set("2027-01-03 01:29")
	time.Sleep(1200 * time.Millisecond)
	if fails.Load() != 1 || h.cards("") != 0 {
		t.Fatal("额度没恢复不要试", fails.Load())
	}
	k.set("2027-01-03 01:32")
	h.wait("恢复后再试", func() bool { return fails.Load() == 2 && waitingRetry(h) })
	k.set("2027-01-03 03:00")
	h.wait("做完收工", func() bool { return h.digest(dm) != nil })
	if h.cards("") != 0 {
		t.Fatal("不该有卡片")
	}
}

// 催了没动静就收工，不能一晚上空转；用户叫停、收回都马上算数。
func TestTrustEnds(t *testing.T) {
	h := setup(t, func(c call) (string, error) { return "嗯", nil })
	dm := "dm-" + h.bot("开发").ID
	must(t, h.c.Send(dm, "直接搞"))
	h.wait("收工", func() bool { return h.digest(dm) != nil })
	if n := len(h.who()); n > trustIdle+2 {
		t.Fatal("空转了", n)
	}
	must(t, h.c.Send(dm, "直接搞"))
	if len(h.c.State().Trusts) != 1 {
		t.Fatal("要看得出正在放手")
	}
	h.c.Stop(dm)
	if len(h.c.State().Trusts) != 0 {
		t.Fatal("停了就不再催")
	}
	must(t, h.c.SetTrust(dm, true))
	must(t, h.c.SetTrust(dm, false))
	h.idle()
	if len(h.c.State().Trusts) != 0 {
		t.Fatal("收回")
	}
}

// 说过要推送的可以推，没说的不推。
func TestTrustPush(t *testing.T) {
	var got []policy.Action
	h := setup(t, func(c call) (string, error) {
		if !strings.Contains(c.req.Prompt, "对照") {
			got = append(got, c.obs.Check(policy.Call{Tool: "Bash", Command: "git push"}).Action)
			ok, _ := c.obs.Confirm(c.ctx, policy.Call{Tool: "Bash", Command: "ls"}, policy.Verdict{Action: policy.Ask})
			if !ok {
				t.Error("后端自己想问的不该拦")
			}
		}
		_, err := c.tool("all_done", map[string]string{"text": "好"})
		return "", err
	})
	dm := "dm-" + h.bot("开发").ID
	for _, s := range []string{"直接搞", "直接搞，做完推上去"} {
		must(t, h.c.Send(dm, s))
		h.idle()
	}
	if len(got) != 2 || got[0] != policy.Deny || got[1] != policy.Allow {
		t.Fatal(got)
	}
}
