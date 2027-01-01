// Package codex 通过 app-server 协议驱动 Codex CLI。协议细节见 docs/HANDOFF.md 4.8。
package codex

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/backend/gate"
	"github.com/kirin233x/kkbots/internal/backend/proc"
	"github.com/kirin233x/kkbots/internal/policy"
)

// Backend 是 Codex 后端。
type Backend struct {
	mu       sync.Mutex
	personas map[string][32]byte // 会话 → 上次告诉它的人格和规则
}

// New 返回后端。
func New() *Backend { return &Backend{personas: map[string][32]byte{}} }

// Info 实现 backend.Backend。
func (*Backend) Info() backend.Info { return backend.Info{Name: "Codex", Order: 2} }

// Locate 实现 backend.Backend。
func (*Backend) Locate(configured string) (string, error) {
	return backend.Find("Codex", "codex", configured, "/Applications/Codex.app/Contents/Resources/codex")
}

var (
	errLogin     = errors.New("Codex 还没有登录。在终端运行 codex login，或配置好 API 密钥")
	errNoSession = errors.New("找不到原来的会话")
)

type session struct {
	ctx    context.Context
	p      *proc.Proc
	obs    backend.Observer
	gate   context.Context
	next   int
	thread string
	turn   string
	wg     sync.WaitGroup

	answer string // 最后一条回复
	final  bool   // 已经拿到标明是最终答复的那条
	item   string // 正在输出的那条
	ended  proc.Msg
	count  counter

	mu    sync.Mutex
	calls map[string]policy.Call // 工具调用 id → 调用
	okay  map[string]bool        // 用户已经点过允许的调用
}

func dial(ctx context.Context, bin string, req backend.Request, env []string, args ...string) (*session, error) {
	p, err := proc.Start(req.Workdir, env, bin, append([]string{"app-server"}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("启动 Codex 失败: %w", err)
	}
	s := &session{ctx: ctx, p: p, calls: map[string]policy.Call{}, okay: map[string]bool{}}
	if _, err := s.call("initialize", map[string]any{
		"clientInfo":   map[string]any{"name": "kkbots", "title": "kkbots", "version": "0.1.0"},
		"capabilities": map[string]any{"experimentalApi": true}}); err != nil {
		s.close()
		return nil, err
	}
	_ = p.Send(map[string]any{"method": "initialized"})
	return s, nil
}

// close 关掉输入，Codex 会马上退出并停掉它启动的命令。
func (s *session) close() {
	s.p.Stop()
	s.wg.Wait()
}

// loggedIn 用自定义模型服务时不需要登录 OpenAI。
func (s *session) loggedIn() error {
	r, err := s.call("account/read", map[string]any{"refreshToken": false})
	if err != nil {
		return nil // 老版本没有这个接口，交给后面的请求去报错
	}
	if need, _ := r["requiresOpenaiAuth"].(bool); need && r["account"] == nil {
		return errLogin
	}
	return nil
}

// Catalog 实现 backend.Backend。不会调用模型。
func (b *Backend) Catalog(ctx context.Context, req backend.Request) (backend.Catalog, error) {
	var out backend.Catalog
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return out, err
	}
	s, err := dial(ctx, bin, req, req.Env)
	if err != nil {
		return out, err
	}
	defer s.close()
	first := backend.Model{Name: "默认", Note: "跟随 Codex 自己的设置"}
	cursor := any(nil)
	for page := 0; page < 10; page++ {
		r, err := s.call("model/list", map[string]any{"limit": 100, "cursor": cursor})
		if err != nil {
			return out, err
		}
		list, _ := r["data"].([]any)
		for _, v := range list {
			m := backend.Model{ID: proc.Str(v, "model"), Name: proc.Str(v, "displayName"), Note: proc.Str(v, "description"), Effort: proc.Str(v, "defaultReasoningEffort")}
			m.More = strings.HasPrefix(m.Note, "Legacy") || strings.HasPrefix(m.Note, "Previous") || proc.Get(v, "upgrade") != nil
			levels, _ := proc.Get(v, "supportedReasoningEfforts").([]any)
			for _, l := range levels {
				m.Efforts = append(m.Efforts, proc.Str(l, "reasoningEffort"))
			}
			if d, _ := proc.Get(v, "isDefault").(bool); d {
				first.Efforts = m.Efforts
			}
			out.Models = append(out.Models, m)
		}
		if cursor = r["nextCursor"]; cursor == nil {
			break
		}
	}
	out.Models = append([]backend.Model{first}, out.Models...)
	if err := s.loggedIn(); err != nil {
		out.Problem = err.Error()
	}
	return out, nil
}

