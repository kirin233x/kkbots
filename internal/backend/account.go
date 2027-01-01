package backend

// 额度和多账号是可选能力：后端能做到就实现，核心逻辑用类型断言去问，不按名字区分。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Window 是一段额度，用满了要等到 Resets。
type Window struct {
	Name   string    `json:"name"`
	Used   float64   `json:"used"` // 已用百分比，0 到 100
	Resets time.Time `json:"resets,omitzero"`
}

// Quota 是一个账号现在的额度。
type Quota struct {
	Plan    string    `json:"plan"`
	Windows []Window  `json:"windows"`
	At      time.Time `json:"at,omitzero"`
	Problem string    `json:"problem"` // 查不到的原因
}

// Metered 是能查额度的后端。只看 req 里的 Workdir、Env、Binary，不调用模型。
type Metered interface {
	Quota(ctx context.Context, req Request) (Quota, error)
}

// Meter 是能顺便收额度的 Observer。有的后端干活时会报，省得再查一次。
type Meter interface{ Quota(Quota) }

// Report 把额度交给愿意收的 Observer。
func Report(obs Observer, q Quota) {
	if m, ok := obs.(Meter); ok && len(q.Windows) > 0 {
		q.At = time.Now()
		m.Quota(q)
	}
}

// Tokens 是一轮用掉的量。In 含缓存命中的部分。
type Tokens struct {
	In     int64 `json:"in"`
	Cached int64 `json:"cached"`
	Out    int64 `json:"out"`
}

// Add 累加。
func (t *Tokens) Add(o Tokens) { t.In, t.Cached, t.Out = t.In+o.In, t.Cached+o.Cached, t.Out+o.Out }

// Accounts 是能同时存几份登录的后端。home 是这份登录自己的目录，登录信息由命令行自己存在那里
// （或系统钥匙串里），应用不读也不写。
type Accounts interface {
	// UseAccount 准备好目录，返回让命令行用这份登录的环境变量。会话记录和设置和默认账号共用，换账号后能接着聊。
	UseAccount(env []string, home string) ([]string, error)
	// Login 是登录命令，会自己打开浏览器。
	Login(req Request) (bin string, args []string, err error)
	// Logout 退出登录，清掉它存的登录信息。
	Logout(ctx context.Context, req Request) error
	// Who 说现在登录的是谁。没登录返回空。
	Who(ctx context.Context, req Request) (string, error)
}

// SetEnv 换掉或去掉（值为空）环境变量。
func SetEnv(env []string, pairs ...string) []string {
	var out []string
	for _, e := range env {
		drop := false
		for i := 0; i < len(pairs); i += 2 {
			drop = drop || strings.HasPrefix(e, pairs[i]+"=")
		}
		if !drop {
			out = append(out, e)
		}
	}
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			out = append(out, pairs[i]+"="+pairs[i+1])
		}
	}
	return out
}

// GetEnv 取一个环境变量。
func GetEnv(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], key+"="); ok {
			return v
		}
	}
	return ""
}

// ShareDir 让 home 里的这些文件和文件夹指向 from 里的。dirs 里的先建好，这样以后写的也在一起。
// 系统不让建链接就算了，只是换账号后要重新开始对话。
func ShareDir(from, home string, dirs, files []string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if same(from, home) {
		return nil
	}
	for _, name := range dirs {
		if os.MkdirAll(filepath.Join(from, name), 0o700) != nil {
			continue
		}
		link(filepath.Join(from, name), filepath.Join(home, name))
	}
	for _, name := range files {
		if _, err := os.Stat(filepath.Join(from, name)); err == nil {
			link(filepath.Join(from, name), filepath.Join(home, name))
		}
	}
	return nil
}

func link(from, to string) {
	if _, err := os.Lstat(to); err != nil {
		_ = os.Symlink(from, to)
	}
}

func same(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}
