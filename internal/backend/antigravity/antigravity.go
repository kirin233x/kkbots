// Package antigravity 通过 ACP 驱动 Google Antigravity CLI（agy）。协议细节见 docs/HANDOFF.md 4.9。
package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/backend/acp"
	"github.com/kirin233x/kkbots/internal/backend/gate"
	"github.com/kirin233x/kkbots/internal/backend/proc"
	"github.com/kirin233x/kkbots/internal/policy"
)

// Backend 是 Antigravity 后端。
type Backend struct{}

// New 返回后端。
func New() *Backend { return &Backend{} }

// Info 实现 backend.Backend。
func (*Backend) Info() backend.Info { return backend.Info{Name: "Antigravity", Order: 3} }

// Locate 实现 backend.Backend。
func (*Backend) Locate(configured string) (string, error) {
	return backend.Find("Antigravity CLI", "agy", configured)
}

var (
	errLogin = errors.New("Antigravity 还没有登录。在终端运行 agy login，或配置好 GEMINI_API_KEY")
	errGuard = errors.New("Antigravity 没有加载授权检查，为安全起见已经停下。请更新 Antigravity CLI（agy update），并确认没有关掉 hooks")
)

const (
	codeLogin   = -32000
	codeMissing = -32002
	// 接口出错时 Antigravity 把错误当成一段普通回复发回来，只能靠开头认。
	failMark = "⚠ agent executor error:"
)

type session struct {
	*acp.Conn
	obs    backend.Observer
	auto   bool            // 用户选了「自动判断」
	native bool            // Antigravity 自己的自动模式开着，拿不准的由它来问
	boxed  bool            // 命令默认在终端沙箱里跑：断网，工作目录可能只读
	work   string          // 工作目录
	gate   context.Context // 授权口关掉后取消
	dir    string          // 放钩子设置的临时目录
	env    []string

	// 只在收消息的那条线上用。
	text   strings.Builder // 最后一段回复
	step   string          // 正在写的是哪一段
	failed string          // 最后一段其实是报错

	guarded atomic.Bool // 钩子已经跑起来了
	wg      sync.WaitGroup
	mu      sync.Mutex
	judged  map[string]judged // 工具调用 id → 钩子那里的结论
	family  map[string]bool   // 这个会话和它的子智能体
	notes   []string
	follow  <-chan backend.Followup
}

type judged struct {
	call policy.Call
	ok   bool // 已经定了放行，再问就直接答应
}

func dial(ctx context.Context, bin string, req backend.Request, env []string) (*session, error) {
	p, err := proc.Start(req.Workdir, env, bin, "acp")
	if err != nil {
		return nil, fmt.Errorf("启动 Antigravity 失败: %w", err)
	}
	s := &session{Conn: &acp.Conn{Name: "Antigravity", Ctx: ctx, P: p}, auto: req.Auto, env: env,
		judged: map[string]judged{}, family: map[string]bool{}}
	if _, err := s.Call("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}); err != nil {
		p.Stop()
		return nil, err
	}
	return s, nil
}

// enter 开新会话或接着原会话。没登录时，有 GEMINI_API_KEY 就用它。
func (s *session) enter(method string, params map[string]any) (proc.Msg, error) {
	r, err := s.Call(method, params)
	if acp.Code(err) != codeLogin {
		return r, err
	}
	if env(s.env, "GEMINI_API_KEY") == "" {
		return nil, errLogin // 不主动走网页登录，那会突然弹出浏览器
	}
	if _, err := s.Call("authenticate", map[string]any{"methodId": "gemini-api-key"}); err != nil {
		return nil, fmt.Errorf("%w（%v）", errLogin, err)
	}
	return s.Call(method, params)
}

func env(list []string, key string) string {
	value := ""
	for _, e := range list {
		if v, ok := strings.CutPrefix(e, key+"="); ok {
			value = v
		}
	}
	return value
}

// option 从会话信息里取一个选项的当前值和可选值。
func option(r proc.Msg, id string) (current string, list []any) {
	options, _ := r["configOptions"].([]any)
	for _, o := range options {
		if proc.Str(o, "id") == id {
			list, _ = proc.Get(o, "options").([]any)
			return proc.Str(o, "currentValue"), list
		}
	}
	return "", nil
}

func values(list []any) []string {
	var out []string
	for _, v := range list {
		out = append(out, proc.Str(v, "value"))
	}
	return out
}

func (s *session) set(id, value string) (proc.Msg, error) {
	return s.Call("session/set_config_option", map[string]any{"sessionId": s.Session, "configId": id, "value": value})
}

