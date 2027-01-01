// Package claude 通过 stream-json 控制协议驱动 Claude Code。
// 协议细节见 docs/HANDOFF.md 4.1。
package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/backend/proc"
	"github.com/kirin233x/kkbots/internal/policy"
)

// Backend 是 Claude Code 后端。
type Backend struct {
	mu       sync.Mutex
	snapshot map[string]bool // 可执行文件是否支持 --system-prompt-snapshot
}

// New 返回后端。
func New() *Backend { return &Backend{snapshot: map[string]bool{}} }

// Info 实现 backend.Backend。
func (*Backend) Info() backend.Info { return backend.Info{Name: "Claude Code", Order: 1} }

// Locate 实现 backend.Backend。
func (*Backend) Locate(configured string) (string, error) {
	return backend.Find("Claude Code", "claude", configured, "~/.claude/local/claude")
}

// Catalog 用初始化握手拿模型列表，不会调用模型。
func (b *Backend) Catalog(ctx context.Context, req backend.Request) (backend.Catalog, error) {
	var out backend.Catalog
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return out, err
	}
	p, err := proc.Start(req.Workdir, req.Env, bin, "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	if err != nil {
		return out, fmt.Errorf("启动 Claude Code 失败: %w", err)
	}
	defer p.Stop()
	_ = p.Send(map[string]any{"type": "control_request", "request_id": "init", "request": map[string]any{"subtype": "initialize"}})
	for {
		select {
		case <-ctx.Done():
			return out, errors.New("Claude Code 没有响应")
		case m, ok := <-p.In:
			if !ok {
				return out, fmt.Errorf("Claude Code 意外退出: %s", clip(p.Stderr(), 300))
			}
			if m["type"] != "control_response" {
				continue
			}
			list, _ := proc.Get(m, "response", "response", "models").([]any)
			for _, v := range list {
				e := backend.Model{ID: proc.Str(v, "value"), Name: proc.Str(v, "displayName"), Note: proc.Str(v, "description")}
				e.More, _ = proc.Get(v, "overflow").(bool)
				levels, _ := proc.Get(v, "supportedEffortLevels").([]any)
				for _, l := range levels {
					if s, ok := l.(string); ok {
						e.Efforts = append(e.Efforts, s)
					}
				}
				if e.ID == "default" {
					e.ID, e.Name = "", "默认"
				}
				out.Models = append(out.Models, e)
			}
			return out, nil
		}
	}
}

var errNoSession = errors.New("找不到原来的会话")

// Run 实现 backend.Backend。
func (b *Backend) Run(ctx context.Context, req backend.Request, obs backend.Observer) (backend.Result, error) {
	res, err := b.run(ctx, req, obs)
	if errors.Is(err, errNoSession) && req.SessionID != "" {
		obs.Log("原会话找不到了，开一个新会话")
		req.SessionID = ""
		res, err = b.run(ctx, req, obs)
	}
	return res, err
}

func (b *Backend) supportsSnapshot(bin string, env []string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if v, ok := b.snapshot[bin]; ok {
		return v
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--help")
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	b.snapshot[bin] = strings.Contains(string(out), "--system-prompt-snapshot")
	return b.snapshot[bin]
}

func (b *Backend) args(req backend.Request, bin string) []string {
	mode := "manual"
	if req.Auto {
		mode = "auto"
	}
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages", "--permission-prompt-tool", "stdio", "--permission-mode", mode,
		// 问用户走应用自己的 ask_user。
		"--disallowedTools", "AskUserQuestion"}
	if req.ReadOnly {
		args[len(args)-1] += ",Write,Edit,NotebookEdit"
	}
	if req.SystemPrompt != "" {
		args = append(args, "--append-system-prompt", req.SystemPrompt)
		if b.supportsSnapshot(bin, req.Env) {
			args = append(args, "--system-prompt-snapshot", "off")
		}
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "--effort", req.Effort)
	}
	if req.SessionID != "" {
		args = append(args, "--resume", req.SessionID)
	}
	return args
}

type run struct {
	follow   <-chan backend.Followup
	ctx      context.Context
	p        *proc.Proc
	obs      backend.Observer
	auto     bool
	verdicts map[string]policy.Verdict // tool_use_id -> 判断
	wg       sync.WaitGroup
}

