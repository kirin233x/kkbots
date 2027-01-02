package core

// 定时任务：到点建一个任务交给指定的成员，后面和普通任务一样。

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
)

const (
	// 电脑睡着或应用没开时错过的，这么久以内还补一次。
	catchUp = 12 * time.Hour
	// 每个定时任务只留最近几次做完的记录。
	routineKeep = 5
	routineBy   = "定时"
)

var weekdays = []string{"日", "一", "二", "三", "四", "五", "六"}

func (c *Core) now() time.Time {
	if c.opt.Now != nil {
		return c.opt.Now()
	}
	return time.Now()
}

// nextTime 算出 after 之后的下一次。不会再有了就返回零值。
func nextTime(r *model.Routine, after time.Time) time.Time {
	if r.Every > 0 {
		step := time.Duration(r.Every) * time.Hour
		next := r.Next
		if next.IsZero() {
			next = after
		}
		if !next.After(after) {
			next = next.Add((after.Sub(next)/step + 1) * step)
		}
		return next
	}
	clock, err := time.Parse("15:04", r.Time)
	if err != nil {
		return time.Time{}
	}
	at := func(d time.Time) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), clock.Hour(), clock.Minute(), 0, 0, after.Location())
	}
	if r.Date != "" {
		d, err := time.ParseInLocation("2006-01-02", r.Date, after.Location())
		if t := at(d); err == nil && t.After(after) {
			return t
		}
		return time.Time{}
	}
	for i := range 8 {
		t := at(after.AddDate(0, 0, i))
		if t.After(after) && (len(r.Days) == 0 || slices.Contains(r.Days, int(t.Weekday()))) {
			return t
		}
	}
	return time.Time{}
}

// whenText 用人话说什么时候做。
func whenText(r *model.Routine) string {
	switch {
	case r.Every > 0:
		return fmt.Sprintf("每 %d 小时", r.Every)
	case r.Date != "":
		d, _ := time.Parse("2006-01-02", r.Date)
		return fmt.Sprintf("%d月%d日 %s，只做一次", d.Month(), d.Day(), r.Time)
	case len(r.Days) == 0 || len(r.Days) == 7:
		return "每天 " + r.Time
	case slices.Equal(r.Days, []int{1, 2, 3, 4, 5}):
		return "工作日 " + r.Time
	}
	var names []string
	for _, d := range r.Days {
		names = append(names, "周"+weekdays[d])
	}
	return strings.Join(names, "、") + " " + r.Time
}

// check 整理并检查用户或 bot 填的内容。需要持有锁。
func (c *Core) checkRoutine(r *model.Routine) error {
	r.Title, r.Detail = clip(strings.TrimSpace(r.Title), 80), strings.TrimSpace(r.Detail)
	chat := c.chats[r.ChatID]
	switch {
	case chat == nil:
		return errors.New("这个会话不存在了")
	case r.Title == "":
		return errors.New("写一下到点要做什么")
	case !slices.Contains(chat.Members, r.BotID) || c.bots[r.BotID] == nil:
		return errors.New("请从成员里选一个执行者")
	}
	if r.Every != 0 {
		if r.Every < 1 || r.Every > 24*7 {
			return errors.New("间隔要在 1 小时到 7 天之间")
		}
		r.Time, r.Date, r.Days = "", "", nil
		return nil
	}
	t, err := time.Parse("15:04", strings.TrimSpace(r.Time))
	if err != nil {
		return errors.New("时间要写成 09:00 这样")
	}
	r.Time = t.Format("15:04")
	if r.Date != "" {
		if _, err := time.Parse("2006-01-02", r.Date); err != nil {
			return errors.New("日期要写成 2027-01-31 这样")
		}
		r.Days = nil
		if nextTime(r, c.now()).IsZero() {
			return errors.New("这个时间已经过去了")
		}
		return nil
	}
	slices.Sort(r.Days)
	r.Days = slices.Compact(r.Days)
	for _, d := range r.Days {
		if d < 0 || d > 6 {
			return errors.New("星期几要在 0（周日）到 6 之间")
		}
	}
	return nil
}

