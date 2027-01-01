package core

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

func side(c call) bool { return strings.Contains(c.req.Prompt, "你手上的活") }

// notes 是几个协程一起写的记录。
type notes struct {
	mu   sync.Mutex
	list []string
}

func (n *notes) add(s string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = append(n.list, s)
	return len(n.list)
}

func (n *notes) all() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.list)
}

// busyBot 让开发干一件长活：先说一句，跑一步，然后等 next；每收到一次就看看有没有追问。
func busyBot(t *testing.T, answer func(call) (string, error)) (*harness, string, chan bool, *notes) {
	next := make(chan bool)
	heard := &notes{}
	h := setup(t, func(c call) (string, error) {
		if side(c) {
			return answer(c)
		}
		if !strings.Contains(c.req.Trigger, "长活") {
			return "好的：" + c.req.Trigger, nil
		}
		c.obs.Log("运行命令 npm test")
		c.obs.Log("结果 通过了 12 条")
		c.obs.Delta("我来做长活")
		c.obs.Reset()
		for {
			select {
			case <-c.ctx.Done():
				return "", c.ctx.Err()
			case more := <-next:
				for len(c.req.Followups) > 0 {
					f := <-c.req.Followups
					f.Accept()
					heard.add(f.Text)
				}
				if !more {
					return "长活做完了", nil
				}
			}
		}
	})
	h.chatty = true
	dm := "dm-" + h.bot("开发").ID
	must(t, h.c.Send(dm, "做个长活"))
	h.wait("干起来", func() bool { return len(h.says(dm)) == 2 })
	return h, dm, next, heard
}

func (h *harness) lastSays(chat, want string) {
	h.t.Helper()
	h.wait(want, func() bool { s := h.says(chat); return s[len(s)-1].Text == want && !s[len(s)-1].Live })
}

// 长活还在跑，问进展马上有回答，手上的活不停；下一轮知道自己回过什么，不会再答一遍。
func TestAskWhileBusy(t *testing.T) {
	h, dm, next, heard := busyBot(t, func(c call) (string, error) {
		for _, want := range []string{"做个长活", "我来做长活", "npm test", "通过了 12 条", "现在到哪了"} {
			if !strings.Contains(c.req.Prompt, want) {
				t.Error("要看得到手上的活：" + want)
			}
		}
		if !c.req.ReadOnly || c.req.SessionID != "" || c.req.Followups != nil || c.obs.Check(policy.Call{Tool: "Write", Path: "/x"}).Action != policy.Deny || c.obs.Check(policy.Call{Tool: "Bash", Command: `"$KKBOTS_BIN" tool create_task '{}'`}).Action != policy.Deny {
			t.Error("抽空回话不能改东西，不能动原来的会话")
		}
		c.obs.Delta("[")
		time.Sleep(150 * time.Millisecond)
		c.obs.Delta("答]\n测试过了，")
		time.Sleep(150 * time.Millisecond)
		c.obs.Delta("还差文档")
		return "[答]\n测试过了，还差文档", nil
	})
	must(t, h.c.Send(dm, "现在到哪了"))
	h.lastSays(dm, "测试过了，还差文档")
	if s := h.says(dm); !s[3].Aside || s[3].ReplyTo != s[2].ID {
		t.Fatal(s[3])
	}
	if h.c.engaged(dm, h.bot("开发").ID) == nil {
		t.Fatal("手上的活被打断了")
	}
	next <- false
	h.idle()
	if len(heard.all()) != 0 || h.script(dm) != "我：做个长活\n开发：我来做长活\n我：现在到哪了\n开发：测试过了，还差文档\n开发：长活做完了" {
		t.Fatal(heard.all(), h.script(dm))
	}
	must(t, h.c.Send(dm, "谢谢"))
	h.idle()
	last := h.f.calls[len(h.f.calls)-1].req
	if !strings.Contains(last.Prompt, "（你忙的时候已经回过）测试过了") || last.SessionID == "" {
		t.Fatal("要知道自己抽空回过", last.Prompt)
	}
}

