package core

// 额度、用量和多账号。登录信息由各家命令行自己保存，应用只知道账号叫什么、放在哪个目录。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/model"
)

const usageKeep = 30 // 每天的用量留多少天

// usage 是一个 bot 一天用掉的量。
type usage struct {
	ID    string         `json:"id"`
	Day   string         `json:"day"`
	BotID string         `json:"botId"`
	Runs  int            `json:"runs"`
	Used  backend.Tokens `json:"used"`
}

// Usage 是给界面看的用量。
type Usage struct {
	BotID string         `json:"botId"`
	Today backend.Tokens `json:"today"`
	Week  backend.Tokens `json:"week"`
}

// quotaKey 里带上账号，换账号后不会看到上一个的。
func (c *Core) quotaKey(id string) string { return id + "/" + c.settings.Accounts[id] }

// envFor 是一个后端干活时的环境变量，里面已经选好账号。需要持有锁。
func (c *Core) envFor(id string) []string {
	return c.accountEnv(id, c.settings.Accounts[id])
}

func (c *Core) accountEnv(id, account string) []string {
	env := slices.Clone(c.opt.BaseEnv)
	a, ok := c.opt.Backends[id].(backend.Accounts)
	if !ok || account == "" || c.accounts[account] == nil {
		return env
	}
	out, err := a.UseAccount(env, c.accountDir(account))
	if err != nil {
		return env
	}
	return out
}

func (c *Core) accountDir(id string) string { return filepath.Join(c.opt.DataDir, "accounts", id) }

// Quota 查一个后端现在的额度。fresh 表示不用刚查过的。
func (c *Core) Quota(id string, fresh bool) (backend.Quota, error) {
	c.mu.Lock()
	m, ok := c.opt.Backends[id].(backend.Metered)
	key, binary, old := c.quotaKey(id), c.settings.Paths[id], c.quotas[c.quotaKey(id)]
	env := c.envFor(id)
	c.mu.Unlock()
	if !ok {
		return backend.Quota{Windows: []backend.Window{}, Problem: "它不提供额度"}, nil
	}
	if !fresh && time.Since(old.At) < 2*time.Minute {
		return old, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	q, err := m.Quota(ctx, backend.Request{Workdir: c.opt.DataDir, Env: env, Binary: binary})
	if err != nil {
		return q, err
	}
	// 查不到时，上次干活时报的还有用。
	if len(q.Windows) == 0 && len(old.Windows) > 0 {
		q.Windows, q.At, q.Problem = old.Windows, old.At, ""
	}
	if q.Windows == nil {
		q.Windows = []backend.Window{}
	}
	c.keepQuota(key, q)
	return q, nil
}

func (c *Core) keepQuota(key string, q backend.Quota) {
	_ = c.do(func(b *batch) error {
		b.tell = true
		if old := c.quotas[key]; q.Plan == "" {
			q.Plan = old.Plan
		}
		c.quotas[key] = q
		return nil
	})
}

// Quota 让观察者顺便收额度。
func (o *observer) Quota(q backend.Quota) { o.c.keepQuota(o.a.meter, q) }

// spend 记下一轮用掉的。需要持有锁。
func (c *Core) spend(b *batch, bot string, t backend.Tokens) {
	if t == (backend.Tokens{}) {
		return
	}
	day := c.now().Format("2006-01-02")
	id := day + ":" + bot
	u := c.usages[id]
	if u == nil {
		u = &usage{ID: id, Day: day, BotID: bot}
		c.usages[id] = u
		last := c.now().AddDate(0, 0, -usageKeep).Format("2006-01-02")
		for old, x := range c.usages {
			if x.Day < last {
				delete(c.usages, old)
				b.del("usage", old)
			}
		}
	}
	u.Runs++
	u.Used.Add(t)
	b.put("usage", id, u)
}

// Usages 是每个 bot 今天和最近七天用掉的，多的在前。
func (c *Core) Usages() []Usage {
	c.mu.Lock()
	defer c.mu.Unlock()
	today, week := c.now().Format("2006-01-02"), c.now().AddDate(0, 0, -6).Format("2006-01-02")
	sum := map[string]*Usage{}
	for _, u := range c.usages {
		if u.Day < week || c.bots[u.BotID] == nil {
			continue
		}
		x := sum[u.BotID]
		if x == nil {
			x = &Usage{BotID: u.BotID}
			sum[u.BotID] = x
		}
		x.Week.Add(u.Used)
		if u.Day == today {
			x.Today.Add(u.Used)
		}
	}
	out := []Usage{}
	for _, u := range sum {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Week.In+out[i].Week.Out, out[j].Week.In+out[j].Week.Out
		return a > b || a == b && out[i].BotID < out[j].BotID
	})
	return out
}

