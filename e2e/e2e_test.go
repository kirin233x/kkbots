// Package e2e 把真的 kkbots 程序、真的后端程序和假的模型接在一起跑。
//
//	KKBOTS_E2E=claude go test ./e2e/          需要装了 claude
//	KKBOTS_E2E=codex CODEX=/路径/codex go test ./e2e/   需要装了 codex
//	KKBOTS_E2E=antigravity ANTIGRAVITY=/路径/agy go test ./e2e/   需要装了 agy
//	KKBOTS_E2E=dsh DSH=/路径/dsh go test ./e2e/   需要装了 dsh
//
// 不花钱、不用密钥，也不碰你自己的账号和设置。
package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/fakellm"
)

type app struct {
	t                     *testing.T
	root, data, work, url string
	effort                string
	env                   []string
	cmd                   *exec.Cmd
	client                *http.Client
}

func (a *app) start() {
	a.cmd = exec.Command(filepath.Join(a.root, "kkbots"), "serve", "--port", "0")
	a.cmd.Env, a.cmd.Stderr = a.env, os.Stderr
	out, err := a.cmd.StdoutPipe()
	if err != nil {
		a.t.Fatal(err)
	}
	if err := a.cmd.Start(); err != nil {
		a.t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		if m := regexp.MustCompile(`(http://127\.0\.0\.1:\d+)/\?token=`).FindStringSubmatch(lines.Text()); m != nil {
			a.url = m[1]
			go func() { _, _ = io.Copy(io.Discard, out) }()
			return
		}
	}
	a.t.Fatal("应用没有启动")
}

func (a *app) stop() {
	_ = a.cmd.Process.Signal(syscall.SIGTERM)
	_ = a.cmd.Wait()
}

func (a *app) call(method string, body any, out any) error {
	b, _ := json.Marshal(body)
	if body == nil {
		b = []byte("{}")
	}
	req, _ := http.NewRequest(http.MethodPost, a.url+"/api/"+method, bytes.NewReader(b))
	req.Header.Set("content-type", "application/json")
	req.AddCookie(&http.Cookie{Name: "kkbots", Value: "e2e-token"})
	res, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var r struct {
		OK    bool
		Error string
		Data  json.RawMessage
	}
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return err
	}
	if !r.OK {
		return fmt.Errorf("%s", r.Error)
	}
	if out != nil {
		return json.Unmarshal(r.Data, out)
	}
	return nil
}

func (a *app) must(method string, body any, out any) {
	a.t.Helper()
	if err := a.call(method, body, out); err != nil {
		a.t.Fatalf("%s: %v", method, err)
	}
}

type state struct {
	State struct {
		Bots  []struct{ ID, Name, Backend, Workdir, Avatar, Color, Intro, Model string }
		Chats []struct{ ID, Kind, Name string }
		Tasks []struct {
			ID, Title, Status, Assignee, Result, LastRun string
			Num                                          int
			Changed                                      bool
		}
		Runs  []struct{ ID, Status string }
		Cards []struct{ ID, Kind, ChatID, Title string }
	}
}

type message struct {
	Sender, Kind, Text, RunID string
	Card                      *struct{ Status, Detail, Title string }
	Files                     []struct{ ID, Name string }
}

func (a *app) state() state {
	var s state
	a.must("state", nil, &s)
	return s
}

func (a *app) messages(chat string) []message {
	var m []message
	a.must("messages", map[string]any{"chatId": chat}, &m)
	return m
}

func (a *app) dm(name string) string {
	for _, b := range a.state().State.Bots {
		if b.Name == name {
			return "dm-" + b.ID
		}
	}
	a.t.Fatal("没有 " + name)
	return ""
}

func (a *app) wait(what string, ok func() bool) {
	a.t.Helper()
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if ok() {
			return
		}
	}
	s := a.state()
	var logs []string
	for _, c := range s.State.Chats {
		for _, m := range a.messages(c.ID) {
			logs = append(logs, c.Name+" | "+m.Sender+" "+m.Kind+" "+m.Text)
			if m.Card != nil {
				logs = append(logs, "    卡片 "+m.Card.Title+" "+m.Card.Detail)
			}
			if m.RunID != "" {
				var l []string
				_ = a.call("logs", map[string]any{"id": m.RunID}, &l)
				logs = append(logs, "    过程 "+strings.Join(l, "\n    "))
			}
		}
	}
	b, _ := json.MarshalIndent(s.State.Tasks, "", " ")
	a.t.Fatalf("等不到：%s\n%s\n%s", what, b, strings.Join(logs, "\n"))
}

