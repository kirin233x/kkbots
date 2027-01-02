package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

// call 是假后端看到的一次叫醒。
type call struct {
	bot  string
	req  backend.Request
	obs  backend.Observer
	ctx  context.Context
	tool func(name string, args any) (string, error)
}

type fake struct {
	mu       sync.Mutex
	calls    []call
	catalogs int
	handle   func(call) (string, error)
	tokens   backend.Tokens
}

var nameRe = regexp.MustCompile(`你是「([^」]+)」`)

func env(list []string, key string) string {
	for _, e := range list {
		if v, ok := strings.CutPrefix(e, key+"="); ok {
			return v
		}
	}
	return ""
}

type harness struct {
	t      *testing.T
	c      *Core
	f      *fake
	dir    string
	work   string
	now    func() time.Time
	be     backend.Backend // 换掉默认的假后端
	env    []string
	chatty bool // 忙的时候由测试自己回话
	easy   bool // 用默认的「直接做完」
	polite bool // 要求先开口再动手
}

type runner struct{ h *harness }

func (r runner) Info() backend.Info { return backend.Info{Name: "假后端", Curt: !r.h.polite} }

func (runner) Locate(string) (string, error) { return "fake", nil }

func (r runner) Catalog(_ context.Context, req backend.Request) (backend.Catalog, error) {
	r.h.f.mu.Lock()
	defer r.h.f.mu.Unlock()
	r.h.f.catalogs++
	return backend.Catalog{Models: []backend.Model{{Name: "默认"}, {ID: "m1", Name: req.Binary, Efforts: []string{"low", "high"}}}}, nil
}

func (r runner) Run(ctx context.Context, req backend.Request, obs backend.Observer) (backend.Result, error) {
	if strings.Contains(req.Prompt, "你手上的活") && !r.h.chatty {
		return backend.Result{Text: "[转]"}, nil // 不关心抽空回话的测试
	}
	token := env(req.Env, "KKBOTS_TICKET")
	c := call{bot: nameRe.FindStringSubmatch(req.SystemPrompt)[1], req: req, obs: obs, ctx: ctx,
		tool: func(name string, args any) (string, error) {
			b, _ := json.Marshal(args)
			return r.h.c.Tool(token, name, b)
		}}
	f := r.h.f
	f.mu.Lock()
	f.calls = append(f.calls, c)
	handle := f.handle
	f.mu.Unlock()
	if req.SessionID == "" {
		obs.Session(newID("s"))
	}
	text, err := handle(c)
	return backend.Result{Text: text, Tokens: r.h.f.tokens}, err
}

func (h *harness) open() {
	be := h.be
	if be == nil {
		be = runner{h}
	}
	c, err := Open(Options{DataDir: h.dir, Workdir: h.work, Now: h.now, Minute: 300 * time.Millisecond, ToolBin: "/opt/kkbots",
		BaseEnv: append([]string{"HOME=" + h.dir + "-home"}, h.env...), Backends: map[string]backend.Backend{"claude": be}})
	if err != nil {
		h.t.Fatal(err)
	}
	h.c = c
	if s := c.State().Settings; !h.easy && !s.Careful { // 多数测试要看验收和卡片
		s.Careful = true
		must(h.t, c.SaveSettings(s))
	}
	c.Start()
}

func setup(t *testing.T, handle func(call) (string, error)) *harness {
	root := t.TempDir()
	h := &harness{t: t, dir: filepath.Join(root, "data"), work: filepath.Join(root, "work"), f: &fake{handle: handle}}
	if handle == nil {
		h.f.handle = func(c call) (string, error) { return "好的，我是" + c.bot, nil }
	}
	h.open()
	t.Cleanup(func() { h.c.Close() })
	return h
}

func (h *harness) bot(name string) model.Bot {
	for _, b := range h.c.State().Bots {
		if b.Name == name {
			return b
		}
	}
	h.t.Fatalf("没有 bot %s", name)
	return model.Bot{}
}

func (h *harness) group() model.Chat {
	for _, c := range h.c.State().Chats {
		if c.Kind == model.Group {
			return c
		}
	}
	h.t.Fatal("没有群")
	return model.Chat{}
}

func (h *harness) send(text string) {
	if err := h.c.Send(h.group().ID, text); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) wait(what string, ok func() bool) {
	h.t.Helper()
	for i := 0; i < 500; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	s := h.c.State()
	msgs, _ := h.c.Messages(h.group().ID, 0)
	b, _ := json.MarshalIndent(map[string]any{"tasks": s.Tasks, "runs": s.Runs, "cards": s.Cards, "messages": msgs}, "", " ")
	h.t.Fatalf("等不到：%s\n%s", what, b)
}

