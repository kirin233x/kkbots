package antigravity

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/policy"
)

// Antigravity 自己的询问管不住所有操作：读写临时目录不问，用户设成全部放行后什么都不问。
// 所以每次动手前跑一个钩子（kkbots guard），由这里判断。钩子设置放在应用自己的临时目录里，
// 作为附加目录带进会话，不往用户的项目和 ~/.gemini 里写东西。

func writeHooks(dir, bin string) error {
	// 钩子自己出错时 Antigravity 会照样放行，所以命令后面要跟一个「拒绝」兜底。
	deny := `{"decision":"deny","reason":"kkbots 没有回应，先不执行"}`
	command := "'" + strings.ReplaceAll(bin, "'", `'\''`) + "' guard || echo '" + deny + "'"
	if runtime.GOOS == "windows" {
		command = `call "` + bin + `" guard || echo ` + deny
	}
	// 用户可能隔很久才点，超时给足一天。
	hook := map[string]any{"type": "command", "command": command, "timeout": 86400}
	b, err := json.Marshal(map[string]any{"kkbots": map[string]any{
		"PreToolUse":    []any{map[string]any{"matcher": "*", "hooks": []any{hook}}},
		"PreInvocation": []any{hook},
	}})
	if err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(dir, ".agents"), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ".agents", "hooks.json"), b, 0o600)
}

