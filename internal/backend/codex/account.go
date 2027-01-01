package codex

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/backend/proc"
)

// snapshot 读一份额度。接口和通知里是同样的形状。
func snapshot(v any) backend.Quota {
	out := backend.Quota{Plan: proc.Str(v, "planType")}
	for _, k := range []string{"primary", "secondary"} {
		used, ok := proc.Get(v, k, "usedPercent").(float64)
		if !ok {
			continue
		}
		mins, _ := proc.Get(v, k, "windowDurationMins").(float64)
		at, _ := proc.Get(v, k, "resetsAt").(float64)
		w := backend.Window{Name: span(int(mins)), Used: used}
		if at > 0 {
			w.Resets = time.Unix(int64(at), 0)
		}
		out.Windows = append(out.Windows, w)
	}
	return out
}

func span(mins int) string {
	switch {
	case mins <= 0:
		return "额度"
	case mins >= 6*24*60 && mins <= 8*24*60:
		return "本周"
	case mins%(24*60) == 0:
		return fmt.Sprintf("%d 天", mins/24/60)
	case mins%60 == 0:
		return fmt.Sprintf("%d 小时", mins/60)
	}
	return fmt.Sprintf("%d 分钟", mins)
}

// Quota 实现 backend.Metered。
func (b *Backend) Quota(ctx context.Context, req backend.Request) (backend.Quota, error) {
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return backend.Quota{}, err
	}
	s, err := dial(ctx, bin, req, req.Env)
	if err != nil {
		return backend.Quota{}, err
	}
	defer s.close()
	r, err := s.call("account/rateLimits/read", nil)
	if err != nil {
		return backend.Quota{At: time.Now(), Problem: "这个账号查不到套餐额度"}, nil
	}
	out := snapshot(r["rateLimits"])
	if out.At = time.Now(); len(out.Windows) == 0 {
		out.Problem = "这个账号没有套餐额度"
	}
	return out, nil
}

// UseAccount 实现 backend.Accounts。
func (b *Backend) UseAccount(env []string, home string) ([]string, error) {
	from := backend.GetEnv(env, "CODEX_HOME")
	if from == "" {
		from = filepath.Join(backend.GetEnv(env, "HOME"), ".codex")
		if u := backend.GetEnv(env, "USERPROFILE"); u != "" {
			from = filepath.Join(u, ".codex")
		}
	}
	err := backend.ShareDir(from, home, []string{"sessions", "archived_sessions", "skills", "prompts", "rules"}, []string{"config.toml", "AGENTS.md"})
	return backend.SetEnv(env, "CODEX_HOME", home, "OPENAI_API_KEY", "", "CODEX_API_KEY", "", "CODEX_ACCESS_TOKEN", ""), err
}

// Login 实现 backend.Accounts。
func (b *Backend) Login(req backend.Request) (string, []string, error) {
	bin, err := b.Locate(req.Binary)
	return bin, []string{"login"}, err
}

// Logout 实现 backend.Accounts。
func (b *Backend) Logout(ctx context.Context, req backend.Request) error {
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, bin, "logout")
	cmd.Env, cmd.Dir = req.Env, req.Workdir
	return cmd.Run()
}

// Who 实现 backend.Accounts。
func (b *Backend) Who(ctx context.Context, req backend.Request) (string, error) {
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return "", err
	}
	s, err := dial(ctx, bin, req, req.Env)
	if err == nil {
		defer s.close()
		if r, err := s.call("account/read", map[string]any{"refreshToken": false}); err == nil {
			switch a := r["account"]; {
			case proc.Str(a, "email") != "":
				return proc.Str(a, "email"), nil
			case proc.Str(a, "type") != "":
				return "已登录", nil
			}
			return "", nil
		}
	}
	cmd := exec.CommandContext(ctx, bin, "login", "status")
	cmd.Env, cmd.Dir = req.Env, req.Workdir
	text, err := cmd.CombinedOutput()
	if err != nil || strings.Contains(string(text), "Not logged in") {
		return "", nil
	}
	return "已登录", nil
}

// counter 算这一轮用了多少。通知里给的是整个会话的累计，接着聊时要减掉之前的。
type counter struct {
	base, now backend.Tokens
	on        bool
}

func (c *counter) add(u any) {
	read := func(v any) backend.Tokens {
		n := func(k string) int64 { x, _ := proc.Get(v, k).(float64); return int64(x) }
		return backend.Tokens{In: n("inputTokens"), Cached: n("cachedInputTokens"), Out: n("outputTokens")}
	}
	total, last := read(proc.Get(u, "total")), read(proc.Get(u, "last"))
	if !c.on {
		c.on = true
		c.base = backend.Tokens{In: total.In - last.In, Cached: total.Cached - last.Cached, Out: total.Out - last.Out}
	}
	c.now = total
}

func (c *counter) used() backend.Tokens {
	return backend.Tokens{In: max(0, c.now.In-c.base.In), Cached: max(0, c.now.Cached-c.base.Cached), Out: max(0, c.now.Out-c.base.Out)}
}