// SaveRoutine 新建或修改定时任务。ID 空着表示新建。
func (c *Core) SaveRoutine(in model.Routine) (string, error) {
	err := c.do(func(b *batch) error {
		r := in
		if in.ID != "" {
			old := c.routines[in.ID]
			if old == nil {
				return errors.New("这个定时任务不存在了")
			}
			r.ChatID, r.Created, r.Last, r.LastTask = old.ChatID, old.Created, old.Last, old.LastTask
		} else {
			r.ID, r.Created = newID("s"), time.Now()
			r.Last, r.LastTask = time.Time{}, ""
		}
		if err := c.checkRoutine(&r); err != nil {
			return err
		}
		r.On, r.Next = true, time.Time{}
		r.Next = nextTime(&r, c.now())
		in.ID = r.ID
		c.routines[r.ID] = &r
		b.put("routine", r.ID, &r)
		return nil
	})
	return in.ID, err
}

func (c *Core) routine(id string, fn func(*batch, *model.Routine) error) error {
	return c.do(func(b *batch) error {
		r := c.routines[id]
		if r == nil {
			return errors.New("这个定时任务不存在了")
		}
		return fn(b, r)
	})
}

// SwitchRoutine 暂停或恢复。
func (c *Core) SwitchRoutine(id string, on bool) error {
	return c.routine(id, func(b *batch, r *model.Routine) error {
		next := time.Time{}
		if on {
			cp := *r
			cp.Next = time.Time{}
			if next = nextTime(&cp, c.now()); next.IsZero() {
				return errors.New("这个时间已经过去了，改一下时间")
			}
		}
		r.On, r.Next = on, next
		b.put("routine", r.ID, r)
		return nil
	})
}

// DeleteRoutine 删除定时任务，已经建出来的任务保留。
func (c *Core) DeleteRoutine(id string) error {
	return c.routine(id, func(b *batch, r *model.Routine) error {
		delete(c.routines, id)
		b.del("routine", id)
		return nil
	})
}

// RunRoutine 现在就做一次，不影响下次的时间。
func (c *Core) RunRoutine(id string) error {
	return c.routine(id, func(b *batch, r *model.Routine) error {
		if why := c.fire(b, r); why != "" {
			return errors.New(why)
		}
		return nil
	})
}

// due 处理到点的。建任务和算下次时间在同一个事务里，中途退出也不会做两遍。
func (c *Core) due() {
	now := c.now()
	c.mu.Lock()
	ready := false
	for _, r := range c.routines {
		ready = ready || r.On && !r.Next.IsZero() && !r.Next.After(now)
	}
	c.mu.Unlock()
	if !ready {
		return
	}
	_ = c.do(func(b *batch) error {
		for _, r := range c.routines {
			if !r.On || r.Next.IsZero() || r.Next.After(now) {
				continue
			}
			// 睡了几天再打开，只看最近该做的那一次，不是几天前的那次。
			next := nextTime(r, now)
			slot := r.Next
			if r.Every > 0 {
				slot = next.Add(-time.Duration(r.Every) * time.Hour)
			} else {
				for s := nextTime(r, slot); !s.IsZero() && !s.After(now); s = nextTime(r, s) {
					slot = s
				}
			}
			late := now.Sub(slot)
			if late <= catchUp {
				if why := c.fire(b, r); why != "" {
					c.notice(b, r.ChatID, fmt.Sprintf("定时「%s」这次没做：%s", r.Title, why))
				}
			} else if r.Date != "" {
				c.notice(b, r.ChatID, fmt.Sprintf("定时「%s」错过了：到点时应用没开着", r.Title))
			}
			r.Next = next
			r.On = !r.Next.IsZero()
			b.put("routine", r.ID, r)
		}
		return nil
	})
}

