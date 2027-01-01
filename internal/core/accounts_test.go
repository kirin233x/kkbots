package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/model"
)

// 有额度、能多账号的假后端。登录就是在目录里写一个文件。
type rich struct {
	runner
	quota func(req backend.Request) (backend.Quota, error)
	sh    string
}

func (r *rich) Quota(_ context.Context, req backend.Request) (backend.Quota, error) {
	return r.quota(req)
}

func (r *rich) UseAccount(env []string, home string) ([]string, error) {
	return backend.SetEnv(env, "FAKE_HOME", home, "FAKE_KEY", ""), os.MkdirAll(home, 0o700)
}

func (r *rich) Login(backend.Request) (string, []string, error) {
	return "/bin/sh", []string{"-c", r.sh}, nil
}

func (r *rich) Logout(_ context.Context, req backend.Request) error {
	return os.Remove(filepath.Join(backend.GetEnv(req.Env, "FAKE_HOME"), "who"))
}

func (r *rich) Who(_ context.Context, req backend.Request) (string, error) {
	home := backend.GetEnv(req.Env, "FAKE_HOME")
	if home == "" {
		return "默认的人", nil
	}
	return strings.TrimSpace(readFile(filepath.Join(home, "who"))), nil
}

func wealthy(t *testing.T, handle func(call) (string, error)) (*harness, *rich) {
	h := setup(t, handle)
	h.c.Close()
	r := &rich{runner: runner{h}, sh: `echo "打开 https://login.example/?state=abc 登录"; read code; echo "$code@x" > "$FAKE_HOME/who"`,
		quota: func(backend.Request) (backend.Quota, error) { return backend.Quota{At: time.Now()}, nil }}
	h.be = r
	h.env = []string{"FAKE_KEY=原来的"}
	h.open()
	return h, r
}

func TestAccounts(t *testing.T) {
	h, r := wealthy(t, nil)
	if _, err := h.c.SaveAccount("", "claude", " "); err == nil {
		t.Fatal("没名字")
	}
	id, err := h.c.SaveAccount("", "claude", "公司")
	must(t, err)
	if _, err := h.c.SaveAccount("", "claude", "公司"); err == nil {
		t.Fatal("重名")
	}
	must(t, h.c.StartLogin("claude", id))
	must(t, h.c.StartLogin("claude", id)) // 再点一次不会开第二个
	h.wait("拿到登录网址", func() bool { return h.c.State().Logins["claude/"+id].URL == "https://login.example/?state=abc" })
	if h.c.LoginCode("claude", id, "a\nb") == nil {
		t.Fatal("不能夹带换行")
	}
	must(t, h.c.LoginCode("claude", id, "me"))
	h.wait("登录完成", func() bool { l := h.c.State().Logins["claude/"+id]; return l.Done && l.Problem == "" })
	list, err := h.c.Accounts("claude")
	must(t, err)
	if len(list) != 2 || list[0].Who != "默认的人" || !list[0].Active || list[1].Who != "me@x" || list[1].Active {
		t.Fatalf("%+v", list)
	}
	env := func() []string { h.send("@开发 你好"); h.idle(); return h.f.calls[len(h.f.calls)-1].req.Env }
	if e := env(); !slices.Contains(e, "FAKE_KEY=原来的") {
		t.Fatal(e)
	}
	must(t, h.c.UseAccount("claude", id))
	s := h.c.State().Settings
	s.Accounts = nil // 界面手里的旧设置存回来，不能把账号换回去
	must(t, h.c.SaveSettings(s))
	h.c.Close()
	h.open()
	if e := env(); slices.Contains(e, "FAKE_KEY=原来的") || backend.GetEnv(e, "FAKE_HOME") != filepath.Join(h.dir, "accounts", id) {
		t.Fatal("换账号没生效", e)
	}
	if h.c.DeleteAccount(id) == nil {
		t.Fatal("正在用的不能删")
	}
	must(t, h.c.UseAccount("claude", ""))
	must(t, h.c.DeleteAccount(id))
	if _, err := os.Stat(filepath.Join(h.dir, "accounts", id)); err == nil || h.c.UseAccount("claude", id) == nil {
		t.Fatal("没删干净")
	}
	// 登录失败、取消。
	id, _ = h.c.SaveAccount("", "claude", "家里")
	r.sh = "echo secret-state; exit 3"
	must(t, h.c.StartLogin("claude", id))
	h.wait("说没成", func() bool { return h.c.State().Logins["claude/"+id].Problem != "" })
	if strings.Contains(h.c.State().Logins["claude/"+id].Problem, "secret") {
		t.Fatal("把命令输出露出去了")
	}
	r.sh = "sleep 30"
	must(t, h.c.StartLogin("claude", id))
	h.c.CancelLogin("claude", id)
	h.wait("取消后没了", func() bool { _, on := h.c.State().Logins["claude/"+id]; return !on })
}

func TestQuota(t *testing.T) {
	h, r := wealthy(t, func(c call) (string, error) {
		backend.Report(c.obs, backend.Quota{Windows: []backend.Window{{Name: "5 小时", Used: 44}}})
		return "好", nil
	})
	h.f.tokens = backend.Tokens{In: 1000, Cached: 900, Out: 10}
	asked := 0
	r.quota = func(backend.Request) (backend.Quota, error) {
		asked++
		if asked == 2 {
			return backend.Quota{}, errors.New("断网")
		}
		return backend.Quota{Plan: "max", At: time.Now(), Problem: "查不到"}, nil
	}
	if q, err := h.c.Quota("claude", false); err != nil || q.Problem == "" || q.Windows == nil {
		t.Fatal(q, err)
	}
	h.send("@开发 你好")
	h.idle()
	q := h.c.State().Quotas["claude"]
	if len(q.Windows) != 1 || q.Windows[0].Used != 44 || q.Plan != "max" {
		t.Fatal("干活时顺便收到的额度", q)
	}
	if q, _ := h.c.Quota("claude", false); asked != 1 || len(q.Windows) != 1 {
		t.Fatal("刚知道的不用再查")
	}
	if _, err := h.c.Quota("claude", true); err == nil || len(h.c.State().Quotas["claude"].Windows) != 1 {
		t.Fatal("查失败不能丢掉已知的")
	}
	if q, err := h.c.Quota("claude", true); err != nil || len(q.Windows) != 1 || q.Problem != "" {
		t.Fatal(q, err)
	}
	h.send("@开发 @助理 再来")
	h.idle()
	h.c.Close()
	h.open()
	u := h.c.Usages()
	if len(u) != 2 || u[0].BotID != h.bot("开发").ID || u[0].Today.In != 2000 || u[0].Week.Out != 20 {
		t.Fatalf("%+v", u)
	}
	_ = model.UserID
}