// Catalog 开一个空会话，逐个切换模型看各自支持的思考强度。不会调用模型。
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
	defer s.P.Stop()
	first := backend.Model{Name: "默认", Note: "跟随 Antigravity 自己的设置"}
	r, err := s.enter("session/new", map[string]any{"cwd": req.Workdir, "mcpServers": []any{}})
	if errors.Is(err, errLogin) {
		// 没登录就拿不到型号，先让人知道差什么。
		return backend.Catalog{Models: []backend.Model{first}, Problem: errLogin.Error()}, nil
	}
	if err != nil {
		return out, err
	}
	s.Session = proc.Str(r, "sessionId")
	current, models := option(r, "model")
	effort, levels := option(r, "thought_level")
	first.Effort, first.Efforts = effort, values(levels)
	out.Models = []backend.Model{first}
	for _, v := range models {
		m := backend.Model{ID: proc.Str(v, "value"), Name: proc.Str(v, "name"), Note: proc.Str(v, "description")}
		if m.ID == current {
			out.Models[0].Note = m.Name
		}
		r, err := s.set("model", m.ID)
		if err != nil {
			return out, err
		}
		effort, levels := option(r, "thought_level")
		m.Effort, m.Efforts = effort, values(levels)
		out.Models = append(out.Models, m)
	}
	return out, nil
}

// Run 实现 backend.Backend。
func (b *Backend) Run(ctx context.Context, req backend.Request, obs backend.Observer) (backend.Result, error) {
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
	dir, err := os.MkdirTemp("", "kkbots-agy-")
	if err != nil {
		return none, err
	}
	defer os.RemoveAll(dir)
	if err := writeHooks(dir, gate.Bin(req.Env)); err != nil {
		return none, err
	}
	s, err := dial(ctx, bin, req, append(append([]string(nil), req.Env...), "KKBOTS_GUARD="+g.URL))
	if err != nil {
		return none, err
	}
	s.obs, s.gate, s.dir, s.work, s.follow = obs, g.Ctx, dir, req.Workdir, req.Followups
	s.Update, s.Request = s.update, s.request
	g.Serve(s.guard)
	defer func() {
		g.Close() // 先放掉等人点的钩子，再结束进程
		s.P.Stop()
		s.wg.Wait()
	}()

	r, err := s.open(req)
	if err != nil {
		return none, err
	}
	obs.Session(s.Session)
	if req.Model != "" {
		if r, err = s.set("model", req.Model); err != nil {
			return none, fmt.Errorf("Antigravity 不支持模型 %s: %w", req.Model, err)
		}
	}
	if req.Effort != "" {
		if _, err := s.set("thought_level", req.Effort); err != nil {
			return none, fmt.Errorf("Antigravity 不支持思考强度 %s: %w", req.Effort, err)
		}
	}
	if req.Auto {
		// 账号和系统都支持时才有这一档；没有就用它默认的询问方式。
		if _, modes := option(r, "mode"); has(values(modes), "auto") {
			if _, err := s.set("mode", "auto"); err != nil {
				return none, err
			}
			s.native = true
		}
	}
	s.boxed = s.native || sandboxed(req.Env)

	prompt := req.Prompt
	var images []any
	for _, path := range req.Images {
		if mime, data, err := backend.Image(path); err == nil {
			images = append(images, map[string]any{"type": "image", "mimeType": mime, "data": data})
		}
	}
	var used backend.Tokens
	for round := 0; ; round++ {
		s.text.Reset()
		s.step, s.failed = "", ""
		r, err := s.Call("session/prompt", map[string]any{"sessionId": s.Session, "prompt": append([]any{map[string]any{"type": "text", "text": prompt}}, images...)})
		used.Add(acp.Tokens(r))
		images = nil
		switch {
		case ctx.Err() != nil:
			return none, ctx.Err()
		case acp.Code(err) == codeLogin:
			return none, errLogin
		case err != nil:
			return none, err
		case s.failed != "":
			return none, fmt.Errorf("Antigravity 出错: %s", clip(s.failed, 600))
		case !s.guarded.Load():
			return none, errGuard
		}
		if reason := proc.Str(r, "stopReason"); reason != "end_turn" && reason != "" {
			return none, fmt.Errorf("Antigravity 提前结束: %s", reason)
		}
		// 走 ACP 的拒绝带不了话，附言另发一轮。
		s.mu.Lock()
		notes := s.notes
		s.notes = nil
		s.mu.Unlock()
		if len(notes) == 0 || round >= 3 {
			return backend.Result{Text: strings.TrimSpace(s.text.String()), Tokens: used}, nil
		}
		prompt = "你刚才的操作被用户拒绝了。用户附言：" + strings.Join(notes, "；")
	}
}

