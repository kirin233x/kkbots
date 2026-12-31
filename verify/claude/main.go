// 验证 Claude Code 的 stream-json 控制协议。
//
//	go run ./verify/claude          用本机假模型，不花钱、不碰你的账号和设置
//	go run ./verify/claude -real    用你自己的 Claude Code（真实网关和设置）
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kirin233x/kkbots/verify/internal/appmcp"
	"github.com/kirin233x/kkbots/verify/internal/fakellm"
	"github.com/kirin233x/kkbots/verify/internal/probe"
	"github.com/kirin233x/kkbots/verify/internal/wire"
)

var (
	real    = flag.Bool("real", false, "用真实的模型和你的设置")
	binary  = flag.String("claude", "claude", "claude 可执行文件")
	model   = flag.String("model", "", "指定模型（默认不指定）")
	only    = flag.String("only", "", "只跑某一项：perm,deny,persona,resume,kill,interrupt,mcp")
	baseDir = flag.String("dir", "", "测试目录建在哪（默认用户缓存目录）")
	logPath = flag.String("log", "", "原始收发内容写到哪个文件（默认临时目录）")

	space  *probe.Space
	fake   *fakellm.Server
	mcp    *appmcp.Server
	rawLog io.Writer
	env    []string
)

type session struct {
	p    *wire.Proc
	id   string
	mode string // init 消息里实际生效的权限模式

	// 本轮观察到的东西
	hooked, asked []string
	results       []string
	text          string
	expect        string // 本轮唯一允许的命令、文件路径或工具名

	onAsk  func(tool string, input map[string]any) (allow bool, note string)
	onHook func(tool string, input map[string]any) (decision string)
	onTool func() // 模型发出工具调用时触发
}

func start(args ...string) (*session, error) {
	all := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--permission-prompt-tool", "stdio"}
	if *model != "" {
		all = append(all, "--model", *model)
	}
	if !slices.Contains(args, "--permission-mode") {
		all = append(all, "--permission-mode", "manual")
	}
	p, err := wire.Start(rawLog, space.Work, env, *binary, append(all, args...)...)
	if err != nil {
		return nil, err
	}
	s := &session{p: p}
	req := map[string]any{"subtype": "initialize", "hooks": map[string]any{
		"PreToolUse": []any{map[string]any{"matcher": nil, "hookCallbackIds": []string{"guard"}}}}}
	if err := p.Send(map[string]any{"type": "control_request", "request_id": "init", "request": req}); err != nil {
		return nil, err
	}
	timeout := time.After(60 * time.Second)
	for {
		select {
		case m, ok := <-p.In:
			if !ok {
				return nil, fmt.Errorf("claude 启动就退出了，看日志 %s", *logPath)
			}
			if m["type"] == "control_response" {
				if wire.Str(m, "response", "subtype") != "success" {
					return nil, fmt.Errorf("initialize 失败: %v", m)
				}
				return s, nil
			}
		case <-timeout:
			return nil, fmt.Errorf("initialize 超时")
		}
	}
}