func (h *harness) idle() {
	h.t.Helper()
	h.wait("全部干完", func() bool {
		h.c.mu.Lock()
		defer h.c.mu.Unlock()
		if len(h.c.active) > 0 {
			return false
		}
		for _, r := range h.c.runs {
			if r.Status == model.Queued || r.Status == model.Running {
				return false
			}
		}
		return true
	})
}

func (h *harness) who() []string {
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	var out []string
	for _, c := range h.f.calls {
		out = append(out, c.bot)
	}
	return out
}

func (h *harness) card(kind model.MessageKind) PendingCard {
	h.t.Helper()
	var found PendingCard
	h.wait("出现卡片 "+string(kind), func() bool {
		for _, c := range h.c.State().Cards {
			if c.Kind == kind {
				found = c
				return true
			}
		}
		return false
	})
	return found
}

func (h *harness) task(num int) model.Task {
	for _, t := range h.c.State().Tasks {
		if t.Num == num {
			return t
		}
	}
	return model.Task{}
}

func second[T any](_ T, err error) error { return err }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestSeed(t *testing.T) {
	h := setup(t, nil)
	s := h.c.State()
	if len(s.Bots) != 3 || len(s.Chats) != 4 {
		t.Fatalf("bots=%d chats=%d", len(s.Bots), len(s.Chats))
	}
	if g := h.group(); g.Leader != h.bot("主管").ID || len(g.Members) != 3 {
		t.Fatal("默认群不对")
	}
}

func TestRouting(t *testing.T) {
	h := setup(t, nil)
	h.send("你好")
	h.idle()
	h.send("@开发 看下")
	h.idle()
	if got := strings.Join(h.who(), ","); got != "主管,开发" {
		t.Fatal(got)
	}
	h.send("@所有人 集合")
	h.idle()
	if len(h.who()) != 5 {
		t.Fatal(h.who())
	}
	must(t, h.c.Send("dm-"+h.bot("助理").ID, "在吗"))
	h.idle()
	if w := h.who(); w[len(w)-1] != "助理" {
		t.Fatal(w)
	}
}

func TestChainLimit(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		if c.bot == "开发" {
			return "@助理 轮到你", nil
		}
		return "@开发 轮到你", nil
	})
	h.send("@开发 开始接力")
	card := h.card(model.Limit)
	h.idle()
	// 用户点名 1 次，之后互相叫 8 次。
	if n := len(h.who()); n != 9 {
		t.Fatalf("叫醒了 %d 次", n)
	}
	must(t, h.c.AnswerCard(card.ID, true, ""))
	h.wait("再放行 8 次", func() bool { return len(h.who()) >= 17 })
	card = h.card(model.Limit)
	h.idle()
	n := len(h.who())
	must(t, h.c.AnswerCard(card.ID, false, ""))
	h.idle()
	if len(h.who()) != n || len(h.c.State().Runs) != 0 {
		t.Fatal("拒绝后还在跑")
	}
}

func TestReplyEveryoneIgnored(t *testing.T) {
	h := setup(t, func(c call) (string, error) { return "@所有人 收到没", nil })
	h.send("在吗")
	h.idle()
	if len(h.who()) != 1 {
		t.Fatal(h.who())
	}
}

func TestQuiet(t *testing.T) {
	h := setup(t, func(c call) (string, error) { return quiet, nil })
	h.send("在吗")
	h.idle()
	msgs, _ := h.c.Messages(h.group().ID, 0)
	if len(msgs) != 1 {
		t.Fatal(msgs)
	}
}

// writes 让假 bot 像真的一样改一个文件。
func writes(c call, name string) {
	path := filepath.Join(c.req.Workdir, name)
	if c.obs.Check(policy.Call{Tool: "Write", Path: path}).Action == policy.Allow {
		_ = os.WriteFile(path, []byte("x"), 0o600)
	}
}

