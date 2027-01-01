package antigravity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/backend/acp"
	"github.com/kirin233x/kkbots/internal/policy"
)

type observer struct {
	checked []policy.Call
	verdict policy.Verdict
	yes     bool
	note    string
}

func (*observer) Session(string) {}
func (*observer) Delta(string)   {}
func (*observer) Reset()         {}
func (*observer) Log(string)     {}
func (o *observer) Check(c policy.Call) policy.Verdict {
	o.checked = append(o.checked, c)
	return o.verdict
}
func (o *observer) Confirm(context.Context, policy.Call, policy.Verdict) (bool, string) {
	return o.yes, o.note
}

const artifact = "/home/u/.gemini/antigravity-cli/brain/me"

func post(t *testing.T, s *session, event, id, root, tool string, args map[string]any) map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"hookEventName": event, "conversationId": id, "rootConversationId": root,
		"artifactDirectoryPath": artifact, "toolCall": map[string]any{"id": "c1", "name": tool, "args": args}})
	w := httptest.NewRecorder()
	s.guard(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(body))))
	out := map[string]any{}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return out
}

func newSession(o *observer, auto bool) *session {
	return &session{Conn: &acp.Conn{Session: "me"}, obs: o, auto: auto, gate: context.Background(), dir: "/tmp/kkbots-agy-1",
		judged: map[string]judged{}, family: map[string]bool{"me": true}}
}

func TestToCall(t *testing.T) {
	for _, x := range []struct {
		name string
		args map[string]any
		want policy.Call
	}{
		{"run_command", map[string]any{"CommandLine": "ls"}, policy.Call{Tool: "Bash", Command: "ls"}},
		{"manage_task", map[string]any{"Action": "send_input", "Input": "rm -rf ~"}, policy.Call{Tool: "Bash", Command: "rm -rf ~"}},
		{"manage_task", map[string]any{"Action": "status"}, policy.Call{Tool: "manage_task"}},
		{"read_file", map[string]any{"Path": "file:///a"}, policy.Call{Tool: "Read", Path: "/a"}},
		{"edit_file", map[string]any{"Path": "/a"}, policy.Call{Tool: "Write", Path: "/a"}},
		{"以后新加的工具", map[string]any{"Path": "/a"}, policy.Call{Tool: "Write", Path: "/a"}},
		{"call_mcp_tool", map[string]any{"ServerName": "s", "ToolName": "t"}, policy.Call{Tool: "mcp__s__t"}},
		{"mcp_s_t", nil, policy.Call{Tool: "mcp__s_t"}},
	} {
		if got := toCall(x.name, x.args); got.Tool != x.want.Tool || got.Command != x.want.Command || got.Path != x.want.Path {
			t.Errorf("%s %v: %+v", x.name, x.args, got)
		}
	}
}

func TestJudge(t *testing.T) {
	command := func(c string) map[string]any { return map[string]any{"CommandLine": c} }
	o := &observer{verdict: policy.Verdict{Action: policy.Allow, Mutates: true}}
	s := newSession(o, false)
	if got := post(t, s, "PreToolUse", "me", "me", "run_command", command("make")); got["decision"] != "auto_approve" || !s.judged["c1"].ok {
		t.Fatal(got)
	}
	// 自动判断，但这个账号没有自动模式：命令要问，工作目录里的文件直接改。
	s.auto, s.work = true, "/work"
	if got := post(t, s, "PreToolUse", "me", "me", "run_command", command("make")); got["decision"] != "deny" {
		t.Fatal("没问就做了", got)
	}
	if got := post(t, s, "PreToolUse", "me", "me", "write_file", map[string]any{"Path": "/work/a"}); got["decision"] != "auto_approve" {
		t.Fatal(got)
	}
	if got := post(t, s, "PreToolUse", "me", "me", "write_file", map[string]any{"Path": "/work/../etc/a"}); got["decision"] != "deny" {
		t.Fatal(got)
	}
	s.native, s.boxed = true, true
	if got := post(t, s, "PreToolUse", "me", "me", "run_command", command("make")); got["decision"] != "allow" || s.judged["c1"].ok {
		t.Fatal("自动判断时要让后端再看一次", got)
	}
	o.verdict.Mutates = false
	if got := post(t, s, "PreToolUse", "me", "me", "run_command", command(`"$KKBOTS_BIN" tool x`)); got["decision"] != "auto_approve" || got["overwrite"] == nil {
		t.Fatal("应用命令要能连本机接口", got)
	}
	o.verdict = policy.Verdict{Action: policy.Deny, Reason: "不行"}
	if got := post(t, s, "PreToolUse", "me", "me", "run_command", command("x")); got["decision"] != "deny" || got["reason"] != "不行" {
		t.Fatal(got)
	}
	o.verdict, o.note = policy.Verdict{Action: policy.Ask}, "先留着"
	if got := post(t, s, "PreToolUse", "me", "me", "run_command", command("x")); got["decision"] != "deny" || !strings.Contains(got["reason"].(string), "先留着") {
		t.Fatal(got)
	}
	o.yes = true
	if got := post(t, s, "PreToolUse", "me", "me", "run_command", command("x")); got["decision"] != "auto_approve" {
		t.Fatal(got)
	}
	o.verdict = policy.Verdict{Action: policy.Allow}
	s.auto = false
	post(t, s, "PreToolUse", "me", "me", "write_file", map[string]any{"Path": artifact + "/plan.md"})
	if c := o.checked[len(o.checked)-1]; c.Path != "" || c.Tool == "Write" {
		t.Fatal("写草稿不算改动", c)
	}
	post(t, s, "PreToolUse", "me", "me", "write_file", map[string]any{"Path": artifact + "/../../../../x"})
	if c := o.checked[len(o.checked)-1]; c.Tool != "Write" {
		t.Fatal("借草稿目录绕出去", c)
	}
}