// Run 实现 backend.Backend。
func (b *Backend) Run(ctx context.Context, req backend.Request, obs backend.Observer) (backend.Result, error) {
	res, err := b.run(ctx, req, obs)
	if errors.Is(err, errNoSession) {
		obs.Log("原会话找不到了，开一个新会话")
		req.SessionID = ""
		res, err = b.run(ctx, req, obs)
	}
	return res, err
}

func (b *Backend) run(ctx context.Context, req backend.Request, obs backend.Observer) (backend.Result, error) {
	var none backend.Result
	bin, err := b.Locate(req.Binary)
	if err != nil {
		return none, err
	}
	g, err := gate.Open()
	if err != nil {
		return none, err
	}
	defer g.Close()
	s, err := dial(ctx, bin, req, append(append([]string(nil), req.Env...), "KKBOTS_GUARD="+g.URL), "-c", hookConfig(req.Env))
	if err != nil {
		return none, err
	}
	s.obs = obs
	s.gate = g.Ctx
	g.Serve(s.guard)
	// 先放掉等人点的钩子，再结束进程。
	defer s.close()
	defer g.Close()
	if err := s.loggedIn(); err != nil {
		return none, err
	}

	config, err := s.trust(req.Workdir)
	if err != nil {
		return none, err
	}
	// Codex 自带的记忆是全局的，几个 bot 会看到彼此的东西，关掉。
	config["features.memories"], config["memories.use_memories"], config["memories.generate_memories"] = false, false, false
	params := map[string]any{"cwd": req.Workdir, "config": config, "approvalPolicy": "never", "sandbox": "danger-full-access",
		"developerInstructions": req.SystemPrompt}
	if req.Auto {
		// 目录里的事在沙箱里直接做，要越出去时问用户。应用命令要连本机接口，所以放开网络。
		params["approvalPolicy"], params["sandbox"], params["approvalsReviewer"] = "on-request", "workspace-write", "user"
		config["sandbox_workspace_write.network_access"] = true
		config["sandbox_workspace_write.writable_roots"] = writable(req)
	}
	if req.ReadOnly {
		params["sandbox"] = "read-only"
	}
	if req.Model != "" {
		params["model"] = req.Model
	}
	persona := sha256.Sum256([]byte(req.SystemPrompt))
	if req.SessionID != "" {
		params["threadId"], params["excludeTurns"] = req.SessionID, true
		if _, err := s.call("thread/resume", params); err != nil {
			if strings.Contains(err.Error(), "no rollout found") || strings.Contains(err.Error(), "not found") {
				return none, errNoSession
			}
			return none, err
		}
		s.thread = req.SessionID
	} else {
		r, err := s.call("thread/start", params)
		if err != nil {
			return none, err
		}
		if s.thread = proc.Str(r, "thread", "id"); s.thread == "" {
			return none, errors.New("Codex 没有返回会话 ID")
		}
	}
	if err := s.trusted(); err != nil {
		return none, err
	}
	obs.Session(s.thread)

	b.mu.Lock()
	known := b.personas[s.thread]
	b.personas[s.thread] = persona
	b.mu.Unlock()
	if req.SessionID != "" && known != persona && req.SystemPrompt != "" {
		// 恢复会话时 developerInstructions 不生效，变了就补一条。
		text := "下面是最新的设定（人格、记忆、群规则），取代之前的版本。\n\n" + req.SystemPrompt
		if _, err := s.call("thread/inject_items", map[string]any{"threadId": s.thread, "items": []any{map[string]any{
			"type": "message", "role": "developer", "content": []any{map[string]any{"type": "input_text", "text": text}}}}}); err != nil {
			return none, err
		}
	}

	input := []any{map[string]any{"type": "text", "text": req.Prompt}}
	for _, path := range req.Images {
		input = append(input, map[string]any{"type": "localImage", "path": path})
	}
	turn := map[string]any{"threadId": s.thread, "input": input}
	if req.Effort != "" {
		turn["effort"] = req.Effort
	}
	r, err := s.call("turn/start", turn)
	if err != nil {
		return none, err
	}
	s.turn = proc.Str(r, "turn", "id")
	return s.wait(req.Followups)
}