// AccountInfo 是一份登录。ID 空着的是命令行本来就有的那份。
type AccountInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Who     string `json:"who"` // 登录的是谁，空着表示没登录
	Problem string `json:"problem"`
	Active  bool   `json:"active"`
}

// Accounts 列出一个后端的账号，逐个问命令行现在登录的是谁。
func (c *Core) Accounts(id string) ([]AccountInfo, error) {
	c.mu.Lock()
	a, ok := c.opt.Backends[id].(backend.Accounts)
	if !ok {
		c.mu.Unlock()
		return nil, errors.New("它不支持多个账号")
	}
	list := []AccountInfo{{Name: "默认", Active: c.settings.Accounts[id] == ""}}
	var mine []*model.Account
	for _, x := range c.accounts {
		if x.Backend == id {
			mine = append(mine, x)
		}
	}
	slices.SortFunc(mine, func(a, b *model.Account) int { return a.Created.Compare(b.Created) })
	for _, x := range mine {
		list = append(list, AccountInfo{ID: x.ID, Name: x.Name, Active: c.settings.Accounts[id] == x.ID})
	}
	envs := make([][]string, len(list))
	for i := range list {
		envs[i] = c.accountEnv(id, list[i].ID)
	}
	binary := c.settings.Paths[id]
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			who, err := a.Who(ctx, backend.Request{Workdir: c.opt.DataDir, Env: envs[i], Binary: binary})
			if list[i].Who = who; err != nil {
				list[i].Problem = err.Error()
			}
		}()
	}
	wg.Wait()
	return list, nil
}

// SaveAccount 加一个账号或改名。
func (c *Core) SaveAccount(id, backendID, name string) (string, error) {
	name = clip(strings.TrimSpace(name), 30)
	err := c.do(func(b *batch) error {
		if name == "" {
			return errors.New("给账号起个名字，比如「公司」")
		}
		for _, x := range c.accounts {
			if x.ID != id && x.Backend == backendID && x.Name == name {
				return errors.New("已经有叫这个的账号")
			}
		}
		a := c.accounts[id]
		if id == "" {
			if _, ok := c.opt.Backends[backendID].(backend.Accounts); !ok {
				return errors.New("它不支持多个账号")
			}
			a = &model.Account{ID: newID("a"), Backend: backendID, Created: time.Now()}
			id = a.ID
			c.accounts[id] = a
		} else if a == nil {
			return errors.New("这个账号不存在了")
		}
		a.Name = name
		b.put("account", id, a)
		return nil
	})
	return id, err
}

// UseAccount 换账号。正在干的活用完原来的，下一轮起用新的。
func (c *Core) UseAccount(backendID, id string) error {
	return c.do(func(b *batch) error {
		if id != "" && (c.accounts[id] == nil || c.accounts[id].Backend != backendID) {
			return errors.New("这个账号不存在了")
		}
		now := map[string]string{}
		for k, v := range c.settings.Accounts {
			now[k] = v
		}
		if now[backendID] = id; id == "" {
			delete(now, backendID)
		}
		c.settings.Accounts = now
		delete(c.catalogs, backendID) // 套餐不同，能用的模型也不同
		b.put("settings", "settings", &c.settings)
		return nil
	})
}

// DeleteAccount 退出并去掉一个账号。
func (c *Core) DeleteAccount(id string) error {
	c.cancelLogin(id)
	c.mu.Lock()
	x := c.accounts[id]
	if x == nil || c.settings.Accounts[x.Backend] == id {
		c.mu.Unlock()
		if x == nil {
			return errors.New("这个账号不存在了")
		}
		return errors.New("正在用这个账号，先换成别的")
	}
	a, _ := c.opt.Backends[x.Backend].(backend.Accounts)
	req := backend.Request{Workdir: c.opt.DataDir, Env: c.accountEnv(x.Backend, id), Binary: c.settings.Paths[x.Backend]}
	c.mu.Unlock()
	if a != nil {
		// 登录信息可能在系统钥匙串里，要让它自己清。没登录过会报错，不要紧。
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		_ = a.Logout(ctx, req)
		cancel()
	}
	return c.do(func(b *batch) error {
		a := c.accounts[id]
		if a == nil {
			return errors.New("这个账号不存在了")
		}
		if c.settings.Accounts[a.Backend] == id {
			return errors.New("正在用这个账号，先换成别的")
		}
		// 里面有登录信息，不留在回收目录里。链接只删链接本身，不碰共用的会话记录。
		if err := os.RemoveAll(c.accountDir(id)); err != nil {
			return err
		}
		delete(c.accounts, id)
		b.del("account", id)
		return nil
	})
}

