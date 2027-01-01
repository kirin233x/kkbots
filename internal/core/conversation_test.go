package core

import (
	"github.com/kirin233x/kkbots/internal/model"
	"strings"
	"testing"
)

func TestFollowupAndVisibleText(t *testing.T) {
	ready := make(chan struct{}, 2)
	h := setup(t, func(c call) (string, error) {
		c.obs.Delta("先查资料。")
		c.obs.Reset()
		ready <- struct{}{}
		select {
		case f := <-c.req.Followups:
			if !strings.Contains(f.Text, "改成中文") {
				t.Error(f.Text)
			}
			f.Accept()
		case <-c.ctx.Done():
			return "", c.ctx.Err()
		}
		return "查好了。", nil
	})
	h.send("查资料")
	h.wait("工具切换", func() bool { return len(ready) > 0 })
	if got := h.script(h.group().ID); got != "我：查资料\n主管：先查资料。" {
		t.Fatal("说完一段就该看得到", got)
	}
	h.send("改成中文")
	h.idle()
	if len(h.who()) != 1 {
		t.Fatal(h.who())
	}
	if got := h.script(h.group().ID); got != "我：查资料\n主管：先查资料。\n我：改成中文\n主管：查好了。" {
		t.Fatal("插话之后的回答要在插话下面", got)
	}
}

func TestLeaderSeesUntrackedChat(t *testing.T) {
	release := make(chan struct{})
	h := setup(t, func(c call) (string, error) {
		if c.bot == "开发" {
			select {
			case <-release:
			case <-c.ctx.Done():
			}
			return "做完了", nil
		}
		if c.req.Trigger != "" && !strings.Contains(c.req.Prompt, "开发：正在处理") {
			t.Error("缺少执行中的对话")
		}
		if c.req.Trigger != "" {
			if _, err := c.tool("create_task", map[string]string{"title": "换个说法重新建单", "assignee": "开发"}); err != nil {
				t.Error(err)
			}
			return "@开发 有进展就说一声", nil
		}
		return "收到", nil
	})
	h.send("@开发 查一下")
	h.wait("开始", func() bool { return len(h.who()) == 1 })
	h.send("@主管 有进展告诉我")
	h.wait("主管响应", func() bool { return len(h.who()) == 2 })
	close(release)
	h.idle()
	if got := strings.Join(h.who(), ","); got != "开发,主管,主管" {
		t.Fatal(got)
	}
}

func TestParentProgress(t *testing.T) {
	p := &model.Task{ID: "parent", Status: model.Done}
	child := &model.Task{ID: "child", ParentID: p.ID, Status: model.Doing}
	c := Core{tasks: map[string]*model.Task{p.ID: p, child.ID: child}}
	if c.progressMap()[p.ID] != model.Doing {
		t.Fatal("过早完成")
	}
	child.Status = model.InCheck
	if c.progressMap()[p.ID] != model.Waiting {
		t.Fatal("未等待验收")
	}
	child.Status = model.Done
	if c.progressMap()[p.ID] != model.Done {
		t.Fatal("未完成")
	}
}
