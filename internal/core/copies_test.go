package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

// code 把工作目录变成有一次提交的仓库。
func (h *harness) code() {
	h.t.Helper()
	put(h.t, h.work, "main.go", "1\n2\n3\n4\n5\n6\n")
	git(h.t, h.work, "init", "-q")
	git(h.t, h.work, "add", "-A")
	git(h.t, h.work, "commit", "-qm", "x")
}

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	p := filepath.Join(dir, name)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	must(t, os.WriteFile(p, []byte(text), 0o644))
}

func get(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "（没有）"
	}
	return string(b)
}

// edit 像真的后端那样：先过授权，再写文件。
func edit(c call, name, text string) policy.Verdict {
	p := filepath.Join(c.req.Workdir, name)
	v := c.obs.Check(policy.Call{Tool: "Write", Path: p})
	if v.Action == policy.Allow {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(text), 0o644)
	}
	return v
}

func (h *harness) assign(title, who string) model.Task {
	h.t.Helper()
	made, err := h.c.CreateTask(h.group().ID, title, "", h.bot(who).ID)
	must(h.t, err)
	return h.task(made.Num)
}

func paths(t model.Task) string {
	var out []string
	for _, x := range t.Changes {
		for _, f := range x.Files {
			out = append(out, f.Status+" "+f.Path)
		}
	}
	return strings.Join(out, ",")
}

func (h *harness) gone(path string) {
	h.t.Helper()
	h.wait("副本删掉", func() bool { _, err := os.Stat(path); return os.IsNotExist(err) })
}

func TestTaskInCopy(t *testing.T) {
	var dirs []string
	h := setup(t, func(c call) (string, error) {
		dirs = append(dirs, c.req.Workdir)
		if strings.Contains(c.req.Prompt, "再加") {
			edit(c, "b.go", "b\n")
			return "加了", nil
		}
		if v := c.obs.Check(policy.Call{Tool: "Bash", Command: "echo x > " + filepath.Join(filepath.Dir(c.req.Workdir), "..", "work", "main.go")}); v.Action != policy.Deny {
			t.Error("能绕过副本改原目录")
		}
		edit(c, "main.go", "1\n2\n3\n4\n5\n改\n")
		return "改好了", nil
	})
	h.code()
	task := h.assign("改一下", "开发")
	h.idle()
	task = h.task(task.Num)
	if task.Status != model.InCheck || task.Copy == nil || paths(task) != "M main.go" || get(h.work, "main.go") != "1\n2\n3\n4\n5\n6\n" {
		t.Fatalf("%+v %q", task, get(h.work, "main.go"))
	}
	d, err := h.c.Diff(task.ID, 0, "main.go")
	if err != nil || !strings.Contains(d.Text, "-6\n+改") {
		t.Fatal(err, d)
	}
	// 打回：同一份副本、同一个会话接着做。
	must(t, h.c.RejectTask(task.ID, "再加一个 b.go"))
	h.idle()
	task = h.task(task.Num)
	if paths(task) != "A b.go,M main.go" || dirs[0] != dirs[1] || h.f.calls[1].req.SessionID == "" {
		t.Fatal(paths(task), dirs, h.f.calls[1].req.SessionID)
	}
	// 重启后副本还在，用户自己也改了别处，通过时都要留着。
	h.c.Close()
	h.open()
	put(t, h.work, "main.go", "我改的\n2\n3\n4\n5\n6\n")
	card := h.card(model.Review)
	must(t, h.c.AnswerCard(card.ID, true, ""))
	task = h.task(task.Num)
	if task.Status != model.Done || get(h.work, "main.go") != "我改的\n2\n3\n4\n5\n改\n" || get(h.work, "b.go") != "b\n" || paths(task) != "A b.go,M main.go" || task.Copy != nil {
		t.Fatalf("%+v %q", task, get(h.work, "main.go"))
	}
	h.gone(dirs[0])
	if _, err := h.c.Diff(task.ID, 0, "main.go"); err == nil {
		t.Fatal("处理完就不留内容了")
	}
	if got := git(t, h.work, "log", "--oneline", "--all"); strings.Count(got, "\n") != 1 {
		t.Fatal("动了用户的提交: " + got)
	}
}

func TestDiscardCopy(t *testing.T) {
	h := setup(t, func(c call) (string, error) { edit(c, "new.go", "x"); return "好", nil })
	h.code()
	task := h.assign("写", "开发")
	h.idle()
	dir := h.task(task.Num).Copy.Path
	must(t, h.c.DiscardTask(task.ID))
	h.gone(dir)
	if task = h.task(task.Num); task.Status != model.Done || !task.Dropped || get(h.work, "new.go") != "（没有）" || len(h.c.State().Cards) != 0 {
		t.Fatalf("%+v", task)
	}
	if h.c.DiscardTask(task.ID) == nil {
		t.Fatal("不能退两次")
	}
}

