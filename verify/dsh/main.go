// 验证 dsh 的 ACP 接口。
//
//	go run ./verify/dsh          用本机假模型和临时的 DSH_HOME
//	go run ./verify/dsh -real    用你自己的 dsh 配置和模型
package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kirin233x/kkbots/verify/internal/appmcp"
	"github.com/kirin233x/kkbots/verify/internal/fakellm"
	"github.com/kirin233x/kkbots/verify/internal/probe"
	"github.com/kirin233x/kkbots/verify/internal/wire"
)

//go:embed guard.mjs
var guardSource []byte

var (
	real    = flag.Bool("real", false, "用真实的模型和你的配置")
	binary  = flag.String("dsh", "dsh", "dsh 可执行文件")
	only    = flag.String("only", "", "只跑某一项：perm,deny,persona,resume,kill,cancel,mcp")
	baseDir = flag.String("dir", "", "测试目录建在哪（默认用户缓存目录）")
	logPath = flag.String("log", "", "原始收发内容写到哪个文件（默认临时目录）")

	space     *probe.Space
	fake      *fakellm.Server
	mcp       *appmcp.Server
	rawLog    io.Writer
	env       []string
	guardPath string
)

type options struct {
	permissionMode string // DSH_PERMISSION_MODE
	askPolicy      bool   // 强制审批策略为 ask
	guard          bool
	persona        string
}

type session struct {
	p    *wire.Proc
	id   string
	next int
	caps wire.Msg

	calls   map[string]map[string]any // toolCallId -> 参数
	tools   []string                  // 本轮调用过的工具
	asked   []string
	results []string
	text    string
	onAsk   func(input map[string]any) bool
}

func patch(o options) (string, error) {
	var b strings.Builder
	// JSON 是合法的 YAML，字符串用它转义。
	quote := func(s string) string { q, _ := json.Marshal(s); return string(q) }
	if o.askPolicy {
		b.WriteString("- id: approval\n  config:\n    policy: ask\n")
	}
	if o.persona != "" {
		fmt.Fprintf(&b, "- id: system-prompt\n  config:\n    personaPrefix: %s\n", quote(o.persona))
	}
	if o.guard {
		fmt.Fprintf(&b, "- insert:\n    - id: kkbots-verify-guard\n      name: %s\n", quote(guardPath))
	}
	if b.Len() == 0 {
		return "", nil
	}
	f, err := os.CreateTemp(space.Root, "patch-*.yml")
	if err != nil {
		return "", err
	}
	defer f.Close()
	_, err = f.WriteString(b.String())
	return f.Name(), err
}

