package core

import (
	"fmt"
	"sort"
	"strings"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/model"
)

// 工具调用会开启新的文本段。保留已展示的段落，最后一段可能被后端原样重发。
func (a *active) visible(tail string) string {
	if len(a.parts) == 0 {
		return tail
	}
	prefix := strings.Join(a.parts, "\n\n")
	if tail == "" || tail == quiet || strings.HasSuffix(prefix, "\n\n"+tail) || prefix == tail {
		return prefix
	}
	if strings.HasPrefix(tail, prefix) {
		return tail
	}
	return prefix + "\n\n" + tail
}

// 同会话的追问先落库，再尝试交给当前轮。只有确认送达才撤掉对应的候补轮次。
// replied 是已经抽空回过的话，空着表示还没回。
func (c *Core) offer(b *batch, q *model.Run, list []model.Message, replied string) {
	a := c.engaged(q.ChatID, q.BotID)
	if q.Kind != model.ChatRun || q.Note != "" || a == nil {
		return
	}
	last := list[len(list)-1]
	text := "用户补充（先用一句话回应这条，再在当前轮处理，不重复已做的工作）："
	if replied != "" {
		text = "用户补充（你刚才已经抽空回过他：「" + clip(replied, 300) + "」，不用再回应；把它用到手上的活里，已经做好的不重做）："
	}
	for i, m := range list {
		if i > 0 {
			text += "\n"
		}
		text += m.Text + c.listFiles(m.Files)
	}
	b.after = append(b.after, func() {
		f := backend.Followup{Text: text, Accept: func() {
			_ = c.do(func(tx *batch) error {
				if c.active[a.runID] != a || c.runs[q.ID] != q || q.Status != model.Queued {
					return nil
				}
				if q.Trigger == last.ID && q.Kind == model.ChatRun && q.Note == "" {
					delete(c.runs, q.ID)
					tx.del("run", q.ID)
				}
				for _, m := range list {
					if m.Seq == a.seq+1 {
						a.seq = m.Seq
					} else {
						a.took = append(a.took, m.Seq)
					}
				}
				a.replyTo = last.ID // 接下来说的都是回这一条
				a.doing = "看到你的新消息了"
				a.dirty = true
				return nil
			})
		}}
		select {
		case a.follow <- f:
		default:
		}
	})
}

// 只提供本群公开任务和运行状态，不把别人的命令、私聊或日志注入提示词。
func (c *Core) liveChats(chatID, except string) string {
	var rows []string
	for _, r := range c.runs {
		if r.ChatID != chatID || r.ID == except || r.TaskID != "" || r.Kind == model.AsideRun {
			continue
		}
		state := map[model.RunStatus]string{model.Running: "正在处理", model.Queued: "等待对话轮次", model.Held: "等用户放行"}[r.Status]
		if state != "" {
			rows = append(rows, fmt.Sprintf("%s：%s（对话中，未必单独建单）", c.botName(r.BotID), state))
		}
	}
	sort.Strings(rows)
	return strings.Join(rows, "\n")
}
func (c *Core) groupProgress(chatID, except string) string {
	rows := []string{}
	statuses := c.progressMap()
	if live := c.liveChats(chatID, except); live != "" {
		rows = append(rows, live)
	}
	for _, t := range c.tasks {
		if t.ChatID != chatID || statuses[t.ID] == model.Done {
			continue
		}
		row := fmt.Sprintf("#%d %s（%s）：%s %s", t.Num, t.Title, c.botName(t.Assignee), statuses[t.ID], clip(t.Note, 180))
		if t.Copy != nil && len(t.Changes) > 0 {
			row += "（改动在独立副本 " + t.Copy.Path + "，还没合进用户的目录）"
		}
		rows = append(rows, row)
	}
	sort.Strings(rows)
	return strings.Join(rows, "\n")
}

const stoppedNote = "已停止"

// stopped 是用户停掉、没有再开工的任务。
func stopped(t *model.Task) bool { return t.Status == model.Todo && t.Note == stoppedNote }

// 完成自己的部分不代表下游已交付。保留原状态，子任务验收后自动解除依赖。
func (c *Core) progressMap() map[string]model.TaskStatus {
	status := make(map[string]model.TaskStatus, len(c.tasks))
	children := map[string][]*model.Task{}
	for _, t := range c.tasks {
		if t.ParentID != "" {
			children[t.ParentID] = append(children[t.ParentID], t)
		}
	}
	var visit func(*model.Task) model.TaskStatus
	visit = func(t *model.Task) model.TaskStatus {
		if state, ok := status[t.ID]; ok {
			return state
		}
		status[t.ID] = t.Status
		if t.Status == model.Done {
			// 有一件等用户就算等用户；否则有在做的算在做；剩下的只是在排队。停掉的算已经结束。
			for _, child := range children[t.ID] {
				if child.ChatID != t.ChatID || stopped(child) {
					continue
				}
				switch visit(child) {
				case model.Done:
				case model.Doing:
					status[t.ID] = model.Doing
				case model.Todo:
					if status[t.ID] == model.Done {
						status[t.ID] = model.Todo
					}
				default:
					status[t.ID] = model.Waiting
					return model.Waiting
				}
			}
		}
		return status[t.ID]
	}
	for _, t := range c.tasks {
		visit(t)
	}
	return status
}

func wantsUpdates(text string) bool {
	for _, negative := range []string{"不用", "不必", "不要", "别再", "无需"} {
		if strings.Contains(text, negative) {
			return false
		}
	}
	for _, word := range []string{"告诉我", "通知我", "跟我说", "向我汇报", "同步给我", "提醒我", "盯着", "跟进一下", "跟踪进度", "有进展就说"} {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}