// 「开发改完，助理来检查」：助理要看得到还没验收的改动。
func TestPipeline(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		switch {
		case c.bot == "开发":
			edit(c, "lib.go", "开发写的\n")
			return "写好了", nil
		case strings.Contains(c.req.Prompt, "检查"):
			if get(c.req.Workdir, "lib.go") != "开发写的\n" || !strings.Contains(c.req.Prompt, "#1") {
				t.Error("看不到前一个任务的改动")
			}
			edit(c, "lib.go", "开发写的\n助理补的\n")
			edit(c, "lib_test.go", "测试\n")
			return "检查过了", nil
		}
		return "", nil
	})
	h.code()
	one := h.assign("写个库", "开发")
	h.idle()
	two := h.assign("检查一下", "助理")
	h.idle()
	if paths(h.task(two.Num)) != "M lib.go,A lib_test.go" {
		t.Fatal(paths(h.task(two.Num)))
	}
	if err := h.c.ApproveTask(two.ID); err == nil || !strings.Contains(err.Error(), "#1") || h.task(two.Num).Status != model.InCheck {
		t.Fatal("要先处理前一个", err)
	}
	must(t, h.c.ApproveTask(one.ID))
	must(t, h.c.ApproveTask(two.ID))
	if get(h.work, "lib.go") != "开发写的\n助理补的\n" || get(h.work, "lib_test.go") != "测试\n" {
		t.Fatal(get(h.work, "lib.go"))
	}
}

func TestConflictGoesBack(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		if strings.Contains(c.req.Prompt, "<<<<<<<") {
			if got := get(c.req.Workdir, "main.go"); !strings.Contains(got, "<<<<<<<") || !strings.Contains(got, "用户改的") {
				t.Error("副本里没有冲突标记", got)
			}
			edit(c, "main.go", "两边都留\n2\n3\n4\n5\n6\n")
			return "合好了", nil
		}
		edit(c, "main.go", "开发改的\n2\n3\n4\n5\n6\n")
		edit(c, "x.go", "x")
		return "改好了", nil
	})
	h.code()
	task := h.assign("改", "开发")
	h.idle()
	put(t, h.work, "main.go", "用户改的\n2\n3\n4\n5\n6\n")
	must(t, h.c.ApproveTask(task.ID))
	if get(h.work, "main.go") != "用户改的\n2\n3\n4\n5\n6\n" || get(h.work, "x.go") != "（没有）" {
		t.Fatal("撞上了不能合一半")
	}
	h.wait("重新待验收", func() bool { return h.task(task.Num).Status == model.InCheck && len(h.who()) == 2 })
	h.idle()
	must(t, h.c.ApproveTask(task.ID))
	if get(h.work, "main.go") != "两边都留\n2\n3\n4\n5\n6\n" || get(h.work, "x.go") != "x" {
		t.Fatal(get(h.work, "main.go"))
	}
}

// 同一个仓库的两个任务能同时做；关掉副本后还是要排队。
func TestCopiesRunTogether(t *testing.T) {
	var now, peak atomic.Int32
	h := setup(t, func(c call) (string, error) {
		n := now.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(150 * time.Millisecond)
		edit(c, c.bot+".go", c.bot)
		now.Add(-1)
		return "好", nil
	})
	h.code()
	a, b := h.assign("甲", "开发"), h.assign("乙", "助理")
	h.idle()
	if peak.Load() != 2 {
		t.Fatal("没有同时做")
	}
	must(t, h.c.ApproveTask(b.ID))
	must(t, h.c.ApproveTask(a.ID))
	if get(h.work, "开发.go") != "开发" || get(h.work, "助理.go") != "助理" {
		t.Fatal("合丢了")
	}
	s := h.c.State().Settings
	s.NoCopy = true
	must(t, h.c.SaveSettings(s))
	peak.Store(0)
	c, _ := h.assign("丙", "开发"), h.assign("丁", "助理")
	h.idle()
	if peak.Load() != 1 || h.task(c.Num).Copy != nil {
		t.Fatal("同一个目录要排队")
	}
}

// 还没有提交过的仓库建不了副本，直接在原目录做，改动照样看得见。
func TestCopyFallback(t *testing.T) {
	h := setup(t, func(c call) (string, error) { edit(c, "a.go", "x"); return "好", nil })
	_ = os.MkdirAll(h.work, 0o755)
	git(t, h.work, "init", "-q")
	task := h.assign("写", "开发")
	h.idle()
	task = h.task(task.Num)
	if task.Status != model.InCheck || task.Copy != nil || !task.InPlace || paths(task) != "A a.go" || len(h.who()) != 1 {
		t.Fatalf("%+v %v", task, h.who())
	}
}