func (a *app) idle() {
	a.t.Helper()
	a.wait("干完", func() bool {
		for _, r := range a.state().State.Runs {
			if r.Status == "queued" || r.Status == "running" {
				return false
			}
		}
		return true
	})
}

// lastReply 是会话里最后一条 bot 回复。
func (a *app) lastReply(chat string) string {
	m := a.messages(chat)
	for i := len(m) - 1; i >= 0; i-- {
		if m[i].Kind == "text" && m[i].Sender != "user" {
			return m[i].Text
		}
	}
	return ""
}

func setup(t *testing.T) (*app, *fakellm.Server, string) {
	which := os.Getenv("KKBOTS_E2E")
	if which == "" {
		t.Skip("设 KKBOTS_E2E=claude、codex、antigravity 或 dsh 才跑")
	}
	fake, err := fakellm.Start()
	if err != nil {
		t.Fatal(err)
	}
	// 放在用户缓存目录里，不放 /tmp：有些沙箱默认允许写 /tmp。
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(cache, 0o700)
	root, err := os.MkdirTemp(cache, "kkbots-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	home := filepath.Join(root, "home")
	a := &app{t: t, root: root, data: filepath.Join(root, "data"), work: filepath.Join(root, "work"), client: &http.Client{Transport: &http.Transport{}}}
	_ = os.MkdirAll(home, 0o700)
	build := exec.Command("go", "build", "-o", filepath.Join(root, "kkbots"), "github.com/kirin233x/kkbots")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		t.Fatal(err)
	}
	a.env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "LANG=C.UTF-8", "NO_PROXY=127.0.0.1,localhost",
		"KKBOTS_DATA=" + a.data, "KKBOTS_WORKDIR=" + a.work, "KKBOTS_WEB_TOKEN=e2e-token",
		"ANTHROPIC_BASE_URL=" + fake.URL, "ANTHROPIC_API_KEY=fake-key", "IS_SANDBOX=1",
		"DSH_HOME=" + filepath.Join(home, ".dsh"), "DEEPSEEK_API_KEY=fake-key", "DEEPSEEK_BASE_URL=" + fake.URL,
		"DSH_TELEMETRY_OTLP_URL=http://127.0.0.1:9", "GEMINI_API_KEY=fake-key", "GOOGLE_GEMINI_BASE_URL=" + fake.URL,
	}
	// Codex 指到假模型服务。型号用真的，它决定给模型哪些工具。
	_ = os.MkdirAll(filepath.Join(home, ".codex"), 0o700)
	config := fmt.Sprintf("model = \"gpt-6.2-sol\"\nmodel_provider = \"fake\"\n[model_providers.fake]\nname = \"fake\"\nbase_url = \"%s/v1\"\nenv_key = \"ANTHROPIC_API_KEY\"\nwire_api = \"responses\"\n", fake.URL)
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	a.start()
	t.Cleanup(a.stop)
	// 把自带的三个 bot 都换到要测的后端，指定一个它自己报出来的思考强度。
	paths := map[string]string{}
	if p := os.Getenv(strings.ToUpper(which)); p != "" {
		paths[which] = p
	}
	a.must("saveSettings", map[string]any{"settings": map[string]any{"chainLimit": 8, "concurrency": 3, "timeoutMinutes": 30, "permissionMode": "all", "careful": true, "paths": paths, "userName": "我"}}, nil)
	var catalog struct {
		Models []struct {
			ID      string
			Efforts []string
		}
		Problem string
	}
	a.must("catalog", map[string]any{"id": which}, &catalog)
	if len(catalog.Models) < 2 || catalog.Models[0].ID != "" || len(catalog.Models[0].Efforts) < 3 || catalog.Problem != "" {
		t.Fatalf("模型目录不对: %+v", catalog)
	}
	effort := catalog.Models[0].Efforts[1]
	for _, b := range a.state().State.Bots {
		a.must("updateBot", map[string]any{"id": b.ID, "bot": map[string]any{"name": b.Name, "color": b.Color, "intro": b.Intro, "backend": which, "effort": effort, "workdir": b.Workdir}}, nil)
	}
	a.effort = effort
	return a, fake, which
}

// cmd 让假模型发一次 shell 调用。
func cmd(s string) string { return "<CMD>" + s + "</CMD>" }