func writable(req backend.Request) []any {
	out := []any{}
	for _, d := range req.Dirs {
		out = append(out, d)
	}
	return out
}

// call 发一个请求并处理期间的所有消息，直到回复到达。
func (s *session) call(method string, params any) (proc.Msg, error) {
	s.next++
	id := s.next
	if err := s.p.Send(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, fmt.Errorf("Codex 通信失败: %w %s", err, clip(s.p.Stderr(), 300))
	}
	limit := time.After(90 * time.Second)
	for {
		select {
		case <-s.ctx.Done():
			return nil, s.ctx.Err()
		case <-limit:
			return nil, fmt.Errorf("Codex 在 %s 上超时", method)
		case m, ok := <-s.p.In:
			if !ok {
				return nil, fmt.Errorf("Codex 意外退出: %s", clip(s.p.Stderr(), 600))
			}
			if m["method"] == nil && fmt.Sprint(m["id"]) == strconv.Itoa(id) {
				if e := m["error"]; e != nil {
					return nil, fmt.Errorf("Codex 返回错误（%s）: %s", method, clip(proc.Str(e, "message"), 600))
				}
				r, _ := m["result"].(map[string]any)
				return r, nil
			}
			s.handle(m)
		}
	}
}

// wait 等这一轮结束。时限由应用的任务超时管。
func (s *session) wait(follow <-chan backend.Followup) (backend.Result, error) {
	for s.ended == nil {
		select {
		case f := <-follow:
			if s.turn != "" {
				_, err := s.call("turn/steer", map[string]any{"threadId": s.thread, "expectedTurnId": s.turn, "input": []any{map[string]any{"type": "text", "text": f.Text}}})
				if err == nil {
					f.Accept()
				} else {
					follow = nil
				}
			}
		case <-s.ctx.Done():
			// 只中断的话，正在跑的命令会跑完；调用方随后会结束进程。
			_ = s.p.Send(map[string]any{"id": -1, "method": "turn/interrupt", "params": map[string]any{"threadId": s.thread, "turnId": s.turn}})
			return backend.Result{}, s.ctx.Err()
		case m, ok := <-s.p.In:
			if !ok {
				return backend.Result{}, fmt.Errorf("Codex 意外退出: %s", clip(s.p.Stderr(), 600))
			}
			s.handle(m)
		}
	}
	if s.ctx.Err() != nil {
		return backend.Result{}, s.ctx.Err()
	}
	switch status := proc.Str(s.ended, "status"); status {
	case "completed":
		return backend.Result{Text: strings.TrimSpace(s.answer), Tokens: s.count.used()}, nil
	case "interrupted":
		return backend.Result{}, errors.New("Codex 中途停下了")
	default:
		kind, _ := json.Marshal(proc.Get(s.ended, "error", "codexErrorInfo"))
		if strings.Contains(string(kind), "nauthorized") {
			return backend.Result{}, errLogin
		}
		return backend.Result{}, fmt.Errorf("Codex 出错: %s", clip(proc.Str(s.ended, "error", "message"), 600))
	}
}

var shellWrap = regexp.MustCompile(`(?s)^\S*/?(?:bash|zsh|sh) -l?c '(.*)'$`)

