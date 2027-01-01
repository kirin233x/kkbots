package core

import (
	"strings"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
)

// nested 让主管派给开发，开发再派给助理，助理一直干到被停。
func nested(t *testing.T) *harness {
	h := setup(t, func(c call) (string, error) {
		switch {
		case c.bot == "主管" && strings.Contains(c.req.Prompt, "都有结果了"):
			return "汇总", nil
		case c.bot == "主管":
			return c.tool("create_task", map[string]string{"title": "总活", "assignee": "开发"})
		case c.bot == "开发":
			return c.tool("create_task", map[string]string{"title": "分活", "assignee": "助理"})
		}
		<-c.ctx.Done()
		return "", c.ctx.Err()
	})
	h.send("做个功能")
	h.wait("助理开工", func() bool { return h.task(2).Status == model.Doing && h.task(1).Status == model.Done })
	if h.task(1).ChildStatus != model.Doing {
		t.Fatal("子任务在做，上游不能算完成")
	}
	return h
}

func (h *harness) reports() int {
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	n := 0
	for _, c := range h.f.calls {
		if strings.Contains(c.req.Prompt, "都有结果了") {
			n++
		}
	}
	return n
}

func TestStoppedChildReleasesParent(t *testing.T) {
	h := nested(t)
	must(t, h.c.StopTask(h.task(2).ID))
	h.wait("停掉后汇总", func() bool { return h.reports() == 1 })
	h.idle()
	if p := h.task(1); p.ChildStatus != "" {
		t.Fatalf("上游还在等：%q", p.ChildStatus)
	}
}

func TestDeletedBotReleasesParent(t *testing.T) {
	h := nested(t)
	must(t, h.c.DeleteBot(h.bot("助理").ID))
	h.wait("删掉执行者后汇总", func() bool { return h.reports() == 1 })
	h.idle()
}

func TestDeletedChildReleasesParent(t *testing.T) {
	h := nested(t)
	must(t, h.c.DeleteTask(h.task(2).ID))
	h.wait("删掉后汇总", func() bool { return h.reports() == 1 })
	h.idle()
}

// 同一批里停掉最后一件，做完的那件也要汇总；只有一件又被停掉就不打扰。
func TestStopLastOfBatch(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		switch {
		case c.bot == "主管" && strings.Contains(c.req.Prompt, "都有结果了"):
			if !strings.Contains(c.req.Prompt, "已停止") {
				t.Error("汇总里没说停掉的那件")
			}
			return "汇总", nil
		case c.bot == "主管":
			// 同一个工作目录里按顺序做，先派快的。
			if strings.Contains(c.req.Prompt, "两件事") && !strings.Contains(c.req.Prompt, "一件事") {
				if _, err := c.tool("create_task", map[string]string{"title": "快活", "assignee": "开发"}); err != nil {
					return "", err
				}
			}
			_, err := c.tool("create_task", map[string]string{"title": "慢活", "assignee": "助理"})
			return "派了", err
		case c.bot == "助理":
			<-c.ctx.Done()
			return "", c.ctx.Err()
		}
		return "好了", nil
	})
	h.send("两件事")
	h.wait("快的做完", func() bool { return h.task(1).Status == model.Done && h.task(2).Status == model.Doing })
	must(t, h.c.StopTask(h.task(2).ID))
	h.wait("汇总", func() bool { return h.reports() == 1 })
	h.idle()

	h.send("一件事")
	h.wait("开工", func() bool { return h.task(3).Status == model.Doing })
	must(t, h.c.StopTask(h.task(3).ID))
	h.idle()
	time.Sleep(50 * time.Millisecond)
	if h.reports() != 1 {
		t.Fatal("唯一的任务是用户自己停的，不该再叫主管")
	}
}

func TestQueuedChildIsNotWaitingForUser(t *testing.T) {
	p := &model.Task{ID: "p", Status: model.Done}
	a := &model.Task{ID: "a", ParentID: "p", Status: model.Todo}
	b := &model.Task{ID: "b", ParentID: "p", Status: model.Done}
	c := Core{tasks: map[string]*model.Task{"p": p, "a": a, "b": b}}
	for _, x := range []struct {
		a, b model.TaskStatus
		note string
		want model.TaskStatus
	}{
		{model.Todo, model.Done, "", model.Todo},
		{model.Todo, model.Doing, "", model.Doing},
		{model.Doing, model.InCheck, "", model.Waiting},
		{model.Todo, model.Waiting, "", model.Waiting},
		{model.Todo, model.Done, "已停止", model.Done},
	} {
		a.Status, b.Status, a.Note = x.a, x.b, x.note
		if got := c.progressMap()["p"]; got != x.want {
			t.Errorf("%s %s %s: 得到 %s，要 %s", x.a, x.b, x.note, got, x.want)
		}
	}
}

// 先说话、再用工具、最后收尾：前面那段里的点名也算，结尾静默时结果不能丢。
func TestEarlySegments(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		switch c.bot {
		case "主管":
			c.obs.Delta("我看过了，@开发 你来改。")
			c.obs.Reset()
			return "安排好了。", nil
		case "开发":
			writes(c, "a.go")
			c.obs.Delta("改好了 a.go。")
			c.obs.Reset()
			return "[静默]", nil
		}
		return "", nil
	})
	h.send("做个功能")
	h.idle()
	if got := strings.Join(h.who(), ","); got != "主管,开发" {
		t.Fatal(got)
	}
	if r := h.task(1).Result; r != "改好了 a.go。" {
		t.Fatalf("结果丢了：%q", r)
	}
}

// 同样的任务还没结束时再建一次：不重复开工，但要告诉界面是哪一件。
func TestCreateExisting(t *testing.T) {
	h := setup(t, func(c call) (string, error) { writes(c, "b.txt"); return "好", nil })
	g, id := h.group().ID, h.bot("开发").ID
	first, err := h.c.CreateTask(g, "更新说明", "", id)
	must(t, err)
	h.idle()
	again, err := h.c.CreateTask(g, "更新说明", "", id)
	must(t, err)
	if first.Existing || !again.Existing || again.ID != first.ID || again.Num != 1 || len(h.who()) != 1 {
		t.Fatal(first, again, h.who())
	}
}
