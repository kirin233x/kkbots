package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
)

// Quota 实现 backend.Metered。Antigravity 的登录存在系统里，只有一份，所以没有多账号。
func (b *Backend) Quota(ctx context.Context, req backend.Request) (backend.Quota, error) {
	var out backend.Quota
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return out, err
	}
	cmd := exec.CommandContext(ctx, bin, "usage", "--json")
	cmd.Env, cmd.Dir = req.Env, req.Workdir
	text, err := cmd.Output()
	if err != nil {
		var e *exec.ExitError
		if errors.As(err, &e) && strings.Contains(string(e.Stderr), "sign in") {
			return backend.Quota{At: time.Now(), Problem: errLogin.Error()}, nil
		}
		return out, errors.New("Antigravity 没有给出额度")
	}
	return readUsage(text)
}

func readUsage(text []byte) (backend.Quota, error) {
	var r struct {
		Command struct {
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						Window   string   `json:"window"`
						Left     *float64 `json:"remaining_fraction"`
						Reset    string   `json:"reset_time"`
						Disabled bool     `json:"disabled"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(text, &r); err != nil {
		return backend.Quota{}, errors.New("看不懂 Antigravity 给的额度")
	}
	out := backend.Quota{At: time.Now()}
	for _, g := range r.Command.Data.Groups {
		for _, b := range g.Buckets {
			if b.Left == nil || b.Disabled {
				continue
			}
			name := strings.TrimSuffix(g.Name, " models")
			switch b.Window {
			case "weekly":
				name += " 本周"
			case "5h":
				name += " 5 小时"
			}
			w := backend.Window{Name: name, Used: min(100, max(0, (1-*b.Left)*100))}
			if at, err := time.Parse(time.RFC3339, b.Reset); err == nil && at.Unix() > 0 {
				w.Resets = at
			}
			out.Windows = append(out.Windows, w)
		}
	}
	if len(out.Windows) == 0 {
		out.Problem = "这个账号没有套餐额度"
	}
	return out, nil
}