func TestOtherConversations(t *testing.T) {
	s := newSession(&observer{verdict: policy.Verdict{Action: policy.Allow}}, false)
	run := func(c string) any {
		return post(t, s, "PreToolUse", "me", "me", "run_command", map[string]any{"CommandLine": c})["decision"]
	}
	base := "~/.gemini/antigravity-cli/"
	for _, c := range []string{"cat " + base + "brain/other/x", "ls " + base + "brain", "sqlite3 " + base + "conversations/other.db .dump", "sqlite3 " + base + "conversation_summaries.db .dump",
		"grep -r a ~/.gemini", "cat ~/.gemini/*/brain/*/x", "ls " + base, "cat " + base + "brain/me/a " + base + "brain/other/a", "curl $ANTIGRAVITY_LS_ADDRESS", "rm /tmp/kkbots-agy-1/.agents/hooks.json"} {
		if run(c) != "deny" {
			t.Errorf("没拦住: %s", c)
		}
	}
	for _, c := range []string{"cat " + base + "brain/me/x", "cat " + base + "builtin/skills/theme/SKILL.md", "ls src/knowledge/a", "ls", "cat ~/.gemini/GEMINI.md"} {
		if run(c) == "deny" {
			t.Errorf("不该拦: %s", c)
		}
	}
	// 自己派出去的子智能体，记录可以看。
	if run("cat "+base+"brain/child/x") != "deny" {
		t.Fatal("还不认识它")
	}
	post(t, s, "PreInvocation", "child", "me", "", nil)
	post(t, s, "PreInvocation", "stranger", "someone", "", nil)
	if run("cat "+base+"brain/child/x") == "deny" || run("cat "+base+"brain/stranger/x") != "deny" {
		t.Fatal("子智能体认错了")
	}
}

func TestFollowup(t *testing.T) {
	s := newSession(&observer{}, false)
	if got := post(t, s, "PreInvocation", "me", "me", "", nil); len(got["injectSteps"].([]any)) != 0 {
		t.Fatal(got)
	}
	ch, accepted := make(chan backend.Followup, 2), 0
	s.follow = ch
	for _, text := range []string{"一", "二"} {
		ch <- backend.Followup{Text: text, Accept: func() { accepted++ }}
	}
	post(t, s, "PreInvocation", "child", "me", "", nil)
	if accepted != 0 {
		t.Fatal("补充给了子智能体")
	}
	got, _ := json.Marshal(post(t, s, "PreInvocation", "me", "me", "", nil))
	if string(got) != `{"injectSteps":[{"userMessage":"一"},{"userMessage":"二"}]}` || accepted != 2 {
		t.Fatal(string(got), accepted)
	}
}

// 钩子程序不在、或者连不上应用，都要拒绝。
func TestHookFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("用 sh 跑")
	}
	for _, bin := range []string{"/没有/这个 程序", "/bin/false"} {
		dir := t.TempDir()
		if err := writeHooks(dir, bin); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(dir, ".agents", "hooks.json"))
		if err != nil {
			t.Fatal(err)
		}
		var conf map[string]map[string][]struct {
			Hooks []struct{ Command string }
		}
		if err := json.Unmarshal(b, &conf); err != nil {
			t.Fatal(err)
		}
		c := exec.Command("sh", "-c", conf["kkbots"]["PreToolUse"][0].Hooks[0].Command)
		c.Stderr = io.Discard
		out, err := c.Output()
		var got struct{ Decision string }
		if err != nil || json.Unmarshal(out, &got) != nil || got.Decision != "deny" {
			t.Fatalf("%s: %v %s", bin, err, out)
		}
	}
}