func (s *session) handle(m proc.Msg) {
	method, _ := m["method"].(string)
	if m["id"] != nil && method != "" {
		s.request(m, method)
		return
	}
	if method == "account/rateLimits/updated" && s.obs != nil { // 整个账号的，不带会话
		backend.Report(s.obs, snapshot(proc.Get(m, "params", "rateLimits")))
		return
	}
	// 子智能体也会发消息，只认自己这个会话的。
	if s.thread == "" || proc.Str(m, "params", "threadId") != s.thread {
		return
	}
	item := proc.Get(m, "params", "item")
	switch method {
	case "thread/tokenUsage/updated":
		s.count.add(proc.Get(m, "params", "tokenUsage"))
	case "turn/completed":
		if t, ok := proc.Get(m, "params", "turn").(map[string]any); ok && (s.turn == "" || proc.Str(t, "id") == s.turn) {
			s.ended = t
		}
	case "error":
		s.obs.Log("出错 " + clip(proc.Str(m, "params", "error", "message"), 300))
	case "item/started":
		switch proc.Str(item, "type") {
		case "agentMessage":
			s.item = proc.Str(item, "id")
			s.obs.Reset()
		case "commandExecution", "fileChange", "mcpToolCall":
			s.obs.Reset()
		case "webSearch":
			s.obs.Reset()
			s.obs.Check(policy.Call{Tool: "web_search"})
		}
	case "item/agentMessage/delta":
		if proc.Str(m, "params", "itemId") == s.item {
			s.obs.Delta(proc.Str(m, "params", "delta"))
		}
	case "item/completed":
		switch proc.Str(item, "type") {
		case "agentMessage":
			final := proc.Str(item, "phase") == "final_answer"
			if text := proc.Str(item, "text"); text != "" && (final || !s.final) {
				s.answer, s.final = text, final
			}
		case "commandExecution":
			s.obs.Log("结果 " + clip(proc.Str(item, "aggregatedOutput"), 2000))
		}
	}
}

// request 回答 Codex 的询问。只有「自动判断」时才会有：要越出沙箱。
func (s *session) request(m proc.Msg, method string) {
	reply := func(v any) { _ = s.p.Send(map[string]any{"id": m["id"], "result": v}) }
	params := proc.Get(m, "params")
	c := policy.Call{Tool: "Bash"}
	var yes, no any
	switch method {
	case "item/commandExecution/requestApproval":
		yes, no = map[string]any{"decision": "accept"}, map[string]any{"decision": "decline"}
		c.Command = proc.Str(params, "command")
		if g := shellWrap.FindStringSubmatch(c.Command); g != nil {
			c.Command = g[1]
		}
	case "item/fileChange/requestApproval":
		yes, no = map[string]any{"decision": "accept"}, map[string]any{"decision": "decline"}
		c.Tool = "apply_patch"
	case "item/permissions/requestApproval":
		want := proc.Get(params, "permissions")
		yes, no = map[string]any{"permissions": want}, map[string]any{"permissions": map[string]any{}}
		b, _ := json.Marshal(want)
		c.Command = "申请权限 " + string(b)
	case "mcpServer/elicitation/request":
		reply(map[string]any{"action": "decline", "content": nil})
		return
	default:
		_ = s.p.Send(map[string]any{"id": m["id"], "error": map[string]any{"code": -32601, "message": "unsupported"}})
		return
	}
	id := proc.Str(params, "itemId")
	s.mu.Lock()
	if known, ok := s.calls[id]; ok {
		c = known
	}
	okay := s.okay[id]
	s.mu.Unlock()
	if okay { // 刚才钩子那里已经点过头
		reply(yes)
		return
	}
	if c.Command == "" && len(c.Edits) > 0 {
		c.Command = policy.Describe(c)
	}
	if reason := proc.Str(params, "reason"); reason != "" {
		c.Command += "\n\n理由：" + reason
	}
	s.wg.Add(1)
	go func() { // 等用户时还要继续收消息
		defer s.wg.Done()
		ok, note := s.obs.Confirm(s.ctx, c, policy.Verdict{Action: policy.Ask, Category: "越出工作目录做这件事", Mutates: true})
		if ok {
			reply(yes)
			return
		}
		reply(no)
		if note != "" {
			// 拒绝带不了话，把附言插进正在进行的这一轮。
			_ = s.p.Send(map[string]any{"id": -2, "method": "turn/steer", "params": map[string]any{"threadId": s.thread, "expectedTurnId": s.turn,
				"input": []any{map[string]any{"type": "text", "text": "用户拒绝了刚才的申请。附言：" + note}}}})
		}
	}()
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}