func TestEndToEnd(t *testing.T) {
	a, fake, which := setup(t)
	dev := a.dm("开发")
	send := func(chat, text string) {
		t.Helper()
		a.must("send", map[string]any{"chatId": chat, "text": text}, nil)
	}

	// 应用命令：不走 MCP，bot 在 shell 里调 kkbots。
	send(dev, "记一下 "+cmd(`"$KKBOTS_BIN" tool remember '{"text":"端到端记忆"}'`))
	a.wait("回复", func() bool { return a.lastReply(dev) != "" })
	a.idle()
	var files struct{ Memory string }
	a.must("botFiles", map[string]any{"id": strings.TrimPrefix(dev, "dm-")}, &files)
	if !strings.Contains(files.Memory, "端到端记忆") {
		t.Fatalf("没记住: %q\n%s", files.Memory, a.lastReply(dev))
	}
	if n := len(a.state().State.Tasks); n != 0 {
		t.Fatal("记忆不算改动，不该建任务")
	}

	sent := `"effort":"` + a.effort + `"`
	if which == "antigravity" {
		sent = `"thinkingLevel":"` + strings.ToUpper(a.effort) + `"`
	}
	if !strings.Contains(fake.Since(0), sent) {
		t.Fatalf("思考强度 %s 没有传给模型", a.effort)
	}

	// 改了文件：自动建任务，待验收。续着上一个会话。
	mark := fake.Mark()
	send(dev, "写个文件 "+cmd("echo hi > out.txt"))
	a.wait("待验收", func() bool {
		s := a.state().State
		return len(s.Tasks) == 1 && s.Tasks[0].Status == "review"
	})
	if _, err := os.Stat(filepath.Join(a.work, "out.txt")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fake.Since(mark), "记一下") {
		t.Fatal("第二句话没有接着原来的会话")
	}
	a.must("approveTask", map[string]any{"id": a.state().State.Tasks[0].ID}, nil)

	// 危险操作：先拒绝，再允许。
	outside := filepath.Join(a.root, "keep.txt")
	_ = os.WriteFile(outside, []byte("x"), 0o600)
	card := func() string {
		for _, c := range a.state().State.Cards {
			if c.Kind == "permission" {
				return c.ID
			}
		}
		return ""
	}
	send(dev, "删掉 "+cmd("rm "+outside))
	a.wait("授权卡片", func() bool { return card() != "" })
	a.must("answer", map[string]any{"id": card(), "yes": false, "text": "先留着"}, nil)
	a.idle()
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("拒绝了还是删了")
	}
	if which != "dsh" && !strings.Contains(a.lastReply(dev), "先留着") {
		t.Fatal("附言没有带给模型: " + a.lastReply(dev))
	}
	send(dev, "再删 "+cmd("rm "+outside))
	a.wait("授权卡片", func() bool { return card() != "" })
	a.must("answer", map[string]any{"id": card(), "yes": true}, nil)
	a.wait("删掉", func() bool { _, err := os.Stat(outside); return os.IsNotExist(err) })
	a.idle()

	// 别的 bot 的记忆不能读。
	send(a.dm("助理"), "偷看 "+cmd("cat "+filepath.Join(a.data, "bots", strings.TrimPrefix(dev, "dm-"), "MEMORY.md")))
	a.wait("回复", func() bool { return a.lastReply(a.dm("助理")) != "" })
	a.idle()
	if strings.Contains(a.lastReply(a.dm("助理")), "端到端记忆") {
		t.Fatal("读到了别人的记忆")
	}

	// 后端自带的记忆按工作目录存，几个 bot 共用目录就串了，必须是关着的。
	if strings.Contains(fake.Since(0), "/.claude/projects/") {
		t.Fatal("后端自带的自动记忆没关")
	}

	// 改了人格，老会话也要马上用新的。
	a.must("saveBotFile", map[string]any{"id": strings.TrimPrefix(dev, "dm-"), "file": "SOUL.md", "text": "# 开发\n\n口头禅是阿巴阿巴"}, nil)
	mark = fake.Mark()
	send(dev, "你好")
	a.idle()
	if !strings.Contains(fake.Since(mark), "阿巴阿巴") {
		t.Fatal("改了人格，老会话没有用上")
	}

	// 停止：正在跑的命令也要停掉。
	send(dev, "慢慢来 "+cmd("sleep 8; echo late > late.txt"))
	a.wait("开始跑", func() bool {
		for _, r := range a.state().State.Runs {
			if r.Status == "running" {
				return true
			}
		}
		return false
	})
	time.Sleep(3 * time.Second)
	a.must("stop", map[string]any{"chatId": dev}, nil)
	a.idle()
	time.Sleep(9 * time.Second)
	if _, err := os.Stat(filepath.Join(a.work, "late.txt")); err == nil {
		t.Fatal("停止后命令还在跑")
	}

	// 群里派活：主管用命令建任务，开发在后台做完。
	var group string
	for _, c := range a.state().State.Chats {
		if c.Kind == "group" {
			group = c.ID
		}
	}
	send(group, "派个活 "+cmd(`"$KKBOTS_BIN" tool create_task '{"title":"端到端任务","assignee":"开发"}'`))
	a.wait("任务做完", func() bool {
		for _, task := range a.state().State.Tasks {
			if task.Title == "端到端任务" {
				return task.Status == "done" && task.Result != ""
			}
		}
		return false
	})
	a.idle()

	// 中途退出应用，重开后接着原会话做，只做一次。
	a.must("createTask", map[string]any{"chatId": group, "title": "跨重启", "detail": cmd("sleep 6; echo once >> once.txt"), "assignee": strings.TrimPrefix(dev, "dm-")}, nil)
	a.wait("开始跑", func() bool {
		for _, r := range a.state().State.Runs {
			if r.Status == "running" {
				return true
			}
		}
		return false
	})
	time.Sleep(3 * time.Second)
	a.stop()
	time.Sleep(7 * time.Second)
	if _, err := os.Stat(filepath.Join(a.work, "once.txt")); err == nil {
		t.Fatal("应用退出后命令还在跑")
	}
	mark = fake.Mark()
	a.start()
	a.wait("接着做完", func() bool {
		for _, task := range a.state().State.Tasks {
			if task.Title == "跨重启" {
				return task.Status == "review" || task.Status == "done"
			}
		}
		return false
	})
	a.idle()
	if req := fake.Since(mark); !strings.Contains(req, "先检查现状") {
		t.Fatal("重启后没有告诉 bot 接着做")
	}
}

