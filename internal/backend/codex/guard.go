package codex

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/kirin233x/kkbots/internal/backend/proc"
	"github.com/kirin233x/kkbots/internal/policy"
)

// Codex 每次运行命令、改文件之前都会跑一个钩子程序（kkbots guard）。钩子把内容交给这里，
// 这里判断放行、拒绝，或者等用户点完卡片再回答。

// hookKey 是用 -c 传进去的第一个 PreToolUse 钩子在 Codex 里的名字。
const hookKey = "/<session-flags>/config.toml:pre_tool_use:0:0"

func hookConfig(env []string) string {
	bin := "kkbots"
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "KKBOTS_BIN="); ok {
			bin = v
		}
	}
	command, _ := json.Marshal("'" + strings.ReplaceAll(bin, "'", `'\''`) + "' guard")
	// 用户可能隔很久才点，超时给足一天。钩子自己出错时拦下，不放行。
	return `hooks.PreToolUse=[{matcher="*",hooks=[{type="command",command=` + string(command) + `,timeout=86400,onFailure="block"}]}]`
}

type guard struct {
	url  string
	path string
	l    net.Listener
	s    *session
	done context.CancelFunc
	ctx  context.Context
	once sync.Once
}

func newGuard() (*guard, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	g := &guard{l: l, path: "/" + hex.EncodeToString(b[:])}
	g.url = "http://" + l.Addr().String() + g.path
	g.ctx, g.done = context.WithCancel(context.Background())
	return g, nil
}

func (g *guard) start(s *session) {
	g.s = s
	go func() { _ = http.Serve(g.l, g) }()
}

func (g *guard) close() {
	g.once.Do(func() {
		g.done()
		_ = g.l.Close()
	})
}

// ServeHTTP 回一段钩子输出。空内容表示放行。
func (g *guard) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != g.path || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	var in struct {
		ToolName  string          `json:"tool_name"`
		ToolUseID string          `json:"tool_use_id"`
		ToolInput json.RawMessage `json:"tool_input"`
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if err != nil || json.Unmarshal(body, &in) != nil || in.ToolName == "" {
		http.Error(w, "看不懂这次调用", http.StatusBadRequest)
		return
	}
	c := toCall(in.ToolName, in.ToolInput)
	s := g.s
	s.mu.Lock()
	s.calls[in.ToolUseID] = c
	s.mu.Unlock()
	deny := func(reason string) {
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"hookSpecificOutput": map[string]any{
			"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": reason}})
	}
	switch v := s.obs.Check(c); v.Action {
	case policy.Allow:
	case policy.Deny:
		deny(v.Reason)
	default:
		if len(c.Edits) > 0 && c.Command == "" {
			c.Command = policy.Describe(c)
		}
		ok, note := s.obs.Confirm(g.ctx, c, v)
		if !ok {
			reason := "用户拒绝了这个操作。"
			if note != "" {
				reason += "附言：" + note
			}
			deny(reason)
			return
		}
		s.mu.Lock()
		s.okay[in.ToolUseID] = true
		s.mu.Unlock()
	}
}

func toCall(tool string, input json.RawMessage) policy.Call {
	var in struct {
		Command string `json:"command"`
		Path    string `json:"path"`
	}
	_ = json.Unmarshal(input, &in)
	c := policy.Call{Tool: tool, Path: in.Path}
	if tool == "apply_patch" {
		c.Edits = policy.Patch(in.Command)
		return c
	}
	c.Command = in.Command
	// 也可以在 shell 里喂补丁。
	if strings.Contains(in.Command, "*** Begin Patch") {
		c.Edits = policy.Patch(in.Command)
	}
	return c
}

// trust 只信任我们自己传进去的这一个钩子，别的来源的钩子照 Codex 的规矩走。
func (s *session) trust(workdir string) (map[string]any, error) {
	h, err := s.hook(map[string]any{"cwds": []string{workdir}})
	if err != nil {
		return nil, err
	}
	return map[string]any{"hooks.state": map[string]any{hookKey: map[string]any{"trusted_hash": proc.Str(h, "currentHash")}}}, nil
}

// trusted 确认钩子真的会跑。没被信任的钩子 Codex 会不声不响地跳过，那样就什么都拦不住了。
func (s *session) trusted() error {
	h, err := s.hook(map[string]any{"threadId": s.thread})
	if err != nil {
		return err
	}
	on, _ := proc.Get(h, "enabled").(bool)
	if state := proc.Str(h, "trustStatus"); !on || state != "trusted" && state != "managed" {
		return errors.New("Codex 没有启用授权检查，为安全起见没有开工。请更新 Codex，并确认没有关掉 hooks 功能")
	}
	return nil
}

func (s *session) hook(params map[string]any) (any, error) {
	r, err := s.call("hooks/list", params)
	if err != nil {
		return nil, errors.Join(errors.New("这个版本的 Codex 不支持授权检查，请更新到 0.180 或以上"), err)
	}
	entries, _ := r["data"].([]any)
	for _, e := range entries {
		hooks, _ := proc.Get(e, "hooks").([]any)
		for _, h := range hooks {
			if proc.Str(h, "key") == hookKey {
				return h, nil
			}
		}
	}
	return nil, errors.New("Codex 没有加载授权检查，为安全起见没有开工。请确认没有关掉 hooks 功能")
}
