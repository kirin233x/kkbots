package demo

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
)

// Quota 给一份编出来的额度。
func (d *Backend) Quota(ctx context.Context, req backend.Request) (backend.Quota, error) {
	if err := pause(ctx, 12*d.Delay); err != nil {
		return backend.Quota{}, err
	}
	now, used := time.Now(), 86.0
	if backend.GetEnv(req.Env, "DEMO_ACCOUNT") != "" {
		used = 12
	}
	if d.info.Order == 2 {
		used = 31
	}
	return backend.Quota{Plan: "max", At: now, Windows: []backend.Window{
		{Name: "5 小时", Used: used, Resets: now.Add(100 * time.Minute)}, {Name: "本周", Used: used / 2, Resets: now.Add(76 * time.Hour)}}}, nil
}

// Rich 是还能存几份登录的演示后端。
type Rich struct{ *Backend }

// UseAccount 实现 backend.Accounts。
func (Rich) UseAccount(env []string, home string) ([]string, error) {
	return backend.SetEnv(env, "DEMO_ACCOUNT", home), os.MkdirAll(home, 0o700)
}

// Login 假装打开浏览器，两秒后就当登录好了。
func (Rich) Login(backend.Request) (string, []string, error) {
	return "/bin/sh", []string{"-c", `echo "https://example.com/login?demo=1 "; sleep 2; touch "$DEMO_ACCOUNT/in"`}, nil
}

// Logout 实现 backend.Accounts。
func (Rich) Logout(context.Context, backend.Request) error { return nil }

// Who 实现 backend.Accounts。
func (Rich) Who(_ context.Context, req backend.Request) (string, error) {
	home := backend.GetEnv(req.Env, "DEMO_ACCOUNT")
	if home == "" {
		return "me@example.com", nil
	}
	if _, err := os.Stat(filepath.Join(home, "in")); err != nil {
		return "", nil
	}
	return "work@example.com", nil
}