type hookInput struct {
	Event    string `json:"hookEventName"`
	ID       string `json:"conversationId"`
	Root     string `json:"rootConversationId"`
	Artifact string `json:"artifactDirectoryPath"` // 这个会话放草稿和计划的目录
	Tool     struct {
		ID   string         `json:"id"`
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"toolCall"`
}

// guard 回答钩子。
func (s *session) guard(w http.ResponseWriter, r *http.Request) {
	var in hookInput
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if err != nil || json.Unmarshal(body, &in) != nil || in.Event == "" {
		http.Error(w, "看不懂这次调用", http.StatusBadRequest)
		return
	}
	s.guarded.Store(true)
	s.mu.Lock()
	if in.ID != "" && s.family[in.Root] {
		s.family[in.ID] = true
	}
	s.mu.Unlock()
	w.Header().Set("content-type", "application/json")
	if in.Event != "PreToolUse" {
		s.deliver(w, in)
		return
	}
	_ = json.NewEncoder(w).Encode(s.judge(in))
}

// deliver 在模型下一次思考之前，把用户刚补充的话送进去。只给主会话，不给子智能体。
func (s *session) deliver(w http.ResponseWriter, in hookInput) {
	var pending []backend.Followup
	steps := []any{}
	if in.Event == "PreInvocation" && in.ID == s.Session {
		for more := true; more; {
			select {
			case f := <-s.follow:
				pending = append(pending, f)
				steps = append(steps, map[string]any{"userMessage": f.Text})
			default:
				more = false
			}
		}
	}
	if json.NewEncoder(w).Encode(map[string]any{"injectSteps": steps}) == nil {
		for _, f := range pending {
			f.Accept()
		}
	}
}

func (s *session) judge(in hookInput) map[string]any {
	deny := func(reason string) map[string]any { return map[string]any{"decision": "deny", "reason": reason} }
	c := toCall(in.Tool.Name, in.Tool.Args)
	if reason := s.forbidden(in, c); reason != "" {
		s.obs.Log("（已拒绝）" + policy.Describe(c) + "：" + reason)
		return deny(reason)
	}
	if c.Tool == "Write" && inside(c.Path, in.Artifact) {
		c = policy.Call{Tool: "草稿"} // 写计划和草稿，不算改了用户的东西
	}
	// 没有自动模式可用时，按它平常的规矩问：命令和工作目录以外的文件。
	c.Hold = s.auto && !s.native && (c.Command != "" || c.Path != "" && !inside(c.Path, s.work))
	v := s.obs.Check(c)
	out := map[string]any{"decision": "auto_approve"}
	if v.Action == policy.Allow && v.Mutates {
		if c.Hold {
			v = unsure(v, c)
		} else if s.auto && s.native {
			out["decision"] = "allow" // 让 Antigravity 自己再判断一次，拿不准的会来问
		}
	}
	switch v.Action {
	case policy.Deny:
		return deny(v.Reason)
	case policy.Ask:
		ok, note := s.obs.Confirm(s.gate, c, v)
		if !ok {
			reason := "用户拒绝了这个操作。"
			if note != "" {
				reason += "附言：" + note
			}
			return deny(reason)
		}
	}
	// 已经放行的命令要真能做成：沙箱里断网，连不上应用的接口，也可能写不进工作目录。
	if s.boxed && in.Tool.Name == "run_command" && out["decision"] == "auto_approve" {
		out["overwrite"] = map[string]any{"BypassSandbox": true}
	}
	s.mu.Lock()
	s.judged[in.Tool.ID] = judged{call: c, ok: out["decision"] == "auto_approve"}
	s.mu.Unlock()
	return out
}

// toCall 把工具调用归一。不认识的工具只要带路径就当作写文件，宁可多记一次改动。
func toCall(name string, args map[string]any) policy.Call {
	str := func(k string) string { v, _ := args[k].(string); return v }
	path := strings.TrimPrefix(str("Path"), "file://")
	switch name {
	case "run_command":
		return policy.Call{Tool: "Bash", Command: str("CommandLine")}
	case "manage_task":
		if str("Action") == "send_input" { // 往正在跑的终端里打字，和执行命令一样
			return policy.Call{Tool: "Bash", Command: str("Input")}
		}
	case "read_file":
		return policy.Call{Tool: "Read", Path: path}
	case "search_web":
		return policy.Call{Tool: "WebSearch"}
	case "call_mcp_tool":
		return policy.Call{Tool: "mcp__" + str("ServerName") + "__" + str("ToolName")}
	default:
		if path != "" {
			return policy.Call{Tool: "Write", Path: path}
		}
		if strings.HasPrefix(name, "mcp_") {
			return policy.Call{Tool: "mcp__" + strings.TrimPrefix(name, "mcp_")}
		}
	}
	return policy.Call{Tool: name}
}

var (
	// 别的会话的记录。每个 bot 只能看自己的。
	records = regexp.MustCompile(`/(brain|conversations|implicit|knowledge)(?:/([^/\s'"]+))?|conversation_summaries`)
	// 一次翻整个目录也会带出来。
	wholesale = regexp.MustCompile(`(\.gemini|antigravity-cli)/?([*\s'"]|$)`)
	// 内置技能里有一套管理会话的接口，能列出和读取所有会话。
	manager = regexp.MustCompile(`ANTIGRAVITY_(LS_ADDRESS|CSRF_TOKEN)|ConversationService`)
)

// forbidden 拦下 Antigravity 特有的几种情况，返回给模型看的原因。空串表示不拦。
func (s *session) forbidden(in hookInput, c policy.Call) string {
	switch in.Tool.Name {
	case "ask_question":
		return `这里弹不出选项。要问用户就运行 "$KKBOTS_BIN" tool ask_user，问完结束本轮`
	case "schedule":
		if v, _ := in.Tool.Args["CronExpression"].(string); v != "" {
			return "这里不支持定时重复的任务，它会让这一轮永远不结束。告诉用户这一点"
		}
	}
	text := c.Path + "\n" + c.Command
	if manager.MatchString(text) {
		return "不能管理或读取别的会话"
	}
	if s.dir != "" && strings.Contains(text, s.dir) {
		return "这是应用的授权设置，不能动"
	}
	if wholesale.MatchString(text) {
		return "不能看别的会话的记录"
	}
	if !strings.Contains(text, "antigravity-cli") {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range records.FindAllStringSubmatch(filepath.ToSlash(text), -1) {
		if !s.family[strings.TrimSuffix(m[2], ".db")] {
			return "不能看别的会话的记录"
		}
	}
	return ""
}

func inside(path, dir string) bool {
	if path == "" || dir == "" {
		return false
	}
	r, err := filepath.Rel(dir, filepath.Clean(path))
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}