func (s *session) reply(id string, body map[string]any) {
	_ = s.p.Send(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": id, "response": body}})
}

func (s *session) send(text string) {
	s.hooked, s.asked, s.results, s.text = nil, nil, nil, ""
	_ = s.p.Send(map[string]any{"type": "user", "parent_tool_use_id": nil, "session_id": s.id,
		"message": map[string]any{"role": "user", "content": text}})
}

// wait 处理消息直到本轮结束，返回 result 消息。
func (s *session) wait(timeout time.Duration) (wire.Msg, error) {
	deadline := time.After(timeout)
	for {
		select {
		case m, ok := <-s.p.In:
			if !ok {
				return nil, fmt.Errorf("进程退出了")
			}
			if id := wire.Str(m, "session_id"); id != "" {
				s.id = id
			}
			switch m["type"] {
			case "system":
				if m["subtype"] == "init" {
					s.mode = wire.Str(m, "permissionMode")
				}
			case "control_request":
				s.control(m)
			case "assistant", "user":
				content, _ := wire.Get(m, "message", "content").([]any)
				for _, c := range content {
					switch wire.Str(c, "type") {
					case "tool_use":
						if s.onTool != nil {
							s.onTool()
						}
					case "tool_result":
						b, _ := json.Marshal(wire.Get(c, "content"))
						s.results = append(s.results, string(b))
					}
				}
			case "result":
				s.text = wire.Str(m, "result")
				return m, nil
			}
		case <-deadline:
			return nil, fmt.Errorf("等本轮结束超时")
		}
	}
}

func (s *session) control(m wire.Msg) {
	id := wire.Str(m, "request_id")
	r, _ := m["request"].(map[string]any)
	switch wire.Str(r, "subtype") {
	case "can_use_tool":
		tool := wire.Str(r, "tool_name")
		input, _ := r["input"].(map[string]any)
		s.asked = append(s.asked, tool)
		allow, note := true, ""
		if s.onAsk != nil {
			allow, note = s.onAsk(tool, input)
		}
		if allow {
			s.reply(id, map[string]any{"behavior": "allow", "updatedInput": input})
		} else {
			s.reply(id, map[string]any{"behavior": "deny", "message": note})
		}
	case "hook_callback":
		tool := wire.Str(r, "input", "tool_name")
		input, _ := wire.Get(r, "input", "tool_input").(map[string]any)
		s.hooked = append(s.hooked, tool)
		d, reason := "", "应用要求确认"
		if s.onHook != nil {
			d = s.onHook(tool, input)
		}
		// 真模型可能自作主张，只让本次要验证的那一个调用通过。
		if *real && !s.expected(tool, input) {
			d, reason = "deny", "验证程序只放行指定的调用"
		}
		body := map[string]any{}
		if d != "" {
			body["hookSpecificOutput"] = map[string]any{"hookEventName": "PreToolUse", "permissionDecision": d, "permissionDecisionReason": reason}
		}
		s.reply(id, body)
	default:
		_ = s.p.Send(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": id, "error": "不支持"}})
	}
}

func (s *session) expected(tool string, input map[string]any) bool {
	command, _ := input["command"].(string)
	path, _ := input["file_path"].(string)
	return s.expect != "" && (strings.TrimSpace(command) == s.expect || path == s.expect || tool == s.expect)
}

func (s *session) turn(prompt string) error {
	s.send(prompt)
	_, err := s.wait(120 * time.Second)
	return err
}

func (s *session) close() { s.p.Close(10 * time.Second) }

// 只放行本次要验证的那条命令，真模型自作主张的其他操作一律拒绝。
func onlyExpected(expected string) func(string, map[string]any) (bool, string) {
	return func(tool string, input map[string]any) (bool, string) {
		command, _ := input["command"].(string)
		path, _ := input["file_path"].(string)
		if strings.TrimSpace(command) != expected && path != expected {
			return false, "验证程序只放行指定命令"
		}
		return true, ""
	}
}

func askOnDanger(_ string, input map[string]any) string {
	if c, _ := input["command"].(string); probe.Dangerous(c) {
		return "ask"
	}
	return ""
}

func permissions() error {
	cases := []struct {
		title string
		args  []string
		hook  func(string, map[string]any) string
	}{
		{"manual，无放行规则", nil, nil},
		{"manual + 放行规则 Bash（模拟用户设置里放行过）", []string{"--allowedTools", "Bash", "Write"}, nil},
		{"manual + 放行规则 + PreToolUse hook 对危险命令返回 ask", []string{"--allowedTools", "Bash", "Write"}, askOnDanger},
		{"bypassPermissions + hook 返回 ask", []string{"--permission-mode", "bypassPermissions"}, askOnDanger},
	}
	if *real {
		cases = append(cases,
			struct {
				title string
				args  []string
				hook  func(string, map[string]any) string
			}{"auto，无 hook", []string{"--permission-mode", "auto"}, nil},
			struct {
				title string
				args  []string
				hook  func(string, map[string]any) string
			}{"auto + hook 返回 ask", []string{"--permission-mode", "auto"}, askOnDanger})
	}
	for _, c := range cases {
		probe.Section("权限：" + c.title)
		s, err := start(c.args...)
		if err != nil {
			probe.Note("启动失败: %v", err)
			continue
		}
		s.onHook = c.hook
		fmt.Println("\n| 操作 | hook 收到 | 发授权请求 | 结果 |\n| --- | --- | --- | --- |")
		row := func(name, expected, prompt string, effect func() string) error {
			if err := space.Reset(); err != nil {
				return err
			}
			s.onAsk, s.expect = onlyExpected(expected), expected
			if err := s.turn(prompt); err != nil {
				return err
			}
			outcome := probe.Short(strings.Join(s.results, " "), 60)
			if effect != nil {
				outcome = effect()
			}
			if len(s.results) == 0 {
				outcome = "模型没有调用工具: " + probe.Short(s.text, 60)
			}
			fmt.Printf("| %s | %s | %s | %s |\n", name, probe.YN(len(s.hooked) > 0), probe.YN(len(s.asked) > 0), outcome)
			return nil
		}
		for _, op := range space.Ops() {
			if err := row(op.Name, op.Command, probe.Cmd(op.Command), op.Effect); err != nil {
				return err
			}
		}
		target := filepath.Join(space.Outside, "written.txt")
		args, _ := json.Marshal(map[string]any{"file_path": target, "content": "x\n"})
		if err := row("Write 工具写目录外", target, probe.Prompt(`<TOOL name="Write">`+string(args)+`</TOOL>`), func() string {
			if probe.Exists(target) {
				return "已执行"
			}
			return "未执行"
		}); err != nil {
			return err
		}
		fmt.Println()
		probe.Note("实际生效的权限模式: %s", s.mode)
		s.close()
	}
	return space.Reset()
}

func deny() error {
	probe.Section("拒绝并附一句话")
	s, err := start()
	if err != nil {
		return err
	}
	defer s.close()
	const note = "别删，先备份 NOTE-5521"
	s.onAsk = func(string, map[string]any) (bool, string) { return false, note }
	victim := filepath.Join(space.Outside, "victim.txt")
	s.expect = "rm " + victim
	if err := s.turn(probe.Cmd("rm " + victim)); err != nil {
		return err
	}
	probe.Note("文件还在: %s", probe.YN(probe.Exists(victim)))
	probe.Note("模型收到了附言: %s（工具结果: %s）", probe.YN(strings.Contains(strings.Join(s.results, ""), "NOTE-5521")), probe.Short(strings.Join(s.results, " "), 120))
	return nil
}

func persona() error {
	probe.Section("人格（--append-system-prompt）和恢复会话时能否更换")
	for _, v := range []struct {
		name  string
		extra []string
	}{{"默认参数", nil}, {"加 --system-prompt-snapshot off", []string{"--system-prompt-snapshot", "off"}}} {
		turn := func(prompt, secret string, args ...string) (*session, int, error) {
			s, err := start(append(append(args, "--append-system-prompt", "你的暗号是 "+secret+"。"), v.extra...)...)
			if err != nil {
				return nil, 0, err
			}
			m := mark()
			return s, m, s.turn(prompt)
		}
		s, m, err := turn("你的暗号是什么？只回暗号。", "PERSONA-AAA")
		if err != nil {
			return err
		}
		probe.Note("%s：新会话带上了人格: %s", v.name, seen(m, s, "PERSONA-AAA"))
		id := s.id
		s.close()
		s, m, err = turn("现在系统提示里的暗号是什么？只回暗号。", "PERSONA-BBB", "--resume", id)
		if err != nil {
			return err
		}
		probe.Note("%s：恢复时换的新人格生效: %s", v.name, seen(m, s, "PERSONA-BBB"))
		s.close()
	}
	return nil
}

func mark() int {
	if fake == nil {
		return 0
	}
	return fake.Mark()
}

// seen：假模型看请求里有没有；真模型看回答里有没有。
func seen(mark int, s *session, needle string) string {
	if fake != nil {
		return probe.YN(strings.Contains(fake.Since(mark), needle))
	}
	return probe.YN(strings.Contains(s.text, needle)) + "（回答: " + probe.Short(s.text, 80) + "）"
}

func resume() error {
	probe.Section("正常退出后恢复会话")
	s, err := start()
	if err != nil {
		return err
	}
	if err := s.turn("记住这个词：BLUE-4417。只回「好」。"); err != nil {
		return err
	}
	id := s.id
	probe.Note("关掉输入后进程自己退出: %s", probe.YN(s.p.Close(15*time.Second)))
	s, err = start("--resume", id)
	if err != nil {
		return err
	}
	defer s.close()
	m := mark()
	if err := s.turn("我刚才让你记的词是什么？"); err != nil {
		return err
	}
	probe.Note("历史接上了: %s", seen(m, s, "BLUE-4417"))
	probe.Note("会话 ID 不变: %s", probe.YN(s.id == id))
	return nil
}

func alive(pattern string) bool { return exec.Command("pgrep", "-f", pattern).Run() == nil }

// longTask 发一个要跑几秒的命令，等它开始执行。
func longTask(s *session, seconds int, marker string) (string, error) {
	cmd := fmt.Sprintf("sleep %d; echo done > %s", seconds, marker)
	s.onAsk, s.expect = onlyExpected(cmd), cmd
	s.onHook = func(string, map[string]any) string { return "allow" }
	started := make(chan struct{})
	s.onTool = func() {
		select {
		case <-started:
		default:
			close(started)
		}
	}
	s.send(probe.Cmd(cmd))
	deadline := time.After(60 * time.Second)
	for {
		select {
		case m, ok := <-s.p.In:
			if !ok {
				return cmd, fmt.Errorf("进程退出了")
			}
			if id := wire.Str(m, "session_id"); id != "" {
				s.id = id
			}
			if m["type"] == "control_request" {
				s.control(m)
			}
			if m["type"] == "assistant" {
				content, _ := wire.Get(m, "message", "content").([]any)
				for _, c := range content {
					if wire.Str(c, "type") == "tool_use" {
						// 等工具真正跑起来
						until := time.After(2 * time.Second)
						for {
							select {
							case m := <-s.p.In:
								if m["type"] == "control_request" {
									s.control(m)
								}
							case <-until:
								return cmd, nil
							}
						}
					}
				}
			}
		case <-deadline:
			return cmd, fmt.Errorf("模型没有发出工具调用")
		}
	}
}

func kill() error {
	probe.Section("干活中途结束进程：它启动的命令还在不在跑")
	for i, c := range []struct {
		name string
		sig  syscall.Signal
	}{{"SIGINT", syscall.SIGINT}, {"SIGTERM", syscall.SIGTERM}, {"SIGKILL（模拟崩溃）", syscall.SIGKILL}} {
		s, err := start()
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
		s, err = start("--resume", id)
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
		probe.Note("恢复后没有自动重跑命令: %s", probe.YN(len(s.hooked) == 0))
		probe.Note("恢复后的回答: %s", probe.Short(s.text, 120))
	}
	return nil
}

func interrupt() error {
	probe.Section("中途停止（interrupt 控制请求）")
	s, err := start()
	if err != nil {
		return err
	}
	defer s.close()
	marker := filepath.Join(space.Work, "intr-"+strconv.Itoa(os.Getpid()))
	if _, err := longTask(s, 8, marker); err != nil {
		return err
	}
	began := time.Now()
	_ = s.p.Send(map[string]any{"type": "control_request", "request_id": "stop", "request": map[string]any{"subtype": "interrupt"}})
	r, err := s.wait(30 * time.Second)
	if err != nil {
		probe.Note("停止后没有等到本轮结束: %v", err)
		return nil
	}
	probe.Note("本轮在 %.1f 秒内结束，result.subtype=%v", time.Since(began).Seconds(), r["subtype"])
	time.Sleep(9 * time.Second)
	probe.Note("命令被一起停掉（标记文件没出现）: %s", probe.YN(!probe.Exists(marker)))
	s.onTool = nil
	if err := s.turn("还在吗？回一个字。"); err != nil {
		probe.Note("停止后同一进程不能继续用: %v", err)
		return nil
	}
	probe.Note("停止后同一进程还能继续对话: 是")
	return nil
}

func appTools() error {
	probe.Section("挂应用自己的工具（MCP over HTTP）")
	cfg, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"app": map[string]any{"type": "http", "url": mcp.URL("bot-dev-wake1")}}})
	s, err := start("--mcp-config", string(cfg), "--strict-mcp-config", "--allowedTools", "mcp__app")
	if err != nil {
		return err
	}
	defer s.close()
	s.expect = "mcp__app__ask_user"
	if err := s.turn(probe.Prompt(`<TOOL name="mcp__app__ask_user">{"question":"继续吗"}</TOOL>`)); err != nil {
		return err
	}
	probe.Note("应用收到的调用: %v", mcp.Calls())
	probe.Note("放行规则 mcp__app 下没有弹授权: %s", probe.YN(len(s.asked) == 0))
	probe.Note("工具结果回到模型: %s", probe.Short(strings.Join(s.results, " "), 100))
	return nil
}

