package core

import (
	"strings"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

func (h *harness) says(chat string) (out []model.Message) {
	msgs, err := h.c.Messages(chat, 0)
	must(h.t, err)
	for _, m := range msgs {
		if m.Kind == model.Text {
			out = append(out, m)
		}
	}
	return out
}

func (h *harness) script(chat string) string {
	var out []string
	for _, m := range h.says(chat) {
		who := "我"
		if m.Sender != model.UserID {
			who = h.c.botName(m.Sender)
		}
		out = append(out, who+"："+m.Text)
	}
	return strings.Join(out, "\n")
}

// 三个 bot 一起答，谁先开口谁在前。先开口的后写完，位置也不动；中途插话不会让写到一半的挪到下面去。
func TestPlacesAreFixed(t *testing.T) {
	gate := map[string]chan bool{"主管": make(chan bool), "开发": make(chan bool), "助理": make(chan bool)}
	h := setup(t, func(c call) (string, error) {
		if !strings.Contains(c.req.Trigger, "第一件") {
			return "第二件也好", nil
		}
		<-gate[c.bot]
		c.obs.Delta(c.bot + "开口")
		<-gate[c.bot]
		c.obs.Delta("，说完")
		return c.bot + "开口，说完", nil
	})
	g := h.group().ID
	h.send("@所有人 第一件")
	for i, name := range []string{"助理", "主管", "开发"} {
		gate[name] <- true
		h.wait(name+"占好位置", func() bool { return len(h.says(g)) == i+2 })
	}
	before := h.says(g)
	if !before[1].Live || before[1].ReplyTo != before[0].ID {
		t.Fatal("正在写的要有标记，要知道回的是哪条")
	}
	h.send("@助理 第二件")
	gate["开发"] <- true
	h.wait("开发写完", func() bool { return !h.says(g)[3].Live })
	gate["主管"] <- true
	gate["助理"] <- true
	h.idle()
	want := "我：@所有人 第一件\n助理：助理开口，说完\n主管：主管开口，说完\n开发：开发开口，说完\n我：@助理 第二件\n助理：第二件也好"
	if got := h.script(g); got != want {
		t.Fatal(got)
	}
	after := h.says(g)
	for i := range before {
		if before[i].ID != after[i].ID || after[i].Live {
			t.Fatal("位置变了")
		}
	}
	if after[5].ReplyTo != after[4].ID {
		t.Fatal("第二件的回答要挂在第二条上")
	}
}

// 干活干到一半插话：之前说的留在原处，之后的回答另起一条，挂在新消息上。下一轮不会再看一遍这条。
func TestInterjection(t *testing.T) {
	ready := make(chan bool)
	h := setup(t, func(c call) (string, error) {
		if strings.Contains(c.req.Trigger, "再来") {
			if strings.Contains(c.req.Prompt, "改成蓝色") || strings.Contains(c.req.Prompt, "我来做") {
				t.Error("中途收到过的又带了一遍", c.req.Prompt)
			}
			return "好", nil
		}
		c.obs.Delta("我来做")
		c.obs.Reset()
		ready <- true
		f := <-c.req.Followups
		f.Accept()
		c.obs.Delta("改成蓝色没问题")
		c.obs.Reset()
		c.obs.Delta("都做完了")
		return "都做完了", nil
	})
	dm := "dm-" + h.bot("开发").ID
	must(t, h.c.Send(dm, "做个按钮"))
	<-ready
	must(t, h.c.Send(dm, "改成蓝色"))
	h.idle()
	if got := h.script(dm); got != "我：做个按钮\n开发：我来做\n我：改成蓝色\n开发：改成蓝色没问题\n开发：都做完了" {
		t.Fatal(got)
	}
	s := h.says(dm)
	if s[1].ReplyTo != s[0].ID || s[3].ReplyTo != s[2].ID || s[4].ReplyTo != s[2].ID {
		t.Fatal("回的是哪条记错了")
	}
	must(t, h.c.Send(dm, "再来"))
	h.idle()
}

// 用户在等，一个字没说就动手的拦一次。说了就不拦，不听劝也只拦一次。
func TestSpeakFirst(t *testing.T) {
	look := policy.Call{Tool: "Bash", Command: "ls"}
	h := setup(t, func(c call) (string, error) {
		allow := func() bool { return c.obs.Check(look).Action == policy.Allow }
		if !strings.Contains(c.req.Prompt, "等你回应") && !strings.Contains(c.req.Trigger, "任务") {
			t.Error("提示里要说先回一句")
		}
		switch {
		case strings.Contains(c.req.Trigger, "任务"):
			if strings.Contains(c.req.Prompt, "打回") {
				if allow() {
					t.Error("打回之后也要先回一句")
				}
				c.obs.Reset()
				c.obs.Delta("这就改")
				c.obs.Reset()
				c.obs.Delta("过程里的话")
				c.obs.Reset()
			} else if !allow() {
				t.Error("后台任务没人等着，不用拦")
			}
			c.obs.Check(policy.Call{Tool: "Write", Path: c.req.Workdir + "/a"})
			return "改好了", nil
		case strings.Contains(c.req.Trigger, "闷头"):
			if allow() || allow() {
				t.Error("同一条里的几个操作都要拦")
			}
			time.Sleep(800 * time.Millisecond) // 有的后端被拦了也不报新的一步
			if !allow() {
				t.Error("只拦一次")
			}
			return "做完了", nil
		case strings.Contains(c.req.Trigger, "提问"):
			if v := c.obs.Check(policy.Call{Tool: "Bash", Command: `"$KKBOTS_BIN" tool ask_user '{}'`}); v.Action != policy.Allow {
				t.Error("问用户本身就是回应")
			}
			return "", nil
		}
		c.obs.Delta("我去看看")
		if !allow() {
			t.Error("说过话了就不该拦")
		}
		c.obs.Reset()
		return "看完了", nil
	})
	h.polite = true
	dm := "dm-" + h.bot("开发").ID
	for _, s := range []string{"看看", "闷头干", "提问"} {
		must(t, h.c.Send(dm, s))
		h.idle()
	}
	if got := h.script(dm); got != "我：看看\n开发：我去看看\n开发：看完了\n我：闷头干\n开发：做完了\n我：提问" {
		t.Fatal(got)
	}
	out, err := h.c.CreateTask(dm, "任务", "", h.bot("开发").ID)
	must(t, err)
	h.idle()
	must(t, h.c.RejectTask(out.ID, "颜色不对"))
	h.idle()
	if got := h.script(dm); !strings.HasSuffix(got, "开发：改好了\n开发：这就改\n开发：过程里的话\n\n改好了") {
		t.Fatal("打回要先回一句；过程和结果做完一起说", got)
	}
}

func TestStoppedAndSilent(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		switch {
		case strings.Contains(c.req.Trigger, "不用回"):
			c.obs.Delta("[静")
			time.Sleep(150 * time.Millisecond)
			c.obs.Delta("默]")
			return "[静默]", nil
		case strings.Contains(c.req.Trigger, "重发"):
			c.obs.Delta("先查资料")
			c.obs.Reset()
			c.obs.Delta("先查")
			time.Sleep(150 * time.Millisecond)
			c.obs.Delta("资料")
			return "先查资料", nil
		}
		c.obs.Delta("说到一")
		<-c.ctx.Done()
		return "", c.ctx.Err()
	})
	dm := "dm-" + h.bot("开发").ID
	must(t, h.c.Send(dm, "不用回"))
	h.idle()
	must(t, h.c.Send(dm, "重发"))
	h.idle()
	must(t, h.c.Send(dm, "慢"))
	h.wait("开口", func() bool { return len(h.says(dm)) == 5 })
	h.c.Stop(dm)
	h.idle()
	s := h.says(dm)
	if got := h.script(dm); got != "我：不用回\n我：重发\n开发：先查资料\n我：慢\n开发：说到一" || s[4].Live {
		t.Fatal(got)
	}
	// 突然退出时没写完的，重开后不再显示成还在写。
	must(t, h.c.do(func(b *batch) error { s[4].Live = true; b.update = append(b.update, &s[4]); return nil }))
	h.c.Close()
	h.open()
	if h.says(dm)[4].Live {
		t.Fatal("没人在写了")
	}
	_ = backend.Tokens{}
}