// fire 建一个任务。返回没做成的原因。
func (c *Core) fire(b *batch, r *model.Routine) string {
	chat, bot := c.chats[r.ChatID], c.bots[r.BotID]
	if chat == nil || bot == nil || !slices.Contains(chat.Members, r.BotID) {
		return "执行者已经不在这里了，改一下交给谁"
	}
	last := c.tasks[r.LastTask]
	if last != nil && last.Status != model.Done && !stopped(last) {
		return fmt.Sprintf("上一次的 #%d 还没处理完", last.Num)
	}
	detail := r.Detail
	if last != nil && last.Result != "" && !last.Dropped {
		detail += "\n\n上一次（" + r.Last.Format("1月2日 15:04") + "）的结果，供对比：\n" + clip(last.Result, 1500)
	}
	root := newID("u")
	t := c.newTask(b, r.ChatID, r.Title, strings.TrimSpace(detail), r.BotID, model.UserID, root)
	t.Routine = r.ID
	c.root(b, root, r.ChatID)
	c.dispatched(b, routineBy, t, bot.Name)
	c.enqueue(b, &model.Run{BotID: r.BotID, ChatID: r.ChatID, TaskID: t.ID, RootID: root, Kind: model.TaskRun,
		Note: "这是定时任务，用户现在不一定在。能自己定的就定下来，结果写完整，让他回来一眼能看懂。"})
	r.Last, r.LastTask = c.now(), t.ID
	b.put("routine", r.ID, r)
	// 每天一条，久了会把任务列表堆满。
	var old []*model.Task
	for _, x := range c.tasks {
		if x.Routine == r.ID && x.Status == model.Done {
			old = append(old, x)
		}
	}
	slices.SortFunc(old, func(a, b *model.Task) int { return b.Num - a.Num })
	for i, x := range old {
		if i >= routineKeep {
			c.deleteTask(b, x)
		}
	}
	return ""
}

// parseDays 认 bot 写的星期。
func parseDays(s string) ([]int, error) {
	switch s = strings.TrimSpace(s); s {
	case "", "每天", "daily", "*":
		return nil, nil
	case "工作日", "weekdays":
		return []int{1, 2, 3, 4, 5}, nil
	case "周末", "weekend":
		return []int{0, 6}, nil
	}
	var out []int
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(",，、 ", r) }) {
		p = strings.TrimPrefix(strings.TrimPrefix(p, "周"), "星期")
		d := slices.Index(weekdays, p)
		if p == "天" || p == "7" {
			d = 0
		}
		if n, err := strconv.Atoi(p); d < 0 && err == nil {
			d = n
		}
		if d < 0 || d > 6 {
			return nil, fmt.Errorf("看不懂 days：%s。写成「每天」「工作日」或「1,3,5」", s)
		}
		out = append(out, d)
	}
	return out, nil
}

// wanted 说这一轮是用户直接叫的，又没要求每件都点头：他要的事直接办。需要持有锁。
func (c *Core) wanted(r *model.Run) bool {
	return !c.settings.Careful && r.Trigger != "" && r.Trigger == r.RootID
}

// proposeRoutine 让 bot 提议一个定时任务，用户点头才生效。
func (c *Core) proposeRoutine(b *batch, run *model.Run, chat *model.Chat, bot *model.Bot, in toolArgs) (string, error) {
	days, err := parseDays(in.Days)
	if err != nil {
		return "", err
	}
	r := &model.Routine{ChatID: chat.ID, BotID: bot.ID, Title: in.Title, Detail: in.Detail, Time: in.Time, Days: days, Date: in.Date, Every: in.EveryHours}
	if in.Assignee != "" {
		if r.BotID, err = c.member(chat, in.Assignee); err != nil {
			return "", err
		}
	}
	if err := c.checkRoutine(r); err != nil {
		return "", err
	}
	m := c.message(chat.ID, bot.ID, model.Schedule, "")
	m.RunID, m.RootID = run.ID, run.RootID
	m.Card = &model.Card{Title: r.Title, Detail: whenText(r) + "，交给" + c.botName(r.BotID), Routine: r}
	if c.wanted(run) { // 用户自己要的，不用再点一次
		r.ID, r.Created, r.On = newID("s"), time.Now(), true
		r.Next = nextTime(r, c.now())
		c.routines[r.ID] = r
		b.put("routine", r.ID, r)
		m.Card.Status, m.Card.Title = model.CardYes, r.Title+"，"+m.Card.Detail
		b.add = append(b.add, m)
		return "定好了，" + m.Card.Detail + "。现在不用做这件事", nil
	}
	c.addCard(b, m, "decide")
	return "已提议，用户同意后才会生效。现在不用做这件事", nil
}

// chatRoutines 是一个会话里的定时任务，给 bot 看。
func (c *Core) chatRoutines(chat string) []*model.Routine {
	var out []*model.Routine
	for _, r := range c.routines {
		if r.ChatID == chat {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b *model.Routine) int { return a.Created.Compare(b.Created) })
	return out
}
