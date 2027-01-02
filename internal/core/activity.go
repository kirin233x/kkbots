package core

import (
	"slices"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
)

// ActivityStep 只记动作和时间，不把命令、路径、工具结果或回复内容放进动态。
type ActivityStep struct {
	At     time.Time `json:"at"`
	Action string    `json:"action"`
}

// progress 在持有 c.mu 时调用。连续的字只算一次，时间取最后一个字。
// 不用推送时间、跟进者的活动或定时器来刷新执行者的进度。
func (a *active) progress(action string) {
	if !a.group || a.aside {
		return
	}
	step := ActivityStep{At: time.Now(), Action: action}
	if n := len(a.steps); n != 0 && a.steps[n-1].Action == action {
		a.steps[n-1] = step
	} else {
		a.steps = append(a.steps, step)
		if len(a.steps) > 8 {
			a.steps = a.steps[1:]
		}
	}
	a.dirty = true
}

// 只认 Describe 中固定的动作名，不能把命令参数带过去。
func toolAction(description string) string {
	action, _, _ := strings.Cut(description, " ")
	switch action {
	case "运行命令", "修改文件", "查看", "搜索文件", "搜索网页", "看网页":
		return action
	}
	return "使用工具"
}

// RunEnd 让打开的动态面板在执行结束后仍能交代结果。只在内存短暂保留，
// 不把已结束的工作放回 State.Runs，也不从「不再运行」推断「成功」。
type RunEnd struct {
	ID      string          `json:"id"`
	ChatID  string          `json:"chatId"`
	BotID   string          `json:"botId"`
	TaskID  string          `json:"taskId,omitempty"`
	RootID  string          `json:"rootId,omitempty"`
	Started time.Time       `json:"started"`
	Ended   time.Time       `json:"ended"`
	Status  model.RunStatus `json:"status"`
	Steps   []ActivityStep  `json:"steps,omitempty"`
}

func (c *Core) recordEnd(r *model.Run, a *active) {
	if !a.group || a.aside || r.Status == model.Queued || r.Status == model.Interrupted {
		return
	}
	c.recent = slices.DeleteFunc(c.recent, func(v RunEnd) bool {
		return v.ChatID == r.ChatID && v.BotID == r.BotID || r.Ended.Sub(v.Ended) > 2*time.Minute
	})
	c.recent = append(c.recent, RunEnd{
		ID: r.ID, ChatID: r.ChatID, BotID: r.BotID, TaskID: r.TaskID, RootID: r.RootID,
		Started: r.Started, Ended: r.Ended, Status: r.Status, Steps: slices.Clone(a.steps),
	})
	if len(c.recent) > 16 {
		c.recent = c.recent[1:]
	}
}