// 新要求先回一句，再转给正在做的那一轮；它没机会看到就接着开一轮做，不会丢。
func TestChangeWhileBusy(t *testing.T) {
	for _, seen := range []bool{true, false} {
		h, dm, next, heard := busyBot(t, func(c call) (string, error) { return "[转]\n好，按钮改蓝色，我顺手一起改", nil })
		must(t, h.c.Send(dm, "按钮改成蓝色"))
		h.lastSays(dm, "好，按钮改蓝色，我顺手一起改")
		h.wait("转过去", func() bool { return len(h.c.engagedFollow(dm)) == 1 })
		if seen {
			next <- true
			if h.wait("收到", func() bool { return len(h.c.State().Runs) == 1 }); len(heard.all()) != 1 || !strings.Contains(heard.all()[0], "按钮改成蓝色") || !strings.Contains(heard.all()[0], "不用再回应") {
				t.Fatal(heard.all())
			}
			next <- false
			h.idle()
			if got := h.script(dm); !strings.HasSuffix(got, "我顺手一起改\n开发：长活做完了") {
				t.Fatal(got)
			}
			continue
		}
		h.c.mu.Lock()
		a := h.c.engaged(dm, h.bot2("开发"))
		h.c.mu.Unlock()
		<-a.follow // 后端不支持中途插话
		next <- false
		h.idle()
		if got := h.script(dm); !strings.HasSuffix(got, "开发：长活做完了\n开发：好的：按钮改成蓝色") {
			t.Fatal("没看到的要接着做", got)
		}
		if p := h.f.calls[len(h.f.calls)-1].req.Prompt; !strings.Contains(p, "已经先回过用户") || strings.Contains(p, "等你回应") {
			t.Fatal("不用再打一次招呼", p)
		}
	}
}

func (h *harness) bot2(name string) string {
	for id, b := range h.c.bots {
		if b.Name == name {
			return id
		}
	}
	return ""
}

func (c *Core) engagedFollow(chat string) []bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, a := range c.active {
		if a.chatID == chat && !a.aside {
			return make([]bool, len(a.follow))
		}
	}
	return nil
}

func TestStopBySaying(t *testing.T) {
	h, dm, _, _ := busyBot(t, func(c call) (string, error) { return "[停]\n好，停了", nil })
	must(t, h.c.Send(dm, "别做了"))
	h.idle()
	if got := h.script(dm); !strings.HasSuffix(got, "我：别做了\n开发：好，停了") || len(h.c.State().Runs) != 0 {
		t.Fatal(got)
	}
}

// 没按格式回、回话失败：都不能把用户的话弄丢。连着问几句，一起回。
func TestAsideTrouble(t *testing.T) {
	var n atomic.Int32
	gate := make(chan bool)
	h, dm, next, heard := busyBot(t, func(c call) (string, error) {
		switch n.Add(1) {
		case 1:
			<-gate
			return "忘了写标记", nil
		case 2:
			if !strings.Contains(c.req.Prompt, "第二句") || !strings.Contains(c.req.Prompt, "第三句") {
				t.Error("等着的几句要一起回")
			}
			return "", errors.New("接口挂了")
		}
		return "[答]\n嗯", nil
	})
	must(t, h.c.Send(dm, "第一句"))
	h.wait("开始回", func() bool { return n.Load() == 1 })
	must(t, h.c.Send(dm, "第二句"))
	must(t, h.c.Send(dm, "第三句"))
	close(gate)
	h.wait("都转过去", func() bool { return len(h.c.engagedFollow(dm)) == 2 })
	next <- true
	next <- false
	h.idle()
	all := strings.Join(heard.all(), "\n")
	if n.Load() != 2 || !strings.Contains(all, "第一句") || !strings.Contains(all, "第二句") || !strings.Contains(all, "第三句") || len(h.c.State().Cards) != 0 {
		t.Fatal(n.Load(), all)
	}
}

// 后台任务在跑：聊天里问得到进展，能转话、能叫停；没来得及看到的补充会接着做。
func TestTalkAboutTask(t *testing.T) {
	release := make(chan bool)
	runs := &notes{}
	h := setup(t, func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.req.Prompt, "这是任务"):
			c.obs.Log("运行命令 make report")
			if runs.add(c.req.Prompt) == 1 {
				<-release
			}
			return "任务这轮做完", nil
		case strings.Contains(c.req.Trigger, "到哪了"):
			if !strings.Contains(c.req.Prompt, "make report") {
				t.Error("要知道自己后台做到哪", c.req.Prompt)
			}
			return "在出报告", nil
		case strings.Contains(c.req.Trigger, "加一列"):
			out, err := c.tool("tell_task", map[string]any{"num": 1, "text": "加一列总数"})
			return out, err
		}
		return "", nil
	})
	dev := h.bot("开发").ID
	dm := "dm-" + dev
	_, err := h.c.CreateTask(dm, "出报告", "", dev)
	must(t, err)
	h.wait("任务开工", func() bool { return len(runs.all()) == 1 })
	must(t, h.c.Send(dm, "到哪了"))
	h.lastSays(dm, "在出报告")
	must(t, h.c.Send(dm, "加一列总数"))
	h.wait("转过去", func() bool { s := h.says(dm); return strings.Contains(s[len(s)-1].Text, "转给正在做的") })
	release <- true
	h.idle()
	if len(runs.all()) != 2 || !strings.Contains(runs.all()[1], "加一列总数") || h.c.State().Tasks[0].Status != model.Done {
		t.Fatal("没看到的补充要接着做", len(runs.all()), h.c.State().Tasks[0].Status)
	}
}
