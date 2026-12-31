// Package dsh 通过 ACP 驱动 DeepSeek Harness。协议细节见 docs/HANDOFF.md 4.2。
package dsh

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/backend/proc"
	"github.com/kirin233x/kkbots/internal/policy"
)

//go:embed guard.mjs
var guard []byte

// Backend 是 dsh 后端。
type Backend struct{}

// New 返回后端。
func New() *Backend { return &Backend{} }

// Info 实现 backend.Backend。
func (*Backend) Info() backend.Info {
	return backend.Info{Name: "DeepSeek Harness", Order: 3, Extra: true}
}

// Locate 实现 backend.Backend。
func (*Backend) Locate(configured string) (string, error) {
	return backend.Find("DeepSeek Harness", "dsh", configured, "/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh")
}

// Catalog 开一个空会话，读它报的选项，不会调用模型。
func (b *Backend) Catalog(ctx context.Context, req backend.Request) (backend.Catalog, error) {
	var out backend.Catalog
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return out, err
	}
	p, err := proc.Start(req.Workdir, req.Env, bin, "--profile", "acp")
	if err != nil {
		return out, fmt.Errorf("启动 dsh 失败: %w", err)
	}
	defer p.Stop()
	s := &session{ctx: ctx, p: p, calls: map[string]policy.Call{}}
	if _, err := s.call("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}); err != nil {
		return out, err
	}
	r, err := s.call("session/new", map[string]any{"cwd": req.Workdir, "mcpServers": []any{}})
	if err != nil {
		return out, err
	}
	var efforts []string
	effort, current := "", ""
	var models []backend.Model
	options, _ := r["configOptions"].([]any)
	for _, o := range options {
		list, _ := proc.Get(o, "options").([]any)
		switch proc.Str(o, "id") {
		case "reasoning_effort":
			effort = proc.Str(o, "currentValue")
			for _, v := range list {
				efforts = append(efforts, proc.Str(v, "value"))
			}
		case "model":
			current = proc.Str(o, "currentValue")
			for _, g := range list {
				inner, ok := proc.Get(g, "options").([]any)
				if !ok {
					inner = []any{g}
				}
				for _, v := range inner {
					models = append(models, backend.Model{ID: proc.Str(v, "value"), Name: proc.Str(v, "name"), Note: proc.Str(v, "description")})
				}
			}
		}
	}
	first := backend.Model{Name: "默认"}
	for _, m := range models {
		if m.ID == current {
			first.Note = m.Name
		}
	}
	out.Models = append([]backend.Model{first}, models...)
	for i := range out.Models {
		out.Models[i].Efforts, out.Models[i].Effort = efforts, effort
	}
	return out, nil
}

type session struct {
	ctx    context.Context
	p      *proc.Proc
	obs    backend.Observer
	id     string
	next   int
	calls  map[string]policy.Call
	text   strings.Builder
	notes  []string
	mu     sync.Mutex
	wg     sync.WaitGroup
	replay bool
}

// patch 写出这次启动用的临时配置：审批改回 ask、人格、守卫插件。
func patch(dir, persona string) (string, error) {
	plugin := filepath.Join(dir, "guard.mjs")
	if err := os.WriteFile(plugin, guard, 0o600); err != nil {
		return "", err
	}
	quote := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	var b strings.Builder
	b.WriteString("- id: approval\n  config:\n    policy: ask\n")
	if persona != "" {
		// personaPrefix 是模板，{{…}} 会被当成变量。
		persona = strings.ReplaceAll(persona, "{{", "{ {")
		fmt.Fprintf(&b, "- id: system-prompt\n  config:\n    personaPrefix: %s\n", quote(persona))
	}
	fmt.Fprintf(&b, "- insert:\n    - id: kkbots-guard\n      name: %s\n", quote(plugin))
	file := filepath.Join(dir, "patch.yml")
	return file, os.WriteFile(file, []byte(b.String()), 0o600)
}

