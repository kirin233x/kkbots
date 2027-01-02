package core

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

func TestGroupActivity(t *testing.T) {
	finish := make(chan struct{})
	h := setup(t, func(c call) (string, error) {
		if c.bot != "开发" {
			return "我会跟进。", nil
		}
		c.obs.Delta("好")
		c.obs.Delta("的")
		c.obs.Reset()
		c.obs.Check(policy.Call{Tool: "Bash", Command: "echo private-command"})
		c.obs.Log("结果 private-output")
		select {
		case <-finish:
		case <-c.ctx.Done():
		}
		return "处理完了", nil
	})
	h.send("@开发 查一下")
	h.wait("开始执行", func() bool {
		s := h.c.Streams()
		return len(s) == 1 && len(s[0].Steps) >= 3
	})
	stream := h.c.Streams()[0]
	if steps := stream.Steps; len(steps) != 3 || steps[0].Action != "回复" || steps[1].Action != "运行命令" || steps[2].Action != "收到工具结果" {
		t.Fatalf("动作没有按顺序合并：%+v", steps)
	}
	last := stream.Steps[2]
	h.send("@主管 帮我盯着，有进展告诉我")
	h.wait("主管结束本轮后仍显示跟进关系", func() bool {
		runs := h.c.State().Runs
		return len(runs) == 1 && runs[0].Watcher == h.group().Leader && !runs[0].WatchedAt.IsZero()
	})
	if h.c.Streams()[0].Steps[2] != last {
		t.Fatal("跟进者的活动不能刷新执行者的进度")
	}
	close(finish)
	h.idle()
	state := h.c.State()
	var found bool
	for _, end := range state.Recent {
		if end.ID == stream.RunID {
			found = end.Status == model.Finished && !end.Ended.Before(last.At) && len(end.Steps) == 3
		}
	}
	if !found || len(state.Runs) > 0 || len(h.c.Streams()) > 0 {
		t.Fatal("结束后只留下简要结果", state.Recent)
	}
	data, err := json.Marshal(state.Recent)
	must(t, err)
	if strings.Contains(string(data), "private-") {
		t.Fatal("不能把命令参数或输出放到动态里")
	}
	must(t, h.c.ClearGroupHistory(h.group().ID, h.group().LastSeq))
	if len(h.c.State().Recent) != 0 {
		t.Fatal("清空群聊后还有工作动态")
	}
}

func TestBoundedActivity(t *testing.T) {
	a := &active{group: true}
	a.progress("回复")
	before := a.liveStream()
	a.progress("回复")
	if len(a.steps) != 1 || a.steps[0].At.Before(before.Steps[0].At) {
		t.Fatal("流式输出应当只更新最近一次时间")
	}
	for i := 0; i < 40; i++ {
		a.progress("运行命令")
		a.progress("收到工具结果")
	}
	if len(a.steps) != 8 || before.Steps[0].Action != "回复" || a.steps[7].Action != "收到工具结果" {
		t.Fatal("只保留最近八个步骤且不能改写旧快照")
	}
	for _, a := range []*active{{}, {group: true, aside: true}} {
		a.progress("回复")
		if len(a.steps) != 0 {
			t.Fatal("私聊和插话不记为群聊执行进展")
		}
	}
}
