package core

// 改动看得见、退得回：任务的独立副本、动手前的留底、合并和退回。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/change"
	"github.com/kirin233x/kkbots/internal/model"
)

// 留底不能让人等太久。目录太大时放弃，这次就看不到改了哪些文件。
const snapLimit = 30 * time.Second

func (c *Core) shadows() string { return filepath.Join(c.opt.DataDir, "snapshots") }

// isolated 判断这个任务是不是在独立副本里做。只看文件，不运行程序。
func (c *Core) isolated(bot *model.Bot, t *model.Task) bool {
	if t == nil || t.InPlace {
		return false
	}
	return t.Copy != nil || !c.settings.NoCopy && change.InRepo(bot.Workdir)
}

// copyRoot 是任务的副本放哪。同一个任务每次都一样，会话才接得上。
func (c *Core) copyRoot(t *model.Task) string {
	if t.Copy != nil {
		return t.Copy.Path
	}
	return filepath.Join(c.opt.Copies, fmt.Sprintf("%d-%s", t.Num, t.ID))
}

// prepare 保证副本在，返回在里面干活的目录。
func (c *Core) prepare(ctx context.Context, a *active, bot model.Bot) (string, error) {
	c.mu.Lock()
	t := c.tasks[a.taskID]
	if t == nil {
		c.mu.Unlock()
		return "", errors.New("任务已经不在了")
	}
	old, path := t.Copy, c.copyRoot(t)
	on, layers := c.pile(t)
	c.mu.Unlock()
	if old != nil {
		if _, err := os.Stat(old.Path); err == nil {
			a.dir, a.origin = filepath.Join(old.Path, old.Sub), old.Dir
			return a.dir, nil
		}
	}
	space, sub, ok := change.Repo(ctx, bot.Workdir)
	if !ok {
		return "", errors.New("还没有提交过，建不了副本")
	}
	base, used, err := space.Copy(ctx, path, layers)
	if err != nil {
		return "", err
	}
	next := &model.Copy{Path: path, Dir: space.Dir, Sub: sub, Base: base}
	for _, i := range used {
		next.On = append(next.On, on[i])
	}
	if err := space.Keep(ctx, t.ID, base); err != nil {
		return "", err
	}
	a.dir, a.origin = filepath.Join(path, sub), space.Dir
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return "", err
	}
	return a.dir, c.do(func(b *batch) error {
		t := c.tasks[a.taskID]
		if t == nil {
			return errors.New("任务已经不在了")
		}
		t.Copy, t.Changes = next, nil
		b.put("task", t.ID, t)
		return nil
	})
}

// pile 是同一个会话里已经做完、还没验收的改动。后面的任务要接着它们做，不然「开发改完、助理来检查」就接不上。
func (c *Core) pile(t *model.Task) (ids []string, layers []change.Layer) {
	var list []*model.Task
	for _, x := range c.tasks {
		if x.ID != t.ID && x.ChatID == t.ChatID && x.Copy != nil && len(x.Changes) > 0 && (x.Status == model.InCheck || x.ID == t.ParentID) {
			list = append(list, x)
		}
	}
	slices.SortFunc(list, func(a, b *model.Task) int { return a.Num - b.Num })
	for _, x := range list {
		ids = append(ids, x.ID)
		layers = append(layers, change.Layer{From: x.Copy.Base, To: x.Changes[0].After})
	}
	return ids, layers
}

// fallback 在建不了副本时把这次叫醒放回队里，改成直接在原目录做。
func (c *Core) fallback(a *active, why error) {
	c.log(a.runID, "没能建独立副本，直接在原目录做："+why.Error())
	_ = c.do(func(b *batch) error {
		delete(c.active, a.runID)
		r, t := c.runs[a.runID], c.tasks[a.taskID]
		if r == nil || t == nil {
			return nil
		}
		t.InPlace, t.Copy = true, nil
		c.setStatus(b, t, model.Todo)
		r.Status, r.Started = model.Queued, time.Time{}
		b.put("run", r.ID, r)
		return nil
	})
}