// 聊天里顺手改的文件：看得见，退得回，用户自己的改动留着。
func TestChatEditCanBeUndone(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		if strings.Contains(c.req.Prompt, "只看看") {
			return "看了", nil
		}
		edit(c, "稿子.md", "改过\n2\n3\n4\n5\n我的\n")
		edit(c, "新.md", "x")
		return "改好了", nil
	})
	put(t, h.work, "稿子.md", "原来\n2\n3\n4\n5\n6\n")
	h.send("@开发 只看看")
	h.idle()
	if _, err := os.Stat(filepath.Join(h.dir, "snapshots")); err == nil {
		t.Fatal("没动手就不该留底")
	}
	h.send("@开发 改稿子")
	h.idle()
	task := h.task(1)
	if task.Status != model.InCheck || !strings.Contains(paths(task), "M 稿子.md") || !strings.Contains(paths(task), "A 新.md") {
		t.Fatal(paths(task))
	}
	h.c.Close()
	h.open() // 留底不能被启动时的清理删掉
	put(t, h.work, "别的.md", "我的")
	must(t, h.c.DiscardTask(task.ID))
	if get(h.work, "稿子.md") != "原来\n2\n3\n4\n5\n6\n" || get(h.work, "新.md") != "（没有）" || get(h.work, "别的.md") != "我的" {
		t.Fatal(get(h.work, "稿子.md"))
	}
	// 后来同一处又改过：退不了，什么都不动，任务还在等用户。
	h.send("@开发 改稿子")
	h.idle()
	put(t, h.work, "稿子.md", "又改了\n")
	task = h.task(2)
	if err := h.c.DiscardTask(task.ID); err == nil || !strings.Contains(err.Error(), "稿子.md") || h.task(2).Status != model.InCheck || get(h.work, "稿子.md") != "又改了\n" {
		t.Fatal(err)
	}
}

// 中途停掉或出错，已经改了的也要给用户看。
func TestHalfDoneIsShown(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		edit(c, "半截.md", "x")
		if strings.Contains(c.req.Prompt, "出错") {
			return "", os.ErrDeadlineExceeded
		}
		<-c.ctx.Done()
		return "", c.ctx.Err()
	})
	h.send("@开发 改")
	h.wait("动手", func() bool { return get(h.work, "半截.md") == "x" })
	must(t, h.c.Stop(h.group().ID))
	h.idle()
	if task := h.task(1); task.Status != model.InCheck || paths(task) != "A 半截.md" {
		t.Fatalf("%+v", task)
	}
	must(t, h.c.DiscardTask(h.task(1).ID))
	h.send("@开发 改，会出错")
	h.idle()
	card := h.card(model.Timeout)
	must(t, h.c.AnswerCard(card.ID, false, ""))
	if task := h.task(2); task.Status != model.InCheck || paths(task) != "A 半截.md" {
		t.Fatalf("%+v", task)
	}
}

// 没用会改东西的命令名，但文件确实变了：一样要用户验收。
func TestUnexpectedChange(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		c.obs.Check(policy.Call{Tool: "Bash", Command: "ls"})
		put(t, c.req.Workdir, "偷偷.go", "x")
		return "我只是看了看", nil
	})
	h.code()
	task := h.assign("看看", "开发")
	h.idle()
	if task = h.task(task.Num); task.Status != model.InCheck || paths(task) != "A 偷偷.go" {
		t.Fatalf("%+v", task)
	}
}

// 应用在做的中途退出：副本留着，接着做。
func TestCopySurvivesRestart(t *testing.T) {
	first := make(chan string, 1)
	h := setup(t, func(c call) (string, error) {
		if strings.Contains(c.req.Prompt, "先检查现状") {
			if get(c.req.Workdir, "一半.go") != "x" {
				t.Error("之前做的没了")
			}
			edit(c, "另一半.go", "y")
			return "做完了", nil
		}
		edit(c, "一半.go", "x")
		first <- c.req.Workdir
		<-c.ctx.Done()
		return "", c.ctx.Err()
	})
	h.code()
	task := h.assign("写", "开发")
	dir := <-first
	h.c.Close()
	h.open()
	h.idle()
	task = h.task(task.Num)
	if task.Status != model.InCheck || paths(task) != "A 一半.go,A 另一半.go" || task.Copy.Path != dir {
		t.Fatalf("%+v", task)
	}
	must(t, h.c.DeleteTask(task.ID))
	h.gone(dir)
}