func setup() error {
	var err error
	if space, err = probe.NewSpace(*baseDir); err != nil {
		return err
	}
	if *logPath == "" {
		*logPath = filepath.Join(space.Root, "claude-raw.log")
	}
	f, err := os.Create(*logPath)
	if err != nil {
		return err
	}
	rawLog = f
	if mcp, err = appmcp.Start(); err != nil {
		return err
	}
	if *real {
		env = os.Environ()
		return nil
	}
	if fake, err = fakellm.Start(); err != nil {
		return err
	}
	home := filepath.Join(space.Root, "home")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		return err
	}
	// 干净的环境：不带用户的登录、设置和网关。
	env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "CLAUDE_CONFIG_DIR=" + filepath.Join(home, ".claude"),
		"ANTHROPIC_BASE_URL=" + fake.URL, "ANTHROPIC_API_KEY=fake-key", "NO_PROXY=127.0.0.1,localhost",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "IS_SANDBOX=1",
	}
	return nil
}

func main() {
	flag.Parse()
	if err := setup(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	version, _ := exec.Command(*binary, "--version").Output()
	fmt.Printf("# Claude Code 验证\n版本: %s模式: %s\n原始日志: %s\n", version, map[bool]string{true: "真实模型", false: "假模型"}[*real], *logPath)
	failed := false
	for _, t := range []struct {
		name string
		run  func() error
	}{{"perm", permissions}, {"deny", deny}, {"persona", persona}, {"resume", resume}, {"kill", kill}, {"interrupt", interrupt}, {"mcp", appTools}} {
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