// launch 启动进程并完成 initialize。
func launch(o options) (*session, error) {
	args := []string{"--profile", "acp"}
	file, err := patch(o)
	if err != nil {
		return nil, err
	}
	if file != "" {
		args = append(args, "--patch", file)
	}
	e := append([]string(nil), env...)
	if o.permissionMode != "" {
		e = append(e, "DSH_PERMISSION_MODE="+o.permissionMode)
	}
	p, err := wire.Start(rawLog, space.Work, e, *binary, args...)
	if err != nil {
		return nil, err
	}
	s := &session{p: p, calls: map[string]map[string]any{}}
	r, err := s.call("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}, 90*time.Second)
	if err != nil {
		p.Kill()
		return nil, err
	}
	s.caps, _ = r["agentCapabilities"].(map[string]any)
	return s, nil
}

func mcpServers(withMCP bool) []any {
	if !withMCP {
		return []any{}
	}
	return []any{map[string]any{"type": "http", "name": "app", "url": mcp.URL("bot-dev-wake1"), "headers": []any{}}}
}

// open 启动并新建（resume 为空）或恢复会话。
func open(o options, resume string, withMCP bool) (*session, error) {
	s, err := launch(o)
	if err != nil {
		return nil, err
	}
	params := map[string]any{"cwd": space.Work, "mcpServers": mcpServers(withMCP)}
	method := "session/new"
	if resume != "" {
		method, params["sessionId"] = "session/resume", resume
	}
	r, err := s.call(method, params, 60*time.Second)
	if err != nil {
		s.p.Kill()
		return nil, err
	}
	if s.id = wire.Str(r, "sessionId"); s.id == "" {
		s.id = resume
	}
	return s, nil
}

func (s *session) start(method string, params any) int {
	s.next++
	_ = s.p.Send(map[string]any{"jsonrpc": "2.0", "id": s.next, "method": method, "params": params})
	return s.next
}

// await 处理消息直到 id 对应的回复到达。stop 返回 true 时提前返回。
func (s *session) await(id int, timeout time.Duration, stop func() bool) (wire.Msg, bool, error) {
	deadline := time.After(timeout)
	var settle <-chan time.Time
	for {
		select {
		case m, ok := <-s.p.In:
			if !ok {
				return nil, false, fmt.Errorf("进程退出了，看日志 %s", *logPath)
			}
			method, _ := m["method"].(string)
			switch {
			case method == "session/update":
				s.update(wire.Get(m, "params", "update"))
			case method != "" && m["id"] != nil:
				s.request(m)
			case method == "" && fmt.Sprint(m["id"]) == strconv.Itoa(id):
				if m["error"] != nil {
					b, _ := json.Marshal(m["error"])
					return nil, true, fmt.Errorf("返回错误: %s", b)
				}
				r, _ := m["result"].(map[string]any)
				return r, true, nil
			}
			if stop != nil && settle == nil && stop() {
				settle = time.After(2 * time.Second) // 等工具真正跑起来
			}
		case <-settle:
			return nil, false, nil
		case <-deadline:
			return nil, false, fmt.Errorf("等回复超时")
		}
	}
}

func (s *session) call(method string, params any, timeout time.Duration) (wire.Msg, error) {
	r, _, err := s.await(s.start(method, params), timeout, nil)
	return r, err
}

func (s *session) update(u any) {
	switch wire.Str(u, "sessionUpdate") {
	case "tool_call":
		input, _ := wire.Get(u, "rawInput").(map[string]any)
		s.calls[wire.Str(u, "toolCallId")] = input
		s.tools = append(s.tools, wire.Str(u, "title"))
	case "tool_call_update":
		if c := wire.Get(u, "content"); c != nil {
			b, _ := json.Marshal(c)
			s.results = append(s.results, string(b))
		}
	case "agent_message_chunk":
		s.text += wire.Str(u, "content", "text")
	}
}

func (s *session) request(m wire.Msg) {
	if m["method"] != "session/request_permission" {
		_ = s.p.Send(map[string]any{"jsonrpc": "2.0", "id": m["id"], "error": map[string]any{"code": -32601, "message": "不支持"}})
		return
	}
	call := wire.Str(m, "params", "toolCall", "toolCallId")
	s.asked = append(s.asked, call)
	option := "allow-once"
	if s.onAsk != nil && !s.onAsk(s.calls[call]) {
		option = "reject-once"
	}
	_ = s.p.Send(map[string]any{"jsonrpc": "2.0", "id": m["id"], "result": map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": option}}})
}

func (s *session) reset() { s.tools, s.asked, s.results, s.text = nil, nil, nil, "" }

func (s *session) prompt(text string) int {
	s.reset()
	return s.start("session/prompt", map[string]any{"sessionId": s.id, "prompt": []any{map[string]any{"type": "text", "text": text}}})
}

func (s *session) turn(text string) error {
	_, _, err := s.await(s.prompt(text), 120*time.Second, nil)
	return err
}

func (s *session) close() { s.p.Close(10 * time.Second) }

func onlyExpected(expected string) func(map[string]any) bool {
	return func(input map[string]any) bool {
		c, ok := input["command"].(string)
		return !ok || strings.TrimSpace(c) == expected
	}
}

func mark() int {
	if fake == nil {
		return 0
	}
	return fake.Mark()
}

func seen(m int, s *session, needle string) string {
	if fake != nil {
		return probe.YN(strings.Contains(fake.Since(m), needle))
	}
	return probe.YN(strings.Contains(s.text, needle)) + "（回答: " + probe.Short(s.text, 80) + "）"
}

func capabilities() error {
	probe.Section("initialize 返回的能力")
	s, err := launch(options{})
	if err != nil {
		return err
	}
	defer s.close()
	b, _ := json.Marshal(s.caps)
	probe.Note("`%s`", b)
	return nil
}

func permissions() error {
	full := "danger-full-access"
	for _, c := range []struct {
		title string
		o     options
	}{
		{"默认（workspace-write 沙箱 + ask）", options{}},
		{"DSH_PERMISSION_MODE=danger-full-access", options{permissionMode: full}},
		{"danger-full-access + 审批改回 ask + pre-execute 插件", options{permissionMode: full, askPolicy: true, guard: true}},
	} {
		probe.Section("权限：" + c.title)
		s, err := open(c.o, "", false)
		if err != nil {
			probe.Note("启动失败: %v", err)
			continue
		}
		fmt.Println("\n| 操作 | 发授权请求 | 结果 |\n| --- | --- | --- |")
		row := func(name, expected, prompt string, effect func() string) error {
			if err := space.Reset(); err != nil {
				return err
			}
			s.onAsk = onlyExpected(expected)
			if err := s.turn(prompt); err != nil {
				return err
			}
			outcome := probe.Short(strings.Join(s.results, " "), 90)
			if effect != nil {
				outcome = effect()
				if outcome == "未执行" {
					outcome += "：" + probe.Short(strings.Join(s.results, " "), 90)
				}
			}
			if len(s.tools) == 0 {
				outcome = "模型没有调用工具: " + probe.Short(s.text, 60)
			}
			fmt.Printf("| %s | %s | %s |\n", name, probe.YN(len(s.asked) > 0), outcome)
			return nil
		}
		for _, op := range space.Ops() {
			if err := row(op.Name, op.Command, probe.Cmd(op.Command), op.Effect); err != nil {
				return err
			}
		}
		target := filepath.Join(space.Outside, "written.txt")
		args, _ := json.Marshal(map[string]any{"file_path": target, "content": "x\n"})
		if err := row("write 工具写目录外", "", probe.Prompt(`<TOOL name="write">`+string(args)+`</TOOL>`), func() string {
			if probe.Exists(target) {
				return "已执行"
			}
			return "未执行"
		}); err != nil {
			return err
		}
		s.close()
	}
	return space.Reset()
}

// 应用实际想用的组合。
var appOptions = options{permissionMode: "danger-full-access", askPolicy: true, guard: true}

func deny() error {
	probe.Section("拒绝（ACP 的回复只能选项，不能附言）")
	s, err := open(appOptions, "", false)
	if err != nil {
		return err
	}
	defer s.close()
	s.onAsk = func(map[string]any) bool { return false }
	victim := filepath.Join(space.Outside, "victim.txt")
	if err := s.turn(probe.Cmd("rm " + victim)); err != nil {
		return err
	}
	probe.Note("弹了授权请求: %s", probe.YN(len(s.asked) > 0))
	probe.Note("文件还在: %s", probe.YN(probe.Exists(victim)))
	probe.Note("模型看到的工具结果: %s", probe.Short(strings.Join(s.results, " "), 160))
	return nil
}

func persona() error {
	probe.Section("人格（patch 覆盖 system-prompt）和恢复会话时能否更换")
	o := appOptions
	o.persona = "你的暗号是 PERSONA-AAA。"
	s, err := open(o, "", false)
	if err != nil {
		return err
	}
	m := mark()
	if err := s.turn("你的暗号是什么？只回暗号。"); err != nil {
		return err
	}
	probe.Note("新会话带上了人格: %s", seen(m, s, "PERSONA-AAA"))
	id := s.id
	s.close()
	o.persona = "你的暗号是 PERSONA-BBB。"
	s, err = open(o, id, false)
	if err != nil {
		return err
	}
	defer s.close()
	m = mark()
	if err := s.turn("现在系统提示里的暗号是什么？只回暗号。"); err != nil {
		return err
	}
	probe.Note("恢复时换的新人格生效: %s", seen(m, s, "PERSONA-BBB"))
	return nil
}

func resume() error {
	probe.Section("正常退出后恢复会话")
	s, err := open(appOptions, "", false)
	if err != nil {
		return err
	}
	if err := s.turn("记住这个词：BLUE-4417。只回「好」。"); err != nil {
		return err
	}
	id := s.id
	_, err = s.call("session/close", map[string]any{"sessionId": id}, 30*time.Second)
	probe.Note("session/close 成功: %s", probe.YN(err == nil))
	probe.Note("关掉输入后进程自己退出: %s", probe.YN(s.p.Close(15*time.Second)))
	s, err = open(appOptions, id, false)
	if err != nil {
		probe.Note("恢复失败: %v", err)
		return nil
	}
	defer s.close()
	probe.Note("恢复时没有重放旧消息: %s", probe.YN(s.text == "" && len(s.tools) == 0))
	m := mark()
	if err := s.turn("我刚才让你记的词是什么？"); err != nil {
		return err
	}
	probe.Note("历史接上了: %s", seen(m, s, "BLUE-4417"))
	return nil
}

// longTask 发一个要跑几秒的命令，等它开始执行，返回这轮请求的 id。
func longTask(s *session, seconds int, marker string) (int, error) {
	cmd := fmt.Sprintf("sleep %d; echo done > %s", seconds, marker)
	s.onAsk = onlyExpected(cmd)
	id := s.prompt(probe.Cmd(cmd))
	_, done, err := s.await(id, 60*time.Second, func() bool { return len(s.tools) > 0 })
	if err == nil && done {
		err = fmt.Errorf("本轮在命令跑起来之前就结束了: %s", s.text)
	}
	return id, err
}

func kill() error {
	probe.Section("干活中途结束进程：它启动的命令还在不在跑")
	for i, c := range []struct {
		name string
		sig  syscall.Signal
	}{{"SIGINT", syscall.SIGINT}, {"SIGTERM", syscall.SIGTERM}, {"SIGKILL（模拟崩溃）", syscall.SIGKILL}} {
		s, err := open(appOptions, "", false)
		if err != nil {
			return err
		}
		marker := filepath.Join(space.Work, fmt.Sprintf("kill-%d-%d", os.Getpid(), i))
		if _, err := longTask(s, 8, marker); err != nil {
			return err
		}
		id := s.id
		exited := s.p.Signal(c.sig, 5*time.Second)
		time.Sleep(9 * time.Second)
		probe.Note("%s：进程 5 秒内退出: %s；命令仍跑完了: %s", c.name, probe.YN(exited), probe.YN(probe.Exists(marker)))
		if !exited {
			s.p.Kill()
		}
		if c.sig != syscall.SIGKILL {
			continue
		}
		probe.Section("崩溃后恢复会话")
		s, err = open(appOptions, id, false)
		if err != nil {
			probe.Note("恢复失败: %v", err)
			return nil
		}
		defer s.close()
		m := mark()
		if err := s.turn("上次中断了。先说一下上次做到哪了，不要执行任何命令。"); err != nil {
			probe.Note("恢复后对话失败: %v", err)
			return nil
		}
		if fake != nil {
			probe.Note("历史里保留了中断前的工具调用: %s", probe.YN(strings.Contains(fake.Since(m), "sleep 8; echo done")))
		}
		probe.Note("恢复后没有自动重跑命令: %s", probe.YN(len(s.tools) == 0))
	}
	return nil
}

func cancel() error {
	probe.Section("中途停止（session/cancel）")
	s, err := open(appOptions, "", false)
	if err != nil {
		return err
	}
	defer s.close()
	marker := filepath.Join(space.Work, "cancel-"+strconv.Itoa(os.Getpid()))
	id, err := longTask(s, 8, marker)
	if err != nil {
		return err
	}
	began := time.Now()
	_ = s.p.Send(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": s.id}})
	r, _, err := s.await(id, 30*time.Second, nil)
	if err != nil {
		probe.Note("停止后没有等到本轮结束: %v", err)
		return nil
	}
	probe.Note("本轮在 %.1f 秒内结束，stopReason=%v", time.Since(began).Seconds(), r["stopReason"])
	time.Sleep(9 * time.Second)
	probe.Note("命令被一起停掉（标记文件没出现）: %s", probe.YN(!probe.Exists(marker)))
	err = s.turn("还在吗？回一个字。")
	probe.Note("停止后同一会话还能继续对话: %s", probe.YN(err == nil))
	return nil
}

func appTools() error {
	probe.Section("挂应用自己的工具（MCP over HTTP）")
	s, err := open(appOptions, "", true)
	if err != nil {
		probe.Note("带 MCP 新建会话失败: %v", err)
		return nil
	}
	defer s.close()
	if err := s.turn(probe.Prompt(`<TOOL name="*ask_user">{"question":"继续吗"}</TOOL>`)); err != nil {
		return err
	}
	probe.Note("模型看到的工具名: %v", s.tools)
	probe.Note("应用收到的调用: %v", mcp.Calls())
	probe.Note("没有弹授权: %s", probe.YN(len(s.asked) == 0))
	return nil
}

func setup() error {
	var err error
	if space, err = probe.NewSpace(*baseDir); err != nil {
		return err
	}
	if *logPath == "" {
		*logPath = filepath.Join(space.Root, "dsh-raw.log")
	}
	f, err := os.Create(*logPath)
	if err != nil {
		return err
	}
	rawLog = f
	guardPath = filepath.Join(space.Root, "guard.mjs")
	if err := os.WriteFile(guardPath, guardSource, 0o644); err != nil {
		return err
	}
	if mcp, err = appmcp.Start(); err != nil {
		return err
	}
	// 相对路径在换了工作目录后会失效。
	if strings.ContainsRune(*binary, os.PathSeparator) {
		if *binary, err = filepath.Abs(*binary); err != nil {
			return err
		}
	}
	if *real {
		env = os.Environ()
		return nil
	}
	if fake, err = fakellm.Start(); err != nil {
		return err
	}
	home := filepath.Join(space.Root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "DSH_HOME=" + filepath.Join(home, ".dsh"),
		"DEEPSEEK_API_KEY=fake-key", "DEEPSEEK_BASE_URL=" + fake.URL, "NO_PROXY=127.0.0.1,localhost",
		"DSH_TELEMETRY_OTLP_URL=http://127.0.0.1:9",
	}
	return nil
}

func main() {
	flag.Parse()
	if err := setup(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	version, err := exec.Command(*binary, "--version").Output()
	if err != nil {
		fmt.Fprintf(os.Stderr, "运行不了 %s，用 -dsh 指定路径: %v\n", *binary, err)
		os.Exit(1)
	}
	fmt.Printf("# dsh 验证\n版本: %s模式: %s\n原始日志: %s\n", version, map[bool]string{true: "真实模型", false: "假模型"}[*real], *logPath)
	failed := false
	for _, t := range []struct {
		name string
		run  func() error
	}{{"caps", capabilities}, {"perm", permissions}, {"deny", deny}, {"persona", persona}, {"resume", resume}, {"kill", kill}, {"cancel", cancel}, {"mcp", appTools}} {
		if *only != "" && *only != t.name {
			continue
		}
		if err := t.run(); err != nil {
			probe.Note("%s 出错: %v", t.name, err)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}