// 回复某一条：没点名就找那条的作者，原话带给它；选中哪句就带哪句。
func TestReplyTo(t *testing.T) {
	h := setup(t, func(c call) (string, error) { return c.bot + "说：第一点。第二点。", nil })
	g := h.group().ID
	must(t, h.c.Send(g, "@助理 说两点"))
	h.idle()
	s := h.says(g)
	must(t, h.c.Reply(g, "这个不对", s[1].ID, "第二点。"))
	h.idle()
	if w := h.who(); w[len(w)-1] != "助理" {
		t.Fatal("没点名应该找写那条的人", w)
	}
	last := h.f.calls[len(h.f.calls)-1].req
	if !strings.Contains(last.Prompt, "（回复 助理 说的：「第二点。」）这个不对") {
		t.Fatal(last.Prompt)
	}
	if m := h.says(g)[2]; m.ReplyTo != s[1].ID || m.Quote != "第二点。" {
		t.Fatal(m)
	}
	must(t, h.c.Reply(g, "@开发 你看呢", s[1].ID, ""))
	h.idle()
	if w := h.who(); w[len(w)-1] != "开发" || !strings.Contains(h.f.calls[len(h.f.calls)-1].req.Prompt, "助理说：第一点。第二点。") {
		t.Fatal("点了名就听点名的", w)
	}
	// 回复自己的话，还是找主管。
	must(t, h.c.Reply(g, "补充一下", s[0].ID, ""))
	h.idle()
	if w := h.who(); w[len(w)-1] != "主管" {
		t.Fatal(w)
	}
	if h.c.Reply(g, "x", "没有", "") == nil || h.c.Reply("dm-"+h.bot("开发").ID, "x", s[1].ID, "") == nil {
		t.Fatal("别的会话的、没有的，不能回")
	}
}
