package core

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/kirin233x/kkbots/internal/model"
)

// 不根据关键词猜测任务相同。仅复用同会话、执行者、标题和要求都一致的未结束任务。
func (c *Core) duplicate(chat, assignee, title, detail string) *model.Task {
	for _, t := range c.tasks {
		if t.ChatID != chat || t.Assignee != assignee || t.Status == model.Done || t.Note == stoppedNote {
			continue
		}
		if sameTitle(t.Title, title) && t.Detail == strings.TrimSpace(detail) {
			return t
		}
		for _, old := range t.Merged {
			if sameTitle(old.Title, title) && old.Detail == strings.TrimSpace(detail) {
				return t
			}
		}
	}
	return nil
}

// 来源归档到保留单，不重发消息，也不要求用户再做一次确认。
func (c *Core) mergeTask(b *batch, source, target string) error {
	src, dst := c.tasks[source], c.tasks[target]
	if src == nil || dst == nil || src == dst {
		return errors.New("请选择两条不同的现有任务")
	}
	if src.ChatID != dst.ChatID || src.Assignee != dst.Assignee {
		return errors.New("只能合并同一会话中同一成员的任务")
	}
	if src.Copy != nil || dst.Copy != nil {
		return errors.New("在独立副本里做的任务不能合并")
	}
	if src.ParentID != dst.ParentID {
		return errors.New("不同层级或不同父任务不能合并")
	}
	for _, child := range c.tasks {
		if child.ParentID == source {
			return errors.New("有子任务，请保留这条作为主任务")
		}
	}
	for _, r := range c.runs {
		if r.TaskID == source && (r.Status == model.Running || r.Status == model.Held) {
			return errors.New("请先等待来源任务结束或停止它")
		}
	}
	for _, card := range c.cards {
		if (card.TaskID == source || card.TaskID == target) && card.Kind != model.Review {
			return errors.New("请先处理任务里的授权、问题或错误")
		}
	}
	review := src.Status == model.InCheck || src.Changed && src.Status != model.Done
	if review && c.hasLiveRun(target) {
		return errors.New("请等主任务结束后再合并验收")
	}
	if src.Status == model.Doing {
		return errors.New("来源任务仍在执行")
	}
	for _, r := range c.runs {
		if r.TaskID == source && r.Status == model.Queued {
			r.Status = model.Stopped
			b.put("run", r.ID, r)
		}
	}
	old := *src
	old.Merged = nil
	for _, card := range c.cardList() {
		if card.TaskID == source {
			if old.LastRun == "" {
				old.LastRun = card.RunID
			}
			c.closeCard(b, card.ID, "merged", fmt.Sprintf("#%d", dst.Num))
		}
	}
	dst.Merged = append(append(dst.Merged, old), src.Merged...)
	dst.Updated = time.Now()
	dst.Changed = dst.Changed || src.Changed
	dst.Changes = append(dst.Changes, src.Changes...)
	if review {
		c.setStatus(b, dst, model.InCheck)
		if dst.LastRun == "" {
			dst.LastRun = old.LastRun
		}
		c.reviewCard(b, &model.Run{ID: dst.LastRun, ChatID: dst.ChatID, RootID: dst.RootID}, dst)
	}
	b.put("task", target, dst)
	delete(c.tasks, source)
	b.del("task", source)
	return nil
}

// 只规整空白与句尾标点，保留版本、路径、数字和否定词。
func sameTitle(a, b string) bool {
	clean := func(s string) string { return strings.TrimRight(strings.Join(strings.Fields(s), " "), "。！") }
	return clean(a) != "" && clean(a) == clean(b)
}

// 老版本可能在成员直接执行期间，因主管被要求跟进，又派了一份同样的工作。
// 要求执行区间重叠、主管收到明确跟进指令，且双方指向相同的对象。
func (c *Core) trackedTask(src *model.Task, run *model.Run) *model.Task {
	chat := c.chats[src.ChatID]
	if chat == nil || chat.Kind != model.Group || run == nil || run.Started.IsZero() || chat.Leader == src.Assignee {
		return nil
	}
	var found *model.Task
	for _, dst := range c.tasks {
		if dst.Auto || dst.ChatID != src.ChatID || dst.Creator != chat.Leader || dst.Assignee != src.Assignee || dst.ParentID != src.ParentID || dst.Created.Before(run.Started) || dst.Created.After(src.Created) {
			continue
		}
		m, err := c.st.Message(dst.RootID)
		if err != nil || m.Sender != model.UserID || m.ChatID != src.ChatID || !wantsUpdates(m.Text) {
			continue
		}
		if !sameTitle(src.Title, dst.Title) && !sharedSubject(src.Title, dst.Title) {
			continue
		}
		if found != nil {
			return nil
		}
		found = dst
	}
	return found
}

func sharedSubject(a, b string) bool {
	for _, pair := range [][2]string{{"《", "》"}, {"「", "」"}, {"“", "”"}} {
		_, rest, ok := strings.Cut(b, pair[0])
		if !ok {
			continue
		}
		name, _, ok := strings.Cut(rest, pair[1])
		if !ok || len([]rune(name)) < 2 {
			continue
		}
		for _, token := range strings.FieldsFunc(a, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }) {
			if token == name {
				return true
			}
		}
	}
	return false
}

// 恢复时修复老版本的重复记录。独立完成的历史任务仅凭同名不会合并。
func (c *Core) reconcileTasks(b *batch) {
	var list []*model.Task
	for _, t := range c.tasks {
		list = append(list, t)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Num < list[j].Num })
	for i, src := range list {
		if src.Auto {
			run := c.runs[src.LastRun]
			if run == nil {
				for _, r := range c.runs {
					if r.ChatID == src.ChatID && r.BotID == src.Assignee && r.RootID == src.RootID && r.Kind == model.ChatRun && r.Changed && (run == nil || r.Ended.After(run.Ended)) {
						run = r
					}
				}
			}
			if dst := c.trackedTask(src, run); dst != nil && dst.Status == src.Status && (src.Status == model.Done || src.Status == model.InCheck) {
				src.LastRun = run.ID
				if c.mergeTask(b, src.ID, dst.ID) == nil {
					continue
				}
			}
		}
		if src.Status == model.Done || src.Note == stoppedNote {
			continue
		}
		for _, dst := range list[:i] {
			if dst.Status == model.Done || dst.Note == stoppedNote || dst.ChatID != src.ChatID || dst.Assignee != src.Assignee || dst.ParentID != src.ParentID || dst.Detail != src.Detail || !sameTitle(dst.Title, src.Title) {
				continue
			}
			if c.mergeTask(b, src.ID, dst.ID) == nil {
				break
			}
		}
	}
}