// remember 在这一轮第一次动手之前留底。副本开工时已经留过。
func (c *Core) remember(a *active) {
	a.snap.Lock()
	defer a.snap.Unlock()
	if a.origin != "" || len(a.before) > 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), snapLimit)
	defer cancel()
	var out []model.Change
	for _, dir := range change.Roots(a.dir) {
		s, err := change.Shadow(ctx, c.shadows(), dir)
		if err == nil {
			var id string
			if id, err = s.Snapshot(ctx); err == nil {
				out = append(out, model.Change{Dir: dir, Base: id})
				continue
			}
		}
		c.log(a.runID, "没能给 "+dir+" 留底，这里的改动看不到清单，也退不回来："+err.Error())
	}
	if len(out) == 0 {
		out = []model.Change{{}} // 记下试过了，不用每次动手都再等一遍
	}
	_ = c.do(func(b *batch) error {
		a.before = out
		for _, x := range c.active {
			if x != a && x.origin == "" && len(x.before) > 0 && overlap(x.dir, a.dir) {
				x.mixed, a.mixed = true, true
			}
		}
		if r := c.runs[a.runID]; r != nil {
			r.Before = out
			b.put("run", r.ID, r)
		}
		return nil
	})
}

// compare 在一轮结束后看改了什么。
func (c *Core) compare(a *active) {
	ctx, cancel := context.WithTimeout(context.Background(), snapLimit)
	defer cancel()
	c.mu.Lock()
	var copied *model.Copy
	if t := c.tasks[a.taskID]; t != nil && t.Copy != nil {
		cp := *t.Copy
		copied = &cp
	}
	before, mixed := a.before, a.mixed
	c.mu.Unlock()
	var out []model.Change
	add := func(s *change.Space, x model.Change, after string) {
		files, more, err := s.Files(ctx, x.Base, after)
		if err != nil {
			c.log(a.runID, "没能算出改了什么："+err.Error())
			return
		}
		if len(files) > 0 {
			x.After, x.Files, x.More, x.Mixed = after, files, more, mixed
			out = append(out, x)
		}
	}
	if copied != nil && a.origin != "" {
		s := change.Copied(copied.Path)
		after, err := s.Snapshot(ctx)
		if err == nil {
			err = s.Keep(ctx, a.taskID, copied.Base, after)
		}
		if err != nil {
			c.log(a.runID, "没能算出改了什么："+err.Error())
			return
		}
		add(s, model.Change{Dir: copied.Dir, Base: copied.Base}, after)
	} else {
		for _, x := range before {
			if x.Dir == "" {
				continue
			}
			s, err := change.Shadow(ctx, c.shadows(), x.Dir)
			if err != nil {
				continue
			}
			if after, err := s.Snapshot(ctx); err == nil {
				add(s, model.Change{Dir: x.Dir, Base: x.Base}, after)
			} else {
				c.log(a.runID, "没能算出改了什么："+err.Error())
			}
		}
	}
	c.mu.Lock()
	a.changes, a.compared = out, true
	c.mu.Unlock()
}

// record 把一轮的改动记到任务上。副本里的改动总是从开工算起，直接改的一轮记一段。
func (c *Core) record(t *model.Task, list []model.Change) {
	if t.Copy != nil {
		t.Changes = list
		return
	}
	for _, x := range list {
		// 出错后重试，还是从同一个样子算起，换掉上次那段。
		i := slices.IndexFunc(t.Changes, func(y model.Change) bool { return y.Dir == x.Dir && y.Base == x.Base })
		if i >= 0 {
			t.Changes[i] = x
		} else {
			t.Changes = append(t.Changes, x)
		}
	}
}

// space 返回能操作某段改动的地方。
func (c *Core) space(ctx context.Context, t *model.Task, x model.Change) (*change.Space, error) {
	if t.Copy != nil {
		return change.Copied(t.Copy.Dir), nil
	}
	return change.Shadow(ctx, c.shadows(), x.Dir)
}

// Patch 是一个文件的差异，点开才算。
type Patch struct {
	Text string `json:"text"`
}

// Diff 返回任务里第 index 段改动中某个文件的差异。
func (c *Core) Diff(id string, index int, path string) (Patch, error) {
	c.mu.Lock()
	t := c.tasks[id]
	if t == nil || index < 0 || index >= len(t.Changes) {
		c.mu.Unlock()
		return Patch{}, errors.New("这段改动已经不在了")
	}
	cp, x := *t, t.Changes[index]
	c.mu.Unlock()
	if x.After == "" {
		return Patch{}, errors.New("这个任务已经处理完，只留了文件清单")
	}
	for _, f := range x.Files {
		if f.Path == path {
			ctx, cancel := context.WithTimeout(context.Background(), snapLimit)
			defer cancel()
			s, err := c.space(ctx, &cp, x)
			if err != nil {
				return Patch{}, err
			}
			text, err := s.Diff(ctx, x.Base, x.After, f)
			return Patch{Text: text}, err
		}
	}
	return Patch{}, errors.New("没有这个文件")
}