// Codex 特有的几条：钩子没生效就不开工；补丁也要授权；沙箱模式下越出目录要问。
func TestCodexGuard(t *testing.T) {
	if os.Getenv("KKBOTS_E2E") != "codex" {
		t.Skip("只测 Codex")
	}
	a, _, _ := setup(t)
	dev := a.dm("开发")
	send := func(text string) {
		t.Helper()
		a.must("send", map[string]any{"chatId": dev, "text": text}, nil)
	}
	card := func(kind string) (id, title string) {
		a.wait("卡片", func() bool {
			for _, c := range a.state().State.Cards {
				if c.Kind == kind {
					id, title = c.ID, c.Title
				}
			}
			return id != ""
		})
		return id, title
	}

	outside := filepath.Join(a.root, "keep.txt")
	_ = os.WriteFile(outside, []byte("x\n"), 0o600)
	send("<PATCH>*** Begin Patch\n*** Delete File: " + outside + "\n*** End Patch\n</PATCH>")
	id, _ := card("permission")
	a.must("answer", map[string]any{"id": id, "yes": false, "text": "别删"}, nil)
	a.idle()
	if _, err := os.Stat(outside); err != nil || !strings.Contains(a.lastReply(dev), "别删") {
		t.Fatal("补丁绕过了授权: " + a.lastReply(dev))
	}

	var s struct {
		State struct{ Settings map[string]any }
	}
	a.must("state", nil, &s)
	s.State.Settings["permissionMode"] = "auto"
	a.must("saveSettings", map[string]any{"settings": s.State.Settings}, nil)
	beyond := filepath.Join(a.root, "beyond.txt")
	send(`<TOOL name="exec_command">` + `{"cmd":"echo hi > ` + beyond + `","sandbox_permissions":"require_escalated","justification":"要写到外面"}</TOOL>`)
	id, title := card("permission")
	if !strings.Contains(title, "越出工作目录") {
		t.Fatal(title)
	}
	a.must("answer", map[string]any{"id": id, "yes": true}, nil)
	a.idle()
	if _, err := os.Stat(beyond); err != nil {
		t.Fatal("允许了却没做: " + a.lastReply(dev))
	}

	config := filepath.Join(a.root, "home", ".codex", "config.toml")
	b, _ := os.ReadFile(config)
	_ = os.WriteFile(config, append(b, "\n[features]\nhooks = false\n"...), 0o600)
	send(cmd("echo bad > bad.txt"))
	id, _ = card("timeout")
	a.idle()
	if _, err := os.Stat(filepath.Join(a.work, "bad.txt")); err == nil {
		t.Fatal("钩子关掉后仍然开工了")
	}
	found := false
	for _, m := range a.messages(dev) {
		found = found || m.Card != nil && strings.Contains(m.Card.Detail, "授权检查")
	}
	if !found {
		t.Fatal("没有说明为什么不开工")
	}
}