// Run 实现 backend.Backend。
func (b *Backend) Run(ctx context.Context, req backend.Request, obs backend.Observer) (backend.Result, error) {
	var none backend.Result
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return none, err
	}
	dir, err := os.MkdirTemp("", "kkbots-dsh-")
	if err != nil {
		return none, err
	}
	defer os.RemoveAll(dir)
	file, err := patch(dir, req.SystemPrompt)
	if err != nil {
		return none, err
	}
	env := append(append([]string(nil), req.Env...), "DSH_PERMISSION_MODE=danger-full-access")
	p, err := proc.Start(req.Workdir, env, bin, "--profile", "acp", "--patch", file)
	if err != nil {
		return none, fmt.Errorf("启动 dsh 失败: %w", err)
	}
	s := &session{ctx: ctx, p: p, obs: obs, calls: map[string]policy.Call{}}
	defer func() {
		p.Stop()
		s.wg.Wait()
	}()

	if _, err := s.call("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}); err != nil {
		return none, err
	}
	params := map[string]any{"cwd": req.Workdir, "mcpServers": []any{}}
	if req.SessionID != "" {
		params["sessionId"] = req.SessionID
		if _, err := s.call("session/resume", params); err != nil {
			obs.Log("原会话接不上，开一个新会话: " + err.Error())
			delete(params, "sessionId")
		} else {
			s.id = req.SessionID
		}
	}
	if s.id == "" {
		r, err := s.call("session/new", params)
		if err != nil {
			return none, err
		}
		if s.id = proc.Str(r, "sessionId"); s.id == "" {
			return none, errors.New("dsh 没有返回会话 ID")
		}
	}
	obs.Session(s.id)
	if req.Model != "" {
		if _, err := s.call("session/set_config_option", map[string]any{"sessionId": s.id, "configId": "model", "value": req.Model}); err != nil {
			return none, fmt.Errorf("dsh 不支持模型 %s: %w", req.Model, err)
		}
	}

	if req.Effort != "" {
		if _, err := s.call("session/set_config_option", map[string]any{"sessionId": s.id, "configId": "reasoning_effort", "value": req.Effort}); err != nil {
			return none, fmt.Errorf("dsh 不支持思考强度 %s: %w", req.Effort, err)
		}
	}

	prompt := req.Prompt
	for round := 0; ; round++ {
		s.text.Reset()
		r, err := s.call("session/prompt", map[string]any{"sessionId": s.id, "prompt": []any{map[string]any{"type": "text", "text": prompt}}})
		if ctx.Err() != nil {
			return none, ctx.Err()
		}
		if err != nil {
			return none, err
		}
		if reason := proc.Str(r, "stopReason"); reason != "end_turn" && reason != "" {
			return none, fmt.Errorf("dsh 提前结束: %s", reason)
		}
		// ACP 的拒绝带不了话，附言另发一轮。
		s.mu.Lock()
		notes := s.notes
		s.notes = nil
		s.mu.Unlock()
		if len(notes) == 0 || round >= 3 {
			return backend.Result{Text: strings.TrimSpace(s.text.String())}, nil
		}
		prompt = "你刚才的操作被用户拒绝了。用户附言：" + strings.Join(notes, "；")
	}
}

// call 发一个请求并处理期间的所有消息，直到回复到达。
func (s *session) call(method string, params any) (proc.Msg, error) {
	s.next++
	id := s.next
	if err := s.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, fmt.Errorf("dsh 通信失败: %w %s", err, s.p.Stderr())
	}
	// 干活的请求不设时限，由应用的任务超时管。
	var limit <-chan time.Time
	if method != "session/prompt" {
		limit = time.After(90 * time.Second)
	}
	done := s.ctx.Done()
	for {
		select {
		case <-done:
			done = nil
			if method == "session/prompt" {
				_ = s.send(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": s.id}})
				limit = time.After(3 * time.Second)
				continue
			}
			return nil, s.ctx.Err()
		case <-limit:
			if s.ctx.Err() != nil {
				return nil, s.ctx.Err()
			}
			return nil, fmt.Errorf("dsh 在 %s 上超时", method)
		case m, ok := <-s.p.In:
			if !ok {
				return nil, fmt.Errorf("dsh 意外退出: %s", s.p.Stderr())
			}
			name, _ := m["method"].(string)
			switch {
			case name == "session/update":
				s.update(proc.Get(m, "params", "update"))
			case name != "" && m["id"] != nil:
				s.request(m)
			case name == "" && fmt.Sprint(m["id"]) == strconv.Itoa(id):
				if e := m["error"]; e != nil {
					b, _ := json.Marshal(e)
					return nil, fmt.Errorf("dsh 返回错误: %s", b)
				}
				r, _ := m["result"].(map[string]any)
				return r, nil
			}
		}
	}
}

func (s *session) send(m any) error { return s.p.Send(m) }

func (s *session) update(u any) {
	switch proc.Str(u, "sessionUpdate") {
	case "tool_call":
		input, _ := proc.Get(u, "rawInput").(map[string]any)
		c := policy.Call{Tool: proc.Str(u, "title")}
		c.Command, _ = input["command"].(string)
		for _, k := range []string{"file_path", "path"} {
			if c.Path == "" {
				c.Path, _ = input[k].(string)
			}
		}
		s.calls[proc.Str(u, "toolCallId")] = c
		s.text.Reset()
		s.obs.Reset()
	case "tool_call_update":
		if c := proc.Get(u, "content"); c != nil {
			b, _ := json.Marshal(c)
			if len(b) > 2000 {
				b = b[:2000]
			}
			s.obs.Log("结果 " + strings.ToValidUTF8(string(b), ""))
		}
	case "agent_message_chunk":
		t := proc.Str(u, "content", "text")
		s.text.WriteString(t)
		s.obs.Delta(t)
	}
}

func (s *session) request(m proc.Msg) {
	if m["method"] != "session/request_permission" {
		_ = s.send(map[string]any{"jsonrpc": "2.0", "id": m["id"], "error": map[string]any{"code": -32601, "message": "unsupported"}})
		return
	}
	answer := func(option string) {
		_ = s.send(map[string]any{"jsonrpc": "2.0", "id": m["id"],
			"result": map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": option}}})
	}
	c, known := s.calls[proc.Str(m, "params", "toolCall", "toolCallId")]
	if !known {
		answer("reject-once") // 不知道要放行什么，就不放行
		return
	}
	switch v := s.obs.Check(c); v.Action {
	case policy.Allow:
		answer("allow-once")
	case policy.Deny:
		answer("reject-once")
	default:
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			ok, note := s.obs.Confirm(s.ctx, c, v)
			if ok {
				answer("allow-once")
				return
			}
			if note != "" {
				s.mu.Lock()
				s.notes = append(s.notes, note)
				s.mu.Unlock()
			}
			answer("reject-once")
		}()
	}
}
