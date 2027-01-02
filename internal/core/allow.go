package core

// 「总是允许」：用户同意过的范围，同一个项目里以后不再问。只有界面能加，bot 加不了。

import (
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/policy"
)

// Allow 是一条规则。
type Allow struct {
	policy.Need
	ID      string    `json:"id"`
	Dir     string    `json:"dir"` // 哪个工作目录里生效
	Created time.Time `json:"created"`
}

// asking 是一张还没回答的授权卡片要问的事。
type asking struct {
	dir   string
	needs []policy.Need
}

// granted 说要问的每一件是不是都同意过了。需要持有锁。
func (c *Core) granted(dir string, needs []policy.Need) bool {
	for _, n := range needs {
		if !slices.ContainsFunc(c.allowed(dir), func(a *Allow) bool { return a.Covers(n) }) {
			return false
		}
	}
	return len(needs) > 0
}

func (c *Core) allowed(dir string) []*Allow {
	var out []*Allow
	for _, a := range c.allows {
		if a.Dir == dir {
			out = append(out, a)
		}
	}
	return out
}

// place 是 bot 干活的项目。在独立副本里做时，算原来那个目录。
func (o *observer) place() string {
	o.c.mu.Lock()
	defer o.c.mu.Unlock()
	if b := o.c.bots[o.bot.ID]; b != nil {
		return b.Workdir
	}
	return o.bot.Workdir
}

// relax 把同意过的直接放行。
func (o *observer) relax(v policy.Verdict) policy.Verdict {
	if v.Action != policy.Ask || len(v.Asks) == 0 {
		return v
	}
	dir := o.place()
	o.c.mu.Lock()
	defer o.c.mu.Unlock()
	if o.c.granted(dir, v.Asks) {
		v.Action, v.Category = policy.Allow, ""
	}
	return v
}

// always 说这张卡片能不能选「总是允许」，能的话是什么范围。
func always(needs []policy.Need) string {
	var out []string
	for _, n := range needs {
		if n.Key == "" {
			return ""
		}
		if !slices.Contains(out, n.Text) {
			out = append(out, n.Text)
		}
	}
	return strings.Join(out, "、")
}

// AllowAlways 同意这一次，并且以后同一个项目里这个范围都不再问。
func (c *Core) AllowAlways(id string) error {
	err := c.do(func(b *batch) error {
		k := c.asks[id]
		if k == nil || c.pending[id] == nil {
			return errors.New("这张卡片已经处理过了")
		}
		if always(k.needs) == "" {
			return errors.New("这件事只能一次次同意")
		}
		for _, n := range k.needs {
			if c.granted(k.dir, []policy.Need{n}) {
				continue
			}
			a := &Allow{Need: n, ID: newID("p"), Dir: k.dir, Created: time.Now()}
			c.allows[a.ID] = a
			b.put("allow", a.ID, a)
		}
		return nil
	})
	if err != nil {
		return err
	}
	// 别的成员正等着同样的事，一起放行。
	c.mu.Lock()
	ids := []string{id}
	for other, k := range c.asks {
		if other != id && c.pending[other] != nil && c.granted(k.dir, k.needs) {
			ids = append(ids, other)
		}
	}
	c.mu.Unlock()
	for _, x := range ids {
		if e := c.AnswerCard(x, true, ""); e != nil && x == id {
			err = e
		}
	}
	return err
}

// RemoveAllow 收回一条，以后又会问。
func (c *Core) RemoveAllow(id string) error {
	return c.do(func(b *batch) error {
		if c.allows[id] == nil {
			return errors.New("这条已经收回了")
		}
		delete(c.allows, id)
		b.del("allow", id)
		return nil
	})
}

func (c *Core) allowList() []Allow {
	out := []Allow{}
	for _, a := range c.allows {
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Dir < out[j].Dir || out[i].Dir == out[j].Dir && out[i].Created.Before(out[j].Created)
	})
	return out
}