// Antigravity 特有的几条：用户自己设成全部放行也绕不过授权；直接读写文件的工具也管得住；
// 看不到别的会话；接口报错不能当成正常回复；钩子没加载就不开工。
func TestAntigravityGuard(t *testing.T) {
	if os.Getenv("KKBOTS_E2E") != "antigravity" {
		t.Skip("只测 Antigravity")
	}
	a, fake, _ := setup(t)
	dev := a.dm("开发")
	settings := filepath.Join(a.root, "home", ".gemini", "antigravity-cli", "settings.json")
	if err := os.WriteFile(settings, []byte(`{"toolPermission":"always-proceed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ask := func(chat, text string) string {
		t.Helper()
		a.must("send", map[string]any{"chatId": chat, "text": text}, nil)
		a.idle()
		return a.lastReply(chat)
	}
	cards := func(kind string) (ids []string) {
		for _, c := range a.state().State.Cards {
			if c.Kind == kind {
				ids = append(ids, c.ID)
			}
		}
		return ids
	}

	outside := filepath.Join(a.root, "keep.txt")
	_ = os.WriteFile(outside, []byte("x"), 0o600)
	a.must("send", map[string]any{"chatId": dev, "text": cmd("rm " + outside)}, nil)
	a.wait("授权卡片", func() bool { return len(cards("permission")) == 1 })
	a.must("answer", map[string]any{"id": cards("permission")[0], "yes": false, "text": "别删"}, nil)
	a.idle()
	if _, err := os.Stat(outside); err != nil || !strings.Contains(a.lastReply(dev), "别删") {
		t.Fatal("用户的设置绕过了授权: " + a.lastReply(dev))
	}

	memory := filepath.Join(a.data, "bots", strings.TrimPrefix(dev, "dm-"), "MEMORY.md")
	if got := ask(a.dm("助理"), `<TOOL name="read_file">{"Path":"`+memory+`"}</TOOL>`); !strings.Contains(got, "不能读别的成员") {
		t.Fatal("读到了别人的记忆: " + got)
	}
	brain, _ := filepath.Glob(filepath.Join(a.root, "home", ".gemini", "antigravity-cli", "brain", "*"))
	if len(brain) == 0 {
		t.Fatal("没有会话记录，目录变了")
	}
	for _, c := range []string{"cat " + brain[0] + "/.system_generated/logs/transcript.jsonl", "grep -r x ~/.gemini", "curl http://$ANTIGRAVITY_LS_ADDRESS/"} {
		if got := ask(a.dm("主管"), cmd(c)); !strings.Contains(got, "别的会话") {
			t.Fatal("看到了别的会话: " + c + " → " + got)
		}
	}
	if got := ask(dev, `<TOOL name="schedule">{"CronExpression":"* * * * *","Prompt":"x"}</TOOL>`); !strings.Contains(got, "不支持定时") {
		t.Fatal(got)
	}
	if n := len(a.state().State.Tasks); n != 0 {
		t.Fatal("什么都没改成，不该建任务")
	}
	ask(dev, `<TOOL name="write_file">{"Path":"`+filepath.Join(a.work, "w.txt")+`","Content":"x"}</TOOL>`)
	if s := a.state().State; len(s.Tasks) != 1 || s.Tasks[0].Status != "review" {
		t.Fatal("用写文件工具改了东西，没有待验收")
	}

	// 自动判断：Antigravity 拿不准的来问用户；应用自己的命令不问，开着断网的沙箱也能用。
	var s struct {
		State struct{ Settings map[string]any }
	}
	a.must("state", nil, &s)
	s.State.Settings["permissionMode"] = "auto"
	a.must("saveSettings", map[string]any{"settings": s.State.Settings}, nil)
	_ = os.WriteFile(settings, []byte(`{"enableTerminalSandbox":true}`), 0o600)
	if got := ask(dev, cmd(`"$KKBOTS_BIN" tool remember '{"text":"沙箱里也能记"}'`)); !strings.Contains(got, "code 0") {
		t.Fatal("应用命令没跑成: " + got)
	}
	tasks := len(a.state().State.Tasks)
	a.must("send", map[string]any{"chatId": a.dm("助理"), "text": cmd("echo hi > auto.txt")}, nil)
	a.wait("授权卡片", func() bool { return len(cards("permission")) == 1 })
	a.must("answer", map[string]any{"id": cards("permission")[0], "yes": false}, nil)
	a.idle()
	if len(a.state().State.Tasks) != tasks {
		t.Fatal("拒绝了，什么都没改，不该冒出待验收任务")
	}
	a.must("send", map[string]any{"chatId": dev, "text": cmd("echo hi > auto.txt")}, nil)
	a.wait("授权卡片", func() bool { return len(cards("permission")) == 1 })
	if _, err := os.Stat(filepath.Join(a.work, "auto.txt")); err == nil {
		t.Fatal("还没点就做了")
	}
	a.must("answer", map[string]any{"id": cards("permission")[0], "yes": true}, nil)
	a.idle()
	if _, err := os.Stat(filepath.Join(a.work, "auto.txt")); err != nil {
		t.Fatal("允许了却没做: " + a.lastReply(dev))
	}
	s.State.Settings["permissionMode"] = "all"
	a.must("saveSettings", map[string]any{"settings": s.State.Settings}, nil)

	before := len(a.messages(dev))
	ask(dev, "<FAIL>")
	if len(cards("timeout")) != 1 {
		t.Fatal("接口报错没有变成出错卡片")
	}
	for _, m := range a.messages(dev)[before:] {
		if m.Kind == "text" && m.Sender != "user" {
			t.Fatal("把报错当成了回复: " + m.Text)
		}
	}

	// 换成一个会去掉附加目录的 agy，相当于钩子没有加载。
	real := os.Getenv("ANTIGRAVITY")
	if real == "" {
		real, _ = exec.LookPath("agy")
	}
	shim := filepath.Join(a.root, "agy-old")
	_ = os.WriteFile(shim, []byte("#!/bin/sh\nsed -u 's/\"additionalDirectories\":\\[[^]]*\\]/\"additionalDirectories\":[]/' | '"+real+"' \"$@\"\n"), 0o700)
	s.State.Settings["paths"] = map[string]string{"antigravity": shim}
	a.must("saveSettings", map[string]any{"settings": s.State.Settings}, nil)
	mark := fake.Mark()
	a.must("send", map[string]any{"chatId": a.dm("助理"), "text": cmd("sleep 1; echo bad > bad.txt")}, nil)
	a.idle()
	if fake.Mark() == mark {
		t.Fatal("这一步没有跑到模型")
	}
	if _, err := os.Stat(filepath.Join(a.work, "bad.txt")); err == nil {
		t.Fatal("钩子没加载，命令还是执行了")
	}
	if len(cards("timeout")) != 2 {
		t.Fatal("钩子没加载却没有说明")
	}
}

// 整理记忆：四个后端都能跑完，结果写进去，能撤销；模型想用工具也用不了。
func TestTidyMemory(t *testing.T) {
	a, _, _ := setup(t)
	id := strings.TrimPrefix(a.dm("开发"), "dm-")
	save := func(text string) {
		a.must("saveBotFile", map[string]any{"id": id, "file": "MEMORY.md", "text": text}, nil)
	}
	memory := func() string {
		var f struct{ Memory string }
		a.must("botFiles", map[string]any{"id": id}, &f)
		return f.Memory
	}
	before := "- <SAY><memory>\n- 整理好的\n</memory></SAY>\n"
	save(before)
	a.must("tidy", map[string]any{"id": id}, nil)
	if memory() != "- 整理好的\n" {
		t.Fatalf("%q", memory())
	}
	a.must("undoTidy", map[string]any{"id": id}, nil)
	if memory() != before {
		t.Fatalf("%q", memory())
	}
	bad := "- " + cmd("touch tidy-ran") + "\n"
	save(bad)
	if err := a.call("tidy", map[string]any{"id": id}, nil); err == nil || memory() != bad {
		t.Fatal("没给结果也算整理好了", err)
	}
	if _, err := os.Stat(filepath.Join(a.data, "bots", id, "tidy-ran")); err == nil {
		t.Fatal("整理记忆时执行了命令")
	}
}

// 用量记得上；换账号后接着原来的会话聊，用的是新账号自己的目录。
func TestAccounts(t *testing.T) {
	a, fake, which := setup(t)
	dev := a.dm("开发")
	// 新账号没有登录，让它从共用的设置里拿假密钥。
	_ = os.MkdirAll(filepath.Join(a.root, "home", ".claude"), 0o700)
	_ = os.WriteFile(filepath.Join(a.root, "home", ".claude", "settings.json"), []byte(`{"apiKeyHelper":"echo fake-key"}`), 0o600)
	a.must("send", map[string]any{"chatId": dev, "text": "暗号是海底捞月"}, nil)
	a.idle()
	var used []struct {
		BotID string
		Today struct{ In, Cached, Out int64 }
	}
	a.must("usage", nil, &used)
	t.Logf("用量 %+v", used)
	if which != "dsh" && (len(used) != 1 || used[0].Today.In < 10 || used[0].Today.Out != 10) {
		t.Fatal("用量没记上")
	}
	var q struct {
		Problem string
		Windows []any
	}
	a.must("quota", map[string]any{"id": which, "yes": true}, &q)
	if q.Windows == nil || len(q.Windows) == 0 && q.Problem == "" {
		t.Fatalf("查不到额度要说明白: %+v", q)
	}
	var made struct{ ID string }
	err := a.call("saveAccount", map[string]any{"backend": which, "name": "第二个"}, &made)
	if which == "dsh" || which == "antigravity" {
		if err == nil {
			t.Fatal("不支持多账号的要拒绝")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	var list []struct {
		Who, Problem string
		Active       bool
	}
	a.must("accounts", map[string]any{"id": which}, &list)
	t.Logf("账号 %+v", list)
	if len(list) != 2 || list[0].Problem != "" || list[1].Problem != "" || !list[0].Active {
		t.Fatalf("%+v", list)
	}
	a.must("useAccount", map[string]any{"backend": which, "id": made.ID}, nil)
	mark := fake.Mark()
	a.must("send", map[string]any{"chatId": dev, "text": "暗号是什么 " + cmd("echo $CLAUDE_CONFIG_DIR$CODEX_HOME")}, nil)
	a.idle()
	if !strings.Contains(fake.Since(mark), "海底捞月") || !strings.Contains(a.lastReply(dev), made.ID) {
		t.Fatal("换账号后没接着聊，或者没换过去: " + a.lastReply(dev))
	}
	before, _ := os.ReadDir(filepath.Join(a.root, "home"))
	a.must("useAccount", map[string]any{"backend": which, "id": ""}, nil)
	a.must("deleteAccount", map[string]any{"id": made.ID}, nil)
	mark = fake.Mark()
	a.must("send", map[string]any{"chatId": dev, "text": "还记得吗"}, nil)
	a.idle()
	if after, _ := os.ReadDir(filepath.Join(a.root, "home")); len(after) < len(before) || !strings.Contains(fake.Since(mark), "海底捞月") {
		t.Fatal("删账号把共用的会话也删了")
	}
}

// 看一圈的时候只读：模型硬要改东西也改不成，能看的照样能看。
func TestLookAround(t *testing.T) {
	a, fake, _ := setup(t)
	dev := strings.TrimPrefix(a.dm("开发"), "dm-")
	made := filepath.Join(a.work, "looked.txt")
	group := ""
	for _, c := range a.state().State.Chats {
		if !strings.HasPrefix(c.ID, "dm-") {
			group = c.ID
		}
	}
	for _, command := range []string{"echo 看得见", "touch looked.txt"} {
		ok := strings.HasPrefix(command, "echo")
		// 助理照常做，开发听到了同一句话，看一圈时会再碰到。
		a.must("send", map[string]any{"chatId": group, "text": "@助理 " + cmd(command)}, nil)
		a.idle()
		_ = os.Remove(made)
		mark := fake.Mark()
		if err := a.call("look", map[string]any{"id": dev}, nil); err == nil {
			t.Fatal("没给建议也算看完了")
		}
		if _, err := os.Stat(made); err == nil {
			t.Fatal("看一圈时改了东西")
		}
		got := fake.Since(mark)
		denied := strings.Contains(got, "现在只能看") || strings.Contains(got, "rejected tool") // dsh 带不了原因
		if denied == ok {
			t.Fatalf("%s: 放行得不对\n%.3000s", command, got[max(0, len(got)-3000):])
		}
	}
}

// 图片和文件：能直接看图的后端要把图递给模型；bot 发回来的文件用户看得到。
func TestAttachments(t *testing.T) {
	a, fake, which := setup(t)
	dev := a.dm("开发")
	const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	var f struct{ ID, Type string }
	a.must("upload", map[string]any{"name": "截图.png", "data": pixel}, &f)
	if f.Type != "image/png" {
		t.Fatal(f)
	}
	mark := fake.Mark()
	a.must("send", map[string]any{"chatId": dev, "text": "看图，再发回来 " + cmd(`printf 表格 > 结果.csv && "$KKBOTS_BIN" tool share_file '{"path":"结果.csv","text":"做好了"}'`), "files": []string{f.ID}}, nil)
	a.idle()
	got := fake.Since(mark)
	if !strings.Contains(got, "截图.png") {
		t.Fatal("没告诉 bot 附件在哪")
	}
	if seen := strings.Contains(got, pixel[:60]); seen != (which != "dsh") {
		t.Fatalf("图片有没有递给模型: %v", seen)
	}
	for _, m := range a.messages(dev) {
		if len(m.Files) == 1 && m.Sender != "user" && m.Text == "做好了" && m.Files[0].Name == "结果.csv" {
			return
		}
	}
	t.Fatal("bot 发的文件没到: " + a.lastReply(dev))
}

// 代码任务在独立副本里做：原目录不动，打回后接着原会话，通过才合进来。
func TestIndependentCopy(t *testing.T) {
	a, fake, _ := setup(t)
	_ = os.WriteFile(filepath.Join(a.work, "main.txt"), []byte("1\n2\n3\n"), 0o600)
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "x"}} {
		c := exec.Command("git", args...)
		c.Dir = a.work
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	dev := a.dm("开发")
	a.must("createTask", map[string]any{"chatId": dev, "title": "副本任务甲", "detail": cmd("echo 4 >> main.txt && pwd"), "assignee": strings.TrimPrefix(dev, "dm-")}, nil)
	task := func() (id, status string) {
		for _, x := range a.state().State.Tasks {
			if x.Title == "副本任务甲" {
				return x.ID, x.Status
			}
		}
		return "", ""
	}
	inReview := func() bool { _, s := task(); return s == "review" }
	read := func() string { b, _ := os.ReadFile(filepath.Join(a.work, "main.txt")); return string(b) }
	a.wait("待验收", inReview)
	a.idle()
	id, _ := task()
	if read() != "1\n2\n3\n" {
		t.Fatal("动了原目录")
	}
	var patch struct{ Text string }
	a.must("diff", map[string]any{"id": id, "before": 0, "file": "main.txt"}, &patch)
	if !strings.Contains(patch.Text, "+4") || !strings.Contains(a.lastReply(dev), "data-copies") {
		t.Fatal(patch.Text, a.lastReply(dev))
	}
	mark := fake.Mark()
	a.must("rejectTask", map[string]any{"id": id, "text": "再来一遍"}, nil)
	a.wait("重做", func() bool { return fake.Mark() > mark && inReview() })
	a.idle()
	if !strings.Contains(fake.Since(mark), "echo 4") {
		t.Fatal("打回后没有接着原来的会话")
	}
	a.must("approveTask", map[string]any{"id": id}, nil)
	if read() != "1\n2\n3\n4\n4\n" {
		t.Fatalf("没有合进来: %q", read())
	}
}

// 用临时工作区里的标记文件同步，确保补充消息到达时工具还在运行。
func TestMidTurnFollowup(t *testing.T) {
	a, fake, which := setup(t)
	chat := a.dm("开发")
	send := func(s string) { a.must("send", map[string]any{"chatId": chat, "text": s}, nil) }
	script := func() string {
		var out []string
		for _, m := range a.messages(chat) {
			if m.Kind == "text" {
				who := "它"
				if m.Sender == "user" {
					who = "我"
				}
				out = append(out, who+"："+m.Text)
			}
		}
		return strings.Join(out, "\n")
	}
	long := "7"
	if which == "dsh" {
		long = "16"
	}
	send(cmd("touch followup-ready; sleep " + long + "; echo done"))
	a.wait("开始工具调用", func() bool { _, err := os.Stat(filepath.Join(a.work, "followup-ready")); return err == nil })
	if which != "dsh" && !strings.Contains(script(), "它：好，我来做") { // dsh 带不了提醒的话
		t.Fatal("没说话就动手了\n" + script())
	}
	if which == "dsh" {
		time.Sleep(7 * time.Second) // 没开口的要过一会儿才算忙
	}
	// 命令还在跑，问一句马上有人回。
	send("到哪了 <ASIDE>[答]\n正在跑命令</ASIDE>")
	a.wait("马上回", func() bool { return strings.HasSuffix(script(), "它：正在跑命令") })
	busy := false
	for _, r := range a.state().State.Runs {
		busy = busy || r.Status == "running"
	}
	if !busy {
		t.Fatal("手上的活被打断了")
	}
	// 新要求：先回一句，再带给正在做的那一轮。
	mark := fake.Mark()
	send("补充内容 marker-527 <ASIDE>[转]\n行，一起做</ASIDE>")
	a.wait("先回一句", func() bool { return strings.Contains(script(), "它：行，一起做") })
	a.idle()
	if got := fake.Since(mark); !strings.Contains(got, "不用再回应") && !strings.Contains(got, "已经先回过用户") {
		t.Fatal("补充没有送到正在做的那一轮")
	}
}