// Login 是一次正在进行的登录。
type Login struct {
	URL     string `json:"url"` // 浏览器没打开时让用户自己点
	Done    bool   `json:"done"`
	Problem string `json:"problem"`
}

type login struct {
	Login
	cancel context.CancelFunc
	in     io.Writer
}

var loginURL = regexp.MustCompile(`https://\S+`)

// tail 收命令的输出，找到登录网址就告诉外面。
type tail struct {
	mu   sync.Mutex
	text string
	see  func(string)
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text += string(p)
	if t.text = t.text[max(0, len(t.text)-8000):]; t.see != nil {
		// 网址后面有换行才算收完。
		if m := loginURL.FindStringIndex(t.text); m != nil && m[1] < len(t.text) {
			t.see(t.text[m[0]:m[1]])
			t.see = nil
		}
	}
	return len(p), nil
}

// StartLogin 让命令行自己去登录，它会打开浏览器。已经在登录就接着等那一次。
func (c *Core) StartLogin(backendID, id string) error {
	c.mu.Lock()
	a, ok := c.opt.Backends[backendID].(backend.Accounts)
	key := backendID + "/" + id
	switch old := c.logins[key]; {
	case !ok || id != "" && c.accounts[id] == nil:
		c.mu.Unlock()
		return errors.New("这个账号不存在了")
	case c.closed:
		c.mu.Unlock()
		return errClosed
	case old != nil && !old.Done:
		c.mu.Unlock()
		return nil
	}
	env, binary := c.accountEnv(backendID, id), c.settings.Paths[backendID]
	c.mu.Unlock()
	bin, args, err := a.Login(backend.Request{Binary: binary})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env, cmd.Dir, cmd.WaitDelay = env, c.opt.DataDir, 3*time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return err
	}
	l := &login{cancel: cancel, in: in}
	set := func(fn func()) { _ = c.do(func(b *batch) error { fn(); b.tell = true; return nil }) }
	out := &tail{see: func(u string) { go set(func() { l.URL = u }) }}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		cancel()
		return fmt.Errorf("登录命令没跑起来: %w", err)
	}
	c.wg.Add(1)
	set(func() { c.logins[key] = l })
	go func() {
		defer c.wg.Done()
		defer cancel()
		err := cmd.Wait()
		set(func() {
			l.Done, l.URL = true, ""
			delete(c.quotas, key)
			delete(c.catalogs, backendID)
			switch {
			case ctx.Err() == context.DeadlineExceeded:
				l.Problem = "等了 15 分钟还没登录，先停了"
			case ctx.Err() != nil:
				delete(c.logins, key)
			case err != nil:
				// 输出里可能有一次性的登录参数，不往外说。
				l.Problem = "没登录成，再试一次"
			}
		})
	}()
	return nil
}

// LoginCode 把网页上给的验证码交给登录命令。
func (c *Core) LoginCode(backendID, id, code string) error {
	c.mu.Lock()
	l := c.logins[backendID+"/"+id]
	c.mu.Unlock()
	if l == nil || l.Done {
		return errors.New("现在没有在登录")
	}
	if code = strings.TrimSpace(code); code == "" || strings.ContainsAny(code, "\r\n") {
		return errors.New("把网页上的验证码粘贴过来")
	}
	_, err := io.WriteString(l.in, code+"\n")
	return err
}

// CancelLogin 不登录了。
func (c *Core) CancelLogin(backendID, id string) { c.cancelLogin(backendID + "/" + id) }

func (c *Core) cancelLogin(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, l := range c.logins {
		if k == key || strings.HasSuffix(k, "/"+key) {
			l.cancel()
		}
	}
}