func has(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func (s *session) open(req backend.Request) (proc.Msg, error) {
	dirs := []string{s.dir}
	if req.Auto {
		dirs = append(dirs, req.Dirs...)
	}
	params := map[string]any{"cwd": req.Workdir, "mcpServers": []any{}, "additionalDirectories": dirs}
	if req.SystemPrompt != "" {
		// 续接时，开会话那次的设定还在，这次的接在后面。内容没变时只有一份。
		text := "下面是你的设定（人格、记忆、群规则）。前面如果还有别的版本，以最后这一份为准。\n\n" + req.SystemPrompt
		params["_meta"] = map[string]any{"antigravity": map[string]any{"systemPrompt": map[string]any{"append": text}}}
	}
	if req.SessionID != "" {
		params["sessionId"] = req.SessionID
		r, err := s.enter("session/resume", params)
		if err == nil {
			s.join(req.SessionID)
			return r, nil
		}
		// 会话不存在时，有的版本报「不存在」，有的报「读不出来」。
		if acp.Code(err) != codeMissing && !strings.Contains(err.Error(), "Failed to read session") {
			return nil, err
		}
		s.obs.Log("原会话找不到了，开一个新会话: " + err.Error())
		delete(params, "sessionId")
	}
	r, err := s.enter("session/new", params)
	if err != nil {
		return nil, err
	}
	id := proc.Str(r, "sessionId")
	if id == "" {
		return nil, errors.New("Antigravity 没有返回会话 ID")
	}
	s.join(id)
	return r, nil
}

func (s *session) join(id string) {
	s.Session = id
	s.mu.Lock()
	s.family[id] = true
	s.mu.Unlock()
}

func (s *session) update(u any) {
	switch proc.Str(u, "sessionUpdate") {
	case "tool_call":
		// 模型开口之前钩子一定先跑过一次。没跑过就说明没加载，马上停掉。
		if !s.guarded.Load() {
			_ = s.P.Send(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": s.Session}})
			return
		}
		s.reset()
	case "tool_call_update":
		if status := proc.Str(u, "status"); status != "completed" && status != "failed" {
			return
		}
		list, _ := proc.Get(u, "content").([]any)
		for _, c := range list {
			if t := strings.TrimSpace(proc.Str(c, "content", "text")); t != "" {
				s.obs.Log("结果 " + clip(t, 2000))
			}
		}
	case "agent_message_chunk":
		t := proc.Str(u, "content", "text")
		if rest, ok := strings.CutPrefix(strings.TrimSpace(t), failMark); ok {
			s.failed = strings.TrimSpace(rest)
			return
		}
		if step := proc.Str(u, "messageId"); step != s.step {
			if strings.TrimSpace(s.text.String()) != "" {
				s.reset() // 等后台命令或子智能体时，一轮里会回好几段
			}
			s.step = step
		}
		if s.text.Len() == 0 {
			t = strings.TrimLeft(t, "\n")
		}
		if t == "" {
			return
		}
		s.failed = ""
		s.text.WriteString(t)
		s.obs.Delta(t)
	}
}

func (s *session) reset() {
	s.text.Reset()
	s.obs.Reset()
}

// request 回答 Antigravity 自己的询问。多数在钩子那里已经有结论。
func (s *session) request(m proc.Msg) {
	tool := proc.Get(m, "params", "toolCall")
	s.mu.Lock()
	j, known := s.judged[proc.Str(tool, "toolCallId")]
	s.mu.Unlock()
	if known && j.ok {
		s.Choose(m, true)
		return
	}
	v := policy.Verdict{Action: policy.Ask}
	if !known {
		args, _ := proc.Get(tool, "args").(map[string]any)
		if args == nil {
			args, _ = proc.Get(tool, "rawInput").(map[string]any)
		}
		j.call = toCall(proc.Str(tool, "name"), args)
		v = s.obs.Check(j.call)
		if v.Action == policy.Deny || v.Action == policy.Allow && !s.native {
			s.Choose(m, v.Action == policy.Allow)
			return
		}
	}
	v = unsure(v, j.call)
	s.wg.Add(1)
	go func() { // 等用户时还要继续收消息
		defer s.wg.Done()
		ok, note := s.obs.Confirm(s.gate, j.call, v)
		if !ok && note != "" {
			s.mu.Lock()
			s.notes = append(s.notes, note)
			s.mu.Unlock()
		}
		s.Choose(m, ok)
	}()
}

// unsure 给拿不准的操作补上问用户时的说法。已经有说法的不动。
func unsure(v policy.Verdict, c policy.Call) policy.Verdict {
	if v.Category == "" {
		v.Category = "修改工作目录以外的文件"
		if c.Command != "" {
			v.Category = "运行这条命令"
		}
	}
	v.Action, v.Mutates = policy.Ask, true
	return v
}

// sandboxed 看用户有没有在 Antigravity 里打开终端沙箱。读不到就当没开。
func sandboxed(list []string) bool {
	home := env(list, "HOME")
	if home == "" {
		home = env(list, "USERPROFILE")
	}
	b, err := os.ReadFile(filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"))
	var s struct {
		Sandbox    bool   `json:"enableTerminalSandbox"`
		Permission string `json:"toolPermission"`
	}
	return err == nil && json.Unmarshal(b, &s) == nil && (s.Sandbox || s.Permission == "proceed-in-sandbox")
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