func TestDelegateReviewAndReport(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		switch {
		case c.bot == "主管" && strings.Contains(c.req.Prompt, "都有结果了"):
			return "汇总：改好了（待验收），资料也查了", nil
		case c.bot == "主管":
			for _, a := range []string{"开发", "助理"} {
				if _, err := c.tool("create_task", map[string]string{"title": a + "的活", "assignee": a}); err != nil {
					return "", err
				}
			}
			return "派给 @开发 和 @助理 了", nil // 已经派了活，不该再叫一次
		case c.bot == "开发":
			writes(c, "a.go")
			return "改好了 a.go", nil
		}
		return "查到了", nil
	})
	h.send("做个功能")
	h.wait("汇总", func() bool { w := h.who(); return len(w) == 4 && w[3] == "主管" })
	h.idle()
	if len(h.who()) != 4 {
		t.Fatal(h.who())
	}
	dev, help := h.task(1), h.task(2)
	// 派活记录带着任务和这一轮，界面靠它合成分工单。
	msgs, err := h.c.Messages(h.group().ID, 0)
	must(t, err)
	var sent []string
	for _, m := range msgs {
		if m.Kind == model.Notice && m.TaskID != "" && m.RootID == dev.RootID {
			sent = append(sent, m.TaskID)
		}
	}
	if !slices.Equal(sent, []string{dev.ID, help.ID}) {
		t.Fatalf("派活记录没带任务: %v", sent)
	}
	if dev.Status != model.InCheck || !dev.Changed {
		t.Fatalf("改了东西要待验收: %+v", dev)
	}
	if help.Status != model.Done {
		t.Fatalf("纯问答直接完成: %+v", help)
	}
	card := h.card(model.Review)
	if err := h.c.AnswerCard(card.ID, false, ""); err == nil {
		t.Fatal("打回要写原因")
	}
	// 打回：同一个会话接着做，带上原因。
	must(t, h.c.AnswerCard(card.ID, false, "少了测试"))
	h.wait("重做", func() bool { return h.task(1).Status == model.InCheck && len(h.who()) >= 5 })
	h.idle()
	h.f.mu.Lock()
	var first, again call
	for _, c := range h.f.calls {
		if c.bot == "开发" {
			if first.bot == "" {
				first = c
			} else {
				again = c
			}
		}
	}
	h.f.mu.Unlock()
	if first.req.SessionID != "" || again.req.SessionID == "" || !strings.Contains(again.req.Prompt, "少了测试") {
		t.Fatalf("打回没接着原来的会话: %q %q", again.req.SessionID, again.req.Prompt)
	}
	must(t, h.c.AnswerCard(h.card(model.Review).ID, true, ""))
	if h.task(1).Status != model.Done {
		t.Fatal("通过后应该完成")
	}
}

func TestAutoTaskAndBotCannotFinish(t *testing.T) {
	var toolErr error
	h := setup(t, func(c call) (string, error) {
		writes(c, "b.txt")
		return "顺手改了", nil
	})
	h.send("@开发 把 b 改一下")
	h.card(model.Review)
	h.idle()
	task := h.task(1)
	if task.Status != model.InCheck || !task.Auto || task.Title != "把 b 改一下" {
		t.Fatalf("%+v", task)
	}
	h.f.mu.Lock()
	h.f.handle = func(c call) (string, error) {
		_, toolErr = c.tool("update_task", map[string]any{"num": 1, "status": "done"})
		return "ok", nil
	}
	h.f.mu.Unlock()
	h.send("@开发 标完成")
	h.idle()
	if toolErr == nil || h.task(1).Status != model.InCheck {
		t.Fatal("bot 不该能把任务标为完成", toolErr)
	}
	if _, err := h.c.Tool("bogus", "list_tasks", nil); err == nil {
		t.Fatal("假令牌应该被拒绝")
	}
}

func TestPermissionCard(t *testing.T) {
	var results []string
	var mu sync.Mutex
	h := setup(t, func(c call) (string, error) {
		p := policy.Call{Tool: "Bash", Command: "rm /etc/hosts"}
		v := c.obs.Check(p)
		if v.Action != policy.Ask {
			return "", errors.New("应该要问")
		}
		ok, note := c.obs.Confirm(c.ctx, p, v)
		mu.Lock()
		results = append(results, note)
		mu.Unlock()
		if ok {
			return "删了", nil
		}
		return "没删", nil
	})
	h.send("删掉它")
	must(t, h.c.AnswerCard(h.card(model.Permission).ID, false, "先备份"))
	h.idle()
	if results[0] != "先备份" || len(h.c.State().Tasks) != 0 {
		t.Fatal(results, "拒绝的操作不该算改动")
	}
	h.send("还是删吧")
	card := h.card(model.Permission)
	must(t, h.c.AnswerCard(card.ID, true, ""))
	h.card(model.Review) // 删了东西，要验收
	if err := h.c.AnswerCard(card.ID, true, ""); err == nil {
		t.Fatal("卡片不能处理两次")
	}
}