// claim 占住任务，期间不能再动它。
func (c *Core) claim(id string, ok func(*model.Task) error) (model.Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.tasks[id]
	if t == nil {
		return model.Task{}, errors.New("这个任务不存在了")
	}
	if c.merging[id] {
		return model.Task{}, errors.New("正在处理这个任务的改动，稍等一下")
	}
	if t.Status == model.Doing || c.hasLiveRun(id) {
		return model.Task{}, errors.New("任务还在进行，先停止")
	}
	if err := ok(t); err != nil {
		return model.Task{}, err
	}
	c.merging[id] = true
	s := c.snapshot()
	c.emit(Event{Type: "state", State: &s})
	return *t, nil
}

func (c *Core) release(id string) {
	delete(c.merging, id)
	s := c.snapshot()
	c.emit(Event{Type: "state", State: &s})
}

// accept 通过任务。副本里的改动先合进用户的目录，合不进去就不算通过。
func (c *Core) accept(id string) error { return c.acceptAs(id, false) }

// acceptAs 把改动合进用户的目录。trusted 表示用户事先放了手，要留好退路。
func (c *Core) acceptAs(id string, trusted bool) error {
	t, err := c.claim(id, func(*model.Task) error { return nil })
	if err != nil {
		return err
	}
	var conflicts []string
	var base string
	kept := slices.Clone(t.Changes)
	if t.Copy != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		s := change.Copied(t.Copy.Dir)
		// 以副本现在的样子为准：用户可能自己进去改过。
		var after string
		var mine *change.Space
		var was string
		if trusted {
			mine, was, err = c.shadowed(ctx, t.Copy.Dir)
		}
		if err == nil {
			after, err = change.Copied(t.Copy.Path).Snapshot(ctx)
		}
		if err == nil {
			conflicts, err = s.Apply(ctx, t.Copy.Base, after)
		}
		if trusted && err == nil && len(conflicts) == 0 {
			kept = nil
			if _, now, e := c.shadowed(ctx, t.Copy.Dir); e == nil {
				if files, more, e := mine.Files(ctx, was, now); e == nil && len(files) > 0 {
					kept = []model.Change{{Dir: t.Copy.Dir, Base: was, After: now, Files: files, More: more}}
				}
			}
		}
		if err == nil && len(conflicts) > 0 {
			if on := c.waitsFor(t); on != "" {
				err = fmt.Errorf("它是接着 %s 的改动做的，先处理 %s", on, on)
			} else if base, err = s.Rebase(ctx, t.Copy.Path, t.Copy.Base); err == nil {
				err = s.Keep(ctx, t.ID, base)
			}
		}
		if err != nil {
			err = fmt.Errorf("没能合进 %s：%w", t.Copy.Dir, err)
		}
	}
	return c.do(func(b *batch) error {
		defer c.release(id)
		if err != nil {
			return err
		}
		t := c.tasks[id]
		if t == nil {
			return errors.New("这个任务不存在了")
		}
		if len(conflicts) == 0 {
			c.approve(b, t)
			if trusted {
				c.landed(b, t, kept)
			}
			return nil
		}
		if c.bots[t.Assignee] == nil {
			return errors.New("和你后来的改动撞上了，执行者又已经删除，只能手动处理：" + t.Copy.Path)
		}
		list := strings.Join(conflicts, "、")
		for _, card := range c.cardList() {
			if card.TaskID == id {
				c.closeCard(b, card.ID, model.CardNo, "和后来的改动撞上了，先合好："+clip(list, 200))
			}
		}
		t.Copy.Base, t.Changes = base, nil
		delete(c.merging, id)
		c.restart(b, t, "用户通过了，但这些文件在你开工之后又被改过，合不进去："+list+
			"。副本已经换成用户现在的样子，撞上的地方留了 <<<<<<< 标记。两边的意思都保留，把标记清掉，别的不要动，做完说一声怎么合的。")
		t.Note = "和后来的改动撞上了，正在合：" + clip(list, 200)
		return nil
	})
}

// waitsFor 返回这个任务接着做的、还没验收的那些任务。
func (c *Core) waitsFor(t model.Task) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, id := range t.Copy.On {
		if x := c.tasks[id]; x != nil && x.Status != model.Done && len(x.Changes) > 0 {
			out = append(out, fmt.Sprintf("#%d", x.Num))
		}
	}
	return strings.Join(out, "、")
}

