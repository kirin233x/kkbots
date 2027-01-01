package core

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
)

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

func TestNextTime(t *testing.T) {
	// 2027-01-01 是周五。
	for _, x := range []struct {
		r           model.Routine
		after, want string
	}{
		{model.Routine{Time: "09:00"}, "2027-01-01 08:00", "2027-01-01 09:00"},
		{model.Routine{Time: "09:00"}, "2027-01-01 09:00", "2027-01-02 09:00"},
		{model.Routine{Time: "09:00", Days: []int{1, 2, 3, 4, 5}}, "2027-01-01 10:00", "2027-01-04 09:00"},
		{model.Routine{Time: "09:00", Days: []int{5}}, "2027-01-01 10:00", "2027-01-08 09:00"},
		{model.Routine{Time: "23:30", Days: []int{0}}, "2027-01-31 23:31", "2027-02-07 23:30"},
		{model.Routine{Time: "09:00", Date: "2027-01-31"}, "2027-01-01 10:00", "2027-01-31 09:00"},
		{model.Routine{Time: "09:00", Date: "2026-12-31"}, "2027-01-01 10:00", ""},
		{model.Routine{Every: 3}, "2027-01-01 10:00", "2027-01-01 13:00"},
		{model.Routine{Every: 3, Next: at("2027-01-01 09:00")}, "2027-01-01 16:30", "2027-01-01 18:00"},
	} {
		got := nextTime(&x.r, at(x.after))
		if x.want == "" && !got.IsZero() || x.want != "" && !got.Equal(at(x.want)) {
			t.Errorf("%+v 在 %s 之后: %s，要 %s", x.r, x.after, got, x.want)
		}
	}
	for in, want := range map[string]string{"每天": "每天 09:00", "工作日": "工作日 09:00", "1,3": "周一、周三 09:00", "周日、周六": "周日、周六 09:00", "天": "周日 09:00"} {
		days, err := parseDays(in)
		if err != nil || whenText(&model.Routine{Time: "09:00", Days: days}) != want {
			t.Errorf("%s: %v %v", in, days, err)
		}
	}
	if _, err := parseDays("明天"); err == nil {
		t.Error("看不懂要说")
	}
}

// 假时钟。
type clock struct{ v atomic.Int64 }

func (k *clock) set(s string)   { k.v.Store(at(s).Unix()) }
func (k *clock) now() time.Time { return time.Unix(k.v.Load(), 0) }

func timed(t *testing.T, start string, handle func(call) (string, error)) (*harness, *clock) {
	k := &clock{}
	k.set(start)
	h := setup(t, handle)
	h.c.Close()
	h.now = k.now
	h.open()
	return h, k
}

// quietly 给调度留一点时间，确认什么都没发生。
func (h *harness) quietly(want int) {
	h.t.Helper()
	time.Sleep(250 * time.Millisecond)
	h.idle()
	if n := len(h.who()); n != want {
		h.t.Fatalf("应该开工 %d 次，实际 %d 次", want, n)
	}
}

func TestRoutine(t *testing.T) {
	h, k := timed(t, "2027-01-01 08:00", func(c call) (string, error) { return "早报：一切正常", nil })
	g, dev := h.group().ID, h.bot("开发").ID
	id, err := h.c.SaveRoutine(model.Routine{ChatID: g, BotID: dev, Title: "早报", Detail: "看看项目有什么变化", Time: "9:00"})
	must(t, err)
	h.quietly(0)
	k.set("2027-01-01 09:01")
	h.wait("到点开工", func() bool { return len(h.who()) == 1 })
	h.quietly(1) // 同一次不能做两遍
	// 关掉再打开，也不能重做。
	h.c.Close()
	h.open()
	h.quietly(1)
	if r := h.c.State().Routines[0]; !r.Next.Equal(at("2027-01-02 09:00")) || !strings.Contains(h.f.calls[0].req.Prompt, "看看项目有什么变化") {
		t.Fatal(r)
	}
	// 关着的时候错过了，几小时内打开要补一次，并且带上次的结果。
	h.c.Close()
	k.set("2027-01-02 12:00")
	h.open()
	h.wait("补一次", func() bool { return len(h.who()) == 2 })
	h.quietly(2)
	if !strings.Contains(h.f.calls[1].req.Prompt, "早报：一切正常") {
		t.Fatal("没有带上次的结果")
	}
	// 错过太久就算了，只排下一次。
	h.c.Close()
	k.set("2027-01-05 23:00")
	h.open()
	h.quietly(2)
	// 暂停后不做；现在跑一次照样行。
	must(t, h.c.SwitchRoutine(id, false))
	k.set("2027-01-06 09:01")
	h.quietly(2)
	must(t, h.c.RunRoutine(id))
	h.quietly(3)
	must(t, h.c.SwitchRoutine(id, true))
	for day := 7; day < 15; day++ { // 做完的只留最近几次
		k.set(at("2027-01-01 09:01").AddDate(0, 0, day).Format("2006-01-02 15:04"))
		h.wait("每天一次", func() bool { return len(h.who()) == day-3 })
		h.idle()
	}
	n := 0
	for _, x := range h.c.State().Tasks {
		if x.Routine == id {
			n++
		}
	}
	if n > routineKeep+1 {
		t.Fatalf("留了 %d 条", n)
	}
	must(t, h.c.DeleteRoutine(id))
	k.set("2027-02-01 09:01")
	h.quietly(11)
}

