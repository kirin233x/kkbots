package claude

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/backend/proc"
)

var windows = []struct{ key, name string }{
	{"five_hour", "5 小时"}, {"seven_day", "本周"}, {"seven_day_opus", "本周 Opus"}, {"seven_day_sonnet", "本周 Sonnet"},
}

// Quota 实现 backend.Metered。问的是 /usage 背后的接口，不花额度。
func (b *Backend) Quota(ctx context.Context, req backend.Request) (backend.Quota, error) {
	var out backend.Quota
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return out, err
	}
	p, err := proc.Start(req.Workdir, req.Env, bin, "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	if err != nil {
		return out, err
	}
	defer p.Stop()
	_ = p.Send(map[string]any{"type": "control_request", "request_id": "init", "request": map[string]any{"subtype": "initialize"}})
	_ = p.Send(map[string]any{"type": "control_request", "request_id": "usage", "request": map[string]any{"subtype": "get_usage", "skip_behaviors": true}})
	for {
		select {
		case <-ctx.Done():
			return out, errors.New("Claude Code 没有回应")
		case m, ok := <-p.In:
			if !ok {
				return out, errors.New("Claude Code 意外退出: " + clip(p.Stderr(), 300))
			}
			if m["type"] != "control_response" || proc.Str(m, "response", "request_id") != "usage" {
				continue
			}
			r := proc.Get(m, "response", "response")
			out.Plan, out.At = proc.Str(r, "subscription_type"), time.Now()
			limits := proc.Get(r, "rate_limits")
			for _, w := range windows {
				used, ok := proc.Get(limits, w.key, "utilization").(float64)
				if !ok {
					continue
				}
				at, _ := time.Parse(time.RFC3339, proc.Str(limits, w.key, "resets_at"))
				out.Windows = append(out.Windows, backend.Window{Name: w.name, Used: used, Resets: at})
			}
			if len(out.Windows) == 0 {
				out.Problem = "这个账号查不到套餐额度，干过活之后才知道"
			}
			return out, nil
		}
	}
}

// limits 读干活时顺带报的额度。这里的用量是 0 到 1。
func limits(m proc.Msg) backend.Quota {
	var out backend.Quota
	all := proc.Get(m, "rate_limit_info", "unifiedWindows")
	for _, w := range windows {
		used, ok := proc.Get(all, w.key, "utilization").(float64)
		if !ok {
			continue
		}
		at, _ := proc.Get(all, w.key, "resetsAt").(float64)
		x := backend.Window{Name: w.name, Used: used * 100}
		if at > 0 {
			x.Resets = time.Unix(int64(at), 0)
		}
		out.Windows = append(out.Windows, x)
	}
	return out
}

func tokens(u any) backend.Tokens {
	n := func(k string) int64 { v, _ := proc.Get(u, k).(float64); return int64(v) }
	cached := n("cache_read_input_tokens")
	return backend.Tokens{In: n("input_tokens") + n("cache_creation_input_tokens") + cached, Cached: cached, Out: n("output_tokens")}
}

// UseAccount 实现 backend.Accounts。
func (b *Backend) UseAccount(env []string, home string) ([]string, error) {
	from := backend.GetEnv(env, "CLAUDE_CONFIG_DIR")
	if from == "" {
		from = filepath.Join(backend.GetEnv(env, "HOME"), ".claude")
		if u := backend.GetEnv(env, "USERPROFILE"); u != "" {
			from = filepath.Join(u, ".claude")
		}
	}
	err := backend.ShareDir(from, home, []string{"projects", "skills", "commands", "agents", "plugins"}, []string{"settings.json", "CLAUDE.md"})
	// 环境变量里的密钥优先级更高，不去掉就换不动。
	return backend.SetEnv(env, "CLAUDE_CONFIG_DIR", home, "ANTHROPIC_API_KEY", "", "ANTHROPIC_AUTH_TOKEN", "", "CLAUDE_CODE_OAUTH_TOKEN", ""), err
}

// Login 实现 backend.Accounts。
func (b *Backend) Login(req backend.Request) (string, []string, error) {
	bin, err := b.Locate(req.Binary)
	return bin, []string{"auth", "login"}, err
}

// Logout 实现 backend.Accounts。
func (b *Backend) Logout(ctx context.Context, req backend.Request) error {
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, bin, "auth", "logout")
	cmd.Env, cmd.Dir = req.Env, req.Workdir
	return cmd.Run()
}

// Who 实现 backend.Accounts。
func (b *Backend) Who(ctx context.Context, req backend.Request) (string, error) {
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, bin, "auth", "status", "--json")
	cmd.Env, cmd.Dir = req.Env, req.Workdir
	text, err := cmd.Output()
	var s struct {
		LoggedIn bool   `json:"loggedIn"`
		Email    string `json:"email"`
		Org      string `json:"orgName"`
	}
	if json.Unmarshal(text, &s) != nil {
		if err != nil {
			return "", err
		}
		return "", errors.New("看不懂登录状态")
	}
	switch {
	case !s.LoggedIn:
		return "", nil
	case s.Email != "":
		return s.Email, nil
	case strings.TrimSpace(s.Org) != "":
		return s.Org, nil
	}
	return "已登录", nil
}