func (b *Backend) run(ctx context.Context, req backend.Request, obs backend.Observer) (backend.Result, error) {
	path, err := b.Locate(req.Binary)
	if err != nil {
		return backend.Result{}, err
	}
	// Claude Code 自带的自动记忆按工作目录存，几个 bot 共用目录就会看到彼此记的东西，关掉。
	env := append(slices.Clone(req.Env), "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1")
	p, err := proc.Start(req.Workdir, env, path, b.args(req, path)...)
	if err != nil {
		return backend.Result{}, fmt.Errorf("启动 Claude Code 失败: %w", err)
	}
	r := &run{follow: req.Followups, ctx: ctx, p: p, obs: obs, auto: req.Auto, verdicts: map[string]policy.Verdict{}}
	defer func() {
		p.Stop()
		r.wg.Wait()
	}()

	hooks := map[string]any{"PreToolUse": []any{map[string]any{"matcher": nil, "hookCallbackIds": []string{"guard"}}}}
	if req.Followups != nil {
		hooks["PostToolUse"] = []any{map[string]any{"matcher": nil, "hookCallbackIds": []string{"followup"}}}
	}
	_ = p.Send(map[string]any{"type": "control_request", "request_id": "init", "request": map[string]any{"subtype": "initialize", "hooks": hooks}})
	var content any = req.Prompt
	if len(req.Images) > 0 {
		blocks := []any{map[string]any{"type": "text", "text": req.Prompt}}
		for _, path := range req.Images {
			if mime, data, err := backend.Image(path); err == nil {
				blocks = append(blocks, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": mime, "data": data}})
			}
		}
		content = blocks
	}
	_ = p.Send(map[string]any{"type": "user", "parent_tool_use_id": nil, "session_id": req.SessionID,
		"message": map[string]any{"role": "user", "content": content}})

	started := time.NewTimer(90 * time.Second)
	defer started.Stop()
	heard := false
	done := ctx.Done()
	for {
		select {
		case <-done:
			_ = p.Send(map[string]any{"type": "control_request", "request_id": "stop",
				"request": map[string]any{"subtype": "interrupt"}})
			done = nil
			// 给它一点时间自己收尾。
			started.Reset(3 * time.Second)
			heard = false
		case <-started.C:
			if ctx.Err() != nil {
				return backend.Result{}, ctx.Err()
			}
			if !heard {
				return backend.Result{}, errors.New("Claude Code 90 秒没有响应")
			}
		case m, ok := <-p.In:
			if !ok {
				if ctx.Err() != nil {
					return backend.Result{}, ctx.Err()
				}
				msg := p.Stderr()
				if strings.Contains(msg, "No conversation found") {
					return backend.Result{}, errNoSession
				}
				return backend.Result{}, fmt.Errorf("Claude Code 意外退出: %s", clip(msg, 600))
			}
			heard = true
			if res, done, err := r.handle(m); done {
				if ctx.Err() != nil {
					return backend.Result{}, ctx.Err()
				}
				return res, err
			}
		}
	}
}

func (r *run) handle(m proc.Msg) (backend.Result, bool, error) {
	switch m["type"] {
	case "system":
		if m["subtype"] == "init" {
			if id := proc.Str(m, "session_id"); id != "" {
				r.obs.Session(id)
			}
		}
	case "control_request":
		r.control(m)
	case "rate_limit_event":
		backend.Report(r.obs, limits(m))
	case "stream_event":
		if m["parent_tool_use_id"] != nil {
			break // 子智能体的输出
		}
		switch proc.Str(m, "event", "type") {
		case "message_start":
			r.obs.Reset()
		case "content_block_delta":
			if t := proc.Str(m, "event", "delta", "text"); t != "" {
				r.obs.Delta(t)
			}
		}
	case "user":
		content, _ := proc.Get(m, "message", "content").([]any)
		for _, c := range content {
			if proc.Str(c, "type") == "tool_result" {
				b, _ := json.Marshal(proc.Get(c, "content"))
				r.obs.Log("结果 " + clip(string(b), 2000))
			}
		}
	case "result":
		text := proc.Str(m, "result")
		isError, _ := m["is_error"].(bool)
		if m["subtype"] != "success" || isError {
			detail := text
			if errs, ok := m["errors"].([]any); ok && detail == "" {
				b, _ := json.Marshal(errs)
				detail = string(b)
			}
			if strings.Contains(detail+r.p.Stderr(), "No conversation found") {
				return backend.Result{}, true, errNoSession
			}
			if detail == "" {
				detail = proc.Str(m, "subtype")
			}
			return backend.Result{}, true, fmt.Errorf("Claude Code 出错: %s", clip(detail, 600))
		}
		return backend.Result{Text: text, Tokens: tokens(m["usage"])}, true, nil
	}
	return backend.Result{}, false, nil
}

// Call 把工具名和参数归一。
func call(tool string, input map[string]any) policy.Call {
	c := policy.Call{Tool: tool}
	c.Command, _ = input["command"].(string)
	for _, k := range []string{"file_path", "notebook_path", "path"} {
		if c.Path == "" {
			c.Path, _ = input[k].(string)
		}
	}
	return c
}

func (r *run) reply(id string, body map[string]any) error {
	return r.p.Send(map[string]any{"type": "control_response",
		"response": map[string]any{"subtype": "success", "request_id": id, "response": body}})
}

func (r *run) control(m proc.Msg) {
	id := proc.Str(m, "request_id")
	q, _ := m["request"].(map[string]any)
	switch proc.Str(q, "subtype") {
	case "hook_callback":
		if proc.Str(q, "callback_id") == "followup" || proc.Str(q, "input", "hook_event_name") == "PostToolUse" {
			var pending []backend.Followup
			var lines []string
			for n := len(r.follow); n > 0; n-- {
				f := <-r.follow
				pending = append(pending, f)
				lines = append(lines, f.Text)
			}
			body := map[string]any{}
			if len(lines) > 0 {
				body["hookSpecificOutput"] = map[string]any{"hookEventName": "PostToolUse", "additionalContext": strings.Join(lines, "\n")}
			}
			if r.reply(id, body) == nil {
				for _, f := range pending {
					f.Accept()
				}
			}
			return
		}
		tool := proc.Str(q, "input", "tool_name")
		input, _ := proc.Get(q, "input", "tool_input").(map[string]any)
		v := r.obs.Check(call(tool, input))
		if use := proc.Str(q, "tool_use_id"); use != "" {
			r.verdicts[use] = v
		}
		decision := ""
		switch {
		case v.Action == policy.Deny:
			decision = "deny"
		case v.Action == policy.Ask:
			decision = "ask"
		case !r.auto:
			decision = "allow"
		}
		body := map[string]any{}
		if decision != "" {
			reason := v.Reason
			if reason == "" {
				reason = v.Category
			}
			body["hookSpecificOutput"] = map[string]any{"hookEventName": "PreToolUse",
				"permissionDecision": decision, "permissionDecisionReason": reason}
		}
		r.reply(id, body)
	case "can_use_tool":
		input, _ := q["input"].(map[string]any)
		c := call(proc.Str(q, "tool_name"), input)
		v, ok := r.verdicts[proc.Str(q, "tool_use_id")]
		if !ok {
			v = r.obs.Check(c)
		}
		allow := map[string]any{"behavior": "allow", "updatedInput": input}
		switch v.Action {
		case policy.Allow:
			r.reply(id, allow)
		case policy.Deny:
			r.reply(id, map[string]any{"behavior": "deny", "message": v.Reason})
		default:
			r.wg.Add(1)
			go func() { // 等用户时还要继续收消息
				defer r.wg.Done()
				ok, note := r.obs.Confirm(r.ctx, c, v)
				if ok {
					r.reply(id, allow)
					return
				}
				msg := "用户拒绝了这个操作。"
				if note != "" {
					msg += "附言：" + note
				}
				r.reply(id, map[string]any{"behavior": "deny", "message": msg})
			}()
		}
	default:
		_ = r.p.Send(map[string]any{"type": "control_response",
			"response": map[string]any{"subtype": "error", "request_id": id, "error": "unsupported"}})
	}
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(slices.Clip(r[:n])) + "…"
}