// 上次的还没验收，这次就先不做，说一声。
func TestRoutineWaitsForReview(t *testing.T) {
	h, k := timed(t, "2027-01-01 08:00", func(c call) (string, error) { edit(c, "a.md", "x"); return "改了", nil })
	_, err := h.c.SaveRoutine(model.Routine{ChatID: h.group().ID, BotID: h.bot("开发").ID, Title: "整理", Time: "09:00"})
	must(t, err)
	k.set("2027-01-01 09:01")
	h.wait("待验收", func() bool { return h.task(1).Status == model.InCheck })
	k.set("2027-01-02 09:01")
	h.quietly(1)
	ms, _ := h.c.Messages(h.group().ID, 0)
	if last := ms[len(ms)-1].Text; !strings.Contains(last, "#1") || !strings.Contains(last, "这次没做") {
		t.Fatal(last)
	}
	must(t, h.c.ApproveTask(h.task(1).ID))
	k.set("2027-01-03 09:01")
	h.wait("接着做", func() bool { return len(h.who()) == 2 })
	h.idle()
}

func TestProposeRoutine(t *testing.T) {
	h, k := timed(t, "2027-01-01 08:00", func(c call) (string, error) {
		if c.req.Trigger != "" && strings.Contains(c.req.Trigger, "每天") {
			if _, err := c.tool("propose_routine", map[string]any{"title": "早报", "time": "明早"}); err == nil {
				t.Error("时间写错要告诉它")
			}
			_, err := c.tool("propose_routine", map[string]any{"title": "早报", "detail": "看变化", "time": "09:00", "days": "工作日", "assignee": "助理"})
			return "好", err
		}
		if strings.Contains(c.req.Trigger, "停了") {
			out, err := c.tool("list_routines", nil)
			if err != nil || !strings.Contains(out, "「早报」工作日 09:00，交给助理") {
				t.Error(out, err)
			}
			_, err = c.tool("pause_routine", map[string]any{"title": "早报"})
			return "停了", err
		}
		return "做了", nil
	})
	h.send("每天早上给我发早报")
	card := h.card(model.Schedule)
	h.idle()
	if len(h.c.State().Routines) != 0 {
		t.Fatal("没点头就生效了")
	}
	must(t, h.c.AnswerCard(card.ID, true, ""))
	r := h.c.State().Routines[0]
	if !r.On || !r.Next.Equal(at("2027-01-01 09:00")) || r.BotID != h.bot("助理").ID {
		t.Fatal(r)
	}
	h.send("把早报停了")
	h.idle()
	k.set("2027-01-01 09:01")
	h.quietly(2)
	if h.c.State().Routines[0].On {
		t.Fatal("没停")
	}
	// 执行者删了，定时任务一起删。
	must(t, h.c.DeleteBot(h.bot("助理").ID))
	if len(h.c.State().Routines) != 0 {
		t.Fatal("留下了没人做的定时任务")
	}
}

func TestOnce(t *testing.T) {
	h, k := timed(t, "2027-01-01 08:00", nil)
	in := model.Routine{ChatID: h.group().ID, BotID: h.bot("开发").ID, Title: "提醒", Time: "09:00", Date: "2027-01-01"}
	id, err := h.c.SaveRoutine(in)
	must(t, err)
	k.set("2027-01-01 09:00")
	h.wait("做了", func() bool { return len(h.who()) == 1 })
	h.quietly(1)
	if r := h.c.State().Routines[0]; r.On || h.c.SwitchRoutine(id, true) == nil {
		t.Fatal("只做一次的不能再打开")
	}
	if _, err := h.c.SaveRoutine(in); err == nil {
		t.Fatal("过去的时间要拒绝")
	}
}