// names 把任务 id 换成给人看的编号。
func (c *Core) names(ids []string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, id := range ids {
		if x := c.tasks[id]; x != nil {
			out = append(out, fmt.Sprintf("#%d「%s」", x.Num, x.Title))
		}
	}
	return strings.Join(out, "、")
}

// DiscardTask 不要这次的改动：副本直接丢掉，直接改的退回原样。
func (c *Core) DiscardTask(id string) error {
	t, err := c.claim(id, func(t *model.Task) error {
		if t.Status == model.Done && (!t.Trusted || t.Dropped) {
			return errors.New("已经通过的任务不能再退回")
		}
		if len(t.Changes) == 0 {
			return errors.New("没有能退回的改动")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if t.Copy == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		left := slices.Clone(t.Changes)
		for len(left) > 0 && err == nil { // 后改的先退
			x := left[len(left)-1]
			var s *change.Space
			if s, err = change.Shadow(ctx, c.shadows(), x.Dir); err != nil {
				break
			}
			var conflicts []string
			if conflicts, err = s.Apply(ctx, x.After, x.Base); err == nil && len(conflicts) > 0 {
				err = fmt.Errorf("这些文件后来又改过，没法自动退回：%s", strings.Join(conflicts, "、"))
			}
			if err == nil {
				left = left[:len(left)-1]
			}
		}
		if err != nil && len(left) < len(t.Changes) { // 退了一部分，剩下的要记准
			_ = c.do(func(b *batch) error {
				if t := c.tasks[id]; t != nil {
					t.Changes = left
					b.put("task", id, t)
				}
				return nil
			})
		}
	}
	return c.do(func(b *batch) error {
		defer c.release(id)
		if err != nil {
			return err
		}
		t := c.tasks[id]
		if t == nil {
			return errors.New("这个任务不存在了")
		}
		for _, card := range c.cardList() {
			if card.TaskID == id {
				c.closeCard(b, card.ID, model.CardDropped, "")
			}
		}
		c.setStatus(b, t, model.Done)
		t.Note, t.Result = "没有采用，改动已经退回", ""
		t.Dropped = true
		b.put("task", t.ID, t)
		c.discardCopy(b, t)
		c.notice(b, t.ChatID, fmt.Sprintf("%s 没有采用 #%d「%s」，改动已经退回", c.settings.UserName, t.Num, t.Title))
		c.report(b, t)
		if parent := c.tasks[t.ParentID]; parent != nil {
			c.report(b, parent)
		}
		return nil
	})
}

// discardCopy 删掉副本，任务上只留文件清单。
func (c *Core) discardCopy(b *batch, t *model.Task) {
	for i := range t.Changes {
		t.Changes[i].Base, t.Changes[i].After = "", ""
	}
	if t.Copy == nil {
		return
	}
	old := *t.Copy
	t.Copy = nil
	b.put("task", t.ID, t)
	c.removeCopy(b, t.ID, old)
}

func (c *Core) removeCopy(b *batch, id string, old model.Copy) {
	c.wg.Add(1)
	b.after = append(b.after, func() {
		go func() {
			defer c.wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			s := change.Copied(old.Dir)
			s.Remove(ctx, old.Path)
			s.Drop(ctx, id)
		}()
	})
}

// sweep 清掉没有任务认领的副本和留底。应用中途退出时会剩下。
func (c *Core) sweep() {
	c.mu.Lock()
	keep := map[string]bool{}
	for _, t := range c.tasks {
		if t.Copy != nil {
			keep[filepath.Base(t.Copy.Path)] = true
		}
		for _, x := range t.Changes {
			if x.After != "" && t.Copy == nil {
				keep[change.Key(x.Dir)] = true
			}
		}
	}
	for _, r := range c.runs {
		if r.Status == model.Queued || r.Status == model.Held || r.Status == model.Running || len(r.Changes) > 0 {
			for _, x := range r.Before {
				keep[change.Key(x.Dir)] = true
			}
		}
		if t := c.tasks[r.TaskID]; t != nil && r.Status == model.Running { // 正在建的副本还没记到任务上
			keep[fmt.Sprintf("%d-%s", t.Num, t.ID)] = true
		}
	}
	c.mu.Unlock()
	for _, dir := range []string{c.opt.Copies, c.shadows()} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !keep[e.Name()] {
				if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
					log.Printf("清理 %s 失败: %v", e.Name(), err)
				}
			}
		}
	}
}