func TestConcurrencyAndWorkdir(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	running, peak := 0, 0
	h := setup(t, func(c call) (string, error) {
		if !strings.HasPrefix(c.req.Prompt, "这是任务") {
			return "在呢", nil
		}
		mu.Lock()
		running++
		peak = max(peak, running)
		mu.Unlock()
		select {
		case <-release:
		case <-c.ctx.Done():
		}
		mu.Lock()
		running--
		mu.Unlock()
		return "好了", nil
	})
	ids := []string{h.bot("主管").ID, h.bot("开发").ID, h.bot("助理").ID}
	for i := range 2 {
		id, err := h.c.CreateBot(BotInput{Name: "帮手" + string(rune('A'+i)), Backend: "claude", Workdir: filepath.Join(h.work, "..", "w"+string(rune('a'+i)))}, "")
		must(t, err)
		ids = append(ids, id)
	}
	g := h.group()
	_, err := h.c.SaveGroup(g.ID, g.Name, ids, ids[0])
	must(t, err)
	for _, id := range ids {
		must(t, second(h.c.CreateTask(g.ID, "干活", "", id)))
	}
	// 三个默认 bot 共用工作目录，只能跑一个；另外两个各有目录。
	h.wait("3 个在跑", func() bool { mu.Lock(); defer mu.Unlock(); return running == 3 })
	// 忙着的时候问话也能马上回答。
	h.send("@主管 到哪了")
	h.wait("聊天立刻有回应", func() bool {
		msgs, _ := h.c.Messages(g.ID, 0)
		return msgs[len(msgs)-1].Text == "在呢"
	})
	close(release)
	h.idle()
	if peak != 3 {
		t.Fatal(peak)
	}
	for _, task := range h.c.State().Tasks {
		if task.Status != model.Done {
			t.Fatal(task)
		}
	}
}

func TestStop(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		if c.bot == "开发" {
			<-c.ctx.Done()
			return "@助理 接着做", c.ctx.Err()
		}
		return "@开发 干活", nil
	})
	must(t, second(h.c.CreateTask(h.group().ID, "长活", "", h.bot("开发").ID)))
	h.wait("开工", func() bool { return len(h.who()) == 1 })
	must(t, h.c.Stop(h.group().ID))
	h.idle()
	if len(h.who()) != 1 || h.task(1).Status != model.Todo {
		t.Fatal(h.who(), h.task(1))
	}
	// 之后还能接着开始。
	h.f.mu.Lock()
	h.f.handle = func(c call) (string, error) { return "做完了", nil }
	h.f.mu.Unlock()
	must(t, h.c.StartTask(h.task(1).ID))
	h.wait("完成", func() bool { return h.task(1).Status == model.Done })
}

func TestTimeout(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		<-c.ctx.Done()
		return "", c.ctx.Err()
	})
	s := h.c.State().Settings
	s.TimeoutMinutes = 1
	must(t, h.c.SaveSettings(s))
	must(t, second(h.c.CreateTask(h.group().ID, "慢活", "", h.bot("开发").ID)))
	card := h.card(model.Timeout)
	h.idle()
	if h.task(1).Status != model.Waiting {
		t.Fatal(h.task(1))
	}
	h.f.mu.Lock()
	h.f.handle = func(c call) (string, error) { return "这次做完了", nil }
	h.f.mu.Unlock()
	must(t, h.c.AnswerCard(card.ID, true, ""))
	h.wait("完成", func() bool { return h.task(1).Status == model.Done })
}

func TestAskUser(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		if strings.Contains(c.req.Prompt, "用户回答") {
			return "那就用蓝色", nil
		}
		_, err := c.tool("ask_user", map[string]any{"question": "用什么颜色？", "options": []string{"蓝", "红"}})
		return quiet, err
	})
	must(t, second(h.c.CreateTask(h.group().ID, "画图", "", h.bot("开发").ID)))
	card := h.card(model.Question)
	h.idle()
	if h.task(1).Status != model.Waiting {
		t.Fatal(h.task(1))
	}
	must(t, h.c.AnswerCard(card.ID, true, "蓝"))
	h.wait("完成", func() bool { return h.task(1).Status == model.Done })
}

