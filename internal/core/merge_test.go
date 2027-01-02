package core

import (
	"testing"

	"github.com/kirin233x/kkbots/internal/model"
)

func TestMergeReviewSurvivesRestart(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		writes(c, "b"+newID("")+".txt")
		return "处理结果", nil
	})
	h.send("@开发 写一个示例")
	h.idle()
	h.send("@开发 生成示例")
	h.idle()
	a, b := h.task(1), h.task(2)
	if len(h.c.State().Cards) != 2 {
		t.Fatal("缺少两张验收卡")
	}
	// 模拟旧版持久化的重复单。
	must(t, h.c.do(func(tx *batch) error {
		old := h.c.tasks[b.ID]
		old.Title = a.Title + "。"
		tx.put("task", old.ID, old)
		return nil
	}))
	h.c.Close()
	h.open()
	s := h.c.State()
	if len(s.Tasks) != 1 || len(s.Cards) != 1 || s.Cards[0].TaskID != a.ID || s.Tasks[0].Status != model.InCheck {
		t.Fatal(s)
	}
	m := s.Tasks[0].Merged
	if len(m) != 1 || m[0].ID != b.ID || m[0].Result != b.Result || m[0].LastRun == "" {
		t.Fatal(m)
	}
	must(t, h.c.ApproveTask(a.ID))
	h.send("@开发 再写别的")
	h.idle()
	if h.task(3).ID == "" || len(h.c.State().Cards) != 1 {
		t.Fatal("归档编号被复用或重复验收")
	}
}
func TestDuplicateFromSupervisor(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		if c.bot == "主管" {
			return c.tool("create_task", map[string]string{"title": "写一个示例", "assignee": "开发"})
		}
		writes(c, "b.txt")
		return "完成", nil
	})
	h.send("@开发 写一个示例")
	h.idle()
	h.send("@主管 跟进一下")
	h.idle()
	if len(h.who()) != 2 || len(h.c.State().Tasks) != 1 || len(h.c.State().Cards) != 1 {
		t.Fatal(h.who(), h.c.State().Tasks)
	}
}
func TestMergeQueuedTask(t *testing.T) {
	release := make(chan struct{})
	h := setup(t, func(c call) (string, error) {
		select {
		case <-release:
		case <-c.ctx.Done():
		}
		return "好", nil
	})
	g, id := h.group().ID, h.bot("开发").ID
	must(t, second(h.c.CreateTask(g, "写示例", "", id)))
	must(t, second(h.c.CreateTask(g, "写示例。", "", id)))
	if len(h.c.State().Tasks) != 1 {
		t.Fatal("重复请求未被复用")
	}
	close(release)
	h.idle()
	if len(h.who()) != 1 || len(h.c.State().Tasks) != 1 {
		t.Fatal("重复执行")
	}
}

func TestTrackedWorkReconcilesOnce(t *testing.T) {
	h := setup(t, nil)
	g := h.group()
	dev := h.bot("开发").ID
	must(t, h.c.do(func(b *batch) error {
		initial := h.c.message(g.ID, model.UserID, model.Text, "@开发 校对一下，春天")
		watch := h.c.message(g.ID, model.UserID, model.Text, "@主管 盯着他干完，干完告诉我")
		b.add = append(b.add, initial, watch)
		r := &model.Run{ID: "old", Kind: model.ChatRun, Status: model.Finished, RootID: initial.ID, ChatID: g.ID, BotID: dev, Started: initial.Created, Changed: true}
		h.c.runs[r.ID] = r
		b.put("run", r.ID, r)
		main := h.c.newTask(b, g.ID, "校对《春天》全文", "", dev, g.Leader, watch.ID)
		auto := h.c.newTask(b, g.ID, "校对一下，春天", "", dev, dev, initial.ID)
		auto.Auto = true
		auto.Status = model.Done
		main.Status = model.Done
		unrelated := h.c.newTask(b, g.ID, "校对《秋天》全文", "", dev, g.Leader, watch.ID)
		unrelated.Status = model.Done
		return nil
	}))
	for range 2 {
		h.c.Close()
		h.open()
		if len(h.c.State().Tasks) != 2 || len(h.task(1).Merged) != 1 || h.task(1).Merged[0].LastRun != "old" || h.task(3).ID == "" || len(h.who()) != 0 {
			t.Fatal(h.c.State().Tasks)
		}
	}
}