// 回答提问后改了东西，任务标题要用最初的要求，不是 bot 的回复。
func TestAskThenWork(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		if strings.Contains(c.req.Prompt, "用户回答") {
			writes(c, "a.txt")
			return "写好了", nil
		}
		_, err := c.tool("ask_user", map[string]any{"question": "用什么语言？", "options": []string{"Go", "Python"}})
		return "[静默]", err
	})
	h.send("@开发 写个小工具")
	h.idle()
	must(t, h.c.AnswerCard(h.card(model.Question).ID, true, "Go"))
	h.card(model.Review)
	h.idle()
	if task := h.task(1); task.Title != "写个小工具" || !task.Auto {
		t.Fatalf("%+v", task)
	}
}

func TestMemoryAndCommon(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		if c.bot == "开发" {
			if _, err := c.tool("remember", map[string]string{"text": "项目在 /srv/app"}); err != nil {
				return "", err
			}
			_, err := c.tool("propose_common", map[string]string{"text": "用户喜欢简短回答"})
			return "记下了", err
		}
		return "嗯", nil
	})
	h.send("@开发 记一下")
	card := h.card(model.Proposal)
	h.idle()
	if h.c.Common() != "" {
		t.Fatal("没确认就写进通识了")
	}
	must(t, h.c.AnswerCard(card.ID, true, ""))
	if !strings.Contains(h.c.Common(), "简短") {
		t.Fatal(h.c.Common())
	}
	h.send("@助理 你好")
	h.idle()
	h.f.mu.Lock()
	seen := h.f.calls[len(h.f.calls)-1].req.Prompt
	h.f.mu.Unlock()
	if strings.Contains(seen, "/srv/app") {
		t.Fatal("记忆通过群通知漏给了别人:", seen)
	}
	dev, _ := h.c.BotFiles(h.bot("开发").ID)
	other, _ := h.c.BotFiles(h.bot("助理").ID)
	if !strings.Contains(dev.Memory, "/srv/app") || other.Memory != "" {
		t.Fatal("记忆串了")
	}
	h.f.mu.Lock()
	last := h.f.calls[len(h.f.calls)-1]
	h.f.mu.Unlock()
	if strings.Contains(last.req.SystemPrompt, "/srv/app") || !strings.Contains(last.req.SystemPrompt, "简短") {
		t.Fatal("系统提示里记忆或通识不对")
	}
}

func TestErrorAndRetry(t *testing.T) {
	h := setup(t, func(c call) (string, error) { return "", errors.New("网关 502") })
	h.send("你好")
	card := h.card(model.Timeout)
	h.idle()
	h.f.mu.Lock()
	h.f.handle = func(c call) (string, error) { return "好了", nil }
	h.f.mu.Unlock()
	must(t, h.c.AnswerCard(card.ID, true, ""))
	h.idle()
	msgs, _ := h.c.Messages(h.group().ID, 0)
	if msgs[len(msgs)-1].Text != "好了" {
		t.Fatal(msgs[len(msgs)-1])
	}
}

func TestRestart(t *testing.T) {
	block := func(c call) (string, error) {
		writes(c, "half.txt")
		<-c.ctx.Done()
		return "", c.ctx.Err()
	}
	h := setup(t, block)
	dev := h.bot("开发").ID
	must(t, second(h.c.CreateTask(h.group().ID, "第一个", "", dev)))
	must(t, second(h.c.CreateTask(h.group().ID, "第二个", "", dev)))
	h.wait("开工", func() bool { return len(h.who()) == 1 })
	h.c.Close()

	h.f.calls = nil
	h.f.handle = func(c call) (string, error) { return "做完了", nil }
	h.open()
	h.idle()
	h.f.mu.Lock()
	calls := h.f.calls
	h.f.mu.Unlock()
	if len(calls) != 2 {
		t.Fatalf("应该各执行一次: %d", len(calls))
	}
	var recovered int
	for _, c := range calls {
		if strings.Contains(c.req.Prompt, "先检查现状") {
			recovered++
			if c.req.SessionID == "" {
				t.Fatal("接着做要用原会话")
			}
		}
	}
	if recovered != 1 {
		t.Fatal(recovered)
	}
	// 中断前改过东西，做完仍然要验收。
	if h.task(1).Status != model.InCheck {
		t.Fatal(h.task(1))
	}
	h.c.Close()
	h.f.calls = nil
	h.open()
	h.idle()
	if len(h.who()) != 0 {
		t.Fatal("重启后重复执行了", h.who())
	}
}

func TestContext(t *testing.T) {
	h := setup(t, nil)
	h.send("@开发 第一句")
	h.idle()
	h.send("@助理 中间一句")
	h.idle()
	h.send("@开发 第三句")
	h.idle()
	h.f.mu.Lock()
	last := h.f.calls[len(h.f.calls)-1]
	h.f.mu.Unlock()
	p := last.req.Prompt
	if strings.Contains(p, "第一句") || !strings.Contains(p, "中间一句") || !strings.Contains(p, "第三句") {
		t.Fatal(p)
	}
	must(t, h.c.NewTopic(h.group().ID))
	h.send("@开发 新的开始")
	h.idle()
	h.f.mu.Lock()
	last = h.f.calls[len(h.f.calls)-1]
	h.f.mu.Unlock()
	if last.req.SessionID != "" || strings.Contains(last.req.Prompt, "第三句") {
		t.Fatal("新话题还带着旧对话:", last.req.Prompt)
	}
	long := fit([]string{strings.Repeat("甲", 300), "点名我的", strings.Repeat("乙", 300)}, []bool{false, true, false}, 320)
	if !strings.Contains(long, "点名我的") || !strings.Contains(long, "省略") {
		t.Fatal(long)
	}
}

func TestManage(t *testing.T) {
	h := setup(t, nil)
	if _, err := h.c.CreateBot(BotInput{Name: "开发", Backend: "claude"}, ""); err == nil {
		t.Fatal("重名应该被拒绝")
	}
	id, err := h.c.CreateBot(BotInput{Name: "评审", Backend: "claude"}, "# 评审\n\n只挑毛病。\n")
	must(t, err)
	gid, err := h.c.SaveGroup("", "评审群", []string{id}, id)
	must(t, err)
	must(t, h.c.Send(gid, "看看"))
	h.idle()
	h.f.mu.Lock()
	sys := h.f.calls[len(h.f.calls)-1].req.SystemPrompt
	h.f.mu.Unlock()
	if !strings.Contains(sys, "只挑毛病") {
		t.Fatal("人格没带上")
	}
	must(t, h.c.DeleteGroup(gid))
	if len(h.c.State().Bots) != 4 {
		t.Fatal("删群不删 bot")
	}
	must(t, h.c.DeleteBot(h.bot("主管").ID))
	s := h.c.State()
	if len(s.Bots) != 3 || h.group().Leader == "" || len(h.group().Members) != 2 {
		t.Fatal(h.group())
	}
	h.send("还有人吗")
	h.idle()
}

func TestModelAndEffort(t *testing.T) {
	h := setup(t, func(call) (string, error) { return "好", nil })
	b := h.bot("开发")
	must(t, h.c.UpdateBot(b.ID, BotInput{Name: b.Name, Backend: b.Backend, Model: " m1 ", Effort: "high", Workdir: b.Workdir}))
	h.send("@开发 你好")
	h.idle()
	h.f.mu.Lock()
	req := h.f.calls[len(h.f.calls)-1].req
	h.f.mu.Unlock()
	if req.Model != "m1" || req.Effort != "high" || len(req.Dirs) != 1 {
		t.Fatalf("%q %q %v", req.Model, req.Effort, req.Dirs)
	}

	// 目录会缓存；换了程序路径或要求刷新时重新查。
	get := func(fresh bool, want int) {
		t.Helper()
		v, err := h.c.Catalog("claude", fresh)
		must(t, err)
		if len(v.Models) != 2 || v.Models[0].Efforts == nil || h.f.catalogs != want {
			t.Fatalf("%+v 查了 %d 次", v, h.f.catalogs)
		}
	}
	get(false, 1)
	get(false, 1)
	get(true, 2)
	s := h.c.State().Settings
	s.Paths = map[string]string{"claude": " /opt/x ", "codex": " "}
	must(t, h.c.SaveSettings(s))
	get(false, 3)
	if got := h.c.State().Settings.Paths; len(got) != 1 || got["claude"] != "/opt/x" {
		t.Fatal(got)
	}
}

// 早先的设置把路径分开存，升级后不能丢。
func TestOldPaths(t *testing.T) {
	var s savedSettings
	must(t, json.Unmarshal([]byte(`{"chainLimit":8,"claudePath":"/a/claude","dshPath":""}`), &s))
	if got := s.current(); got.ChainLimit != 8 || len(got.Paths) != 1 || got.Paths["claude"] != "/a/claude" {
		t.Fatalf("%+v", got)
	}
}
