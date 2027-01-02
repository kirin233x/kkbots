package voice

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/backend/proc"
)

func helper(t *testing.T, body string) (*Listener, chan Heard) {
	if runtime.GOOS == "windows" {
		t.Skip("用 sh 装成助手")
	}
	bin := filepath.Join(t.TempDir(), "listen")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncase \"$1\" in --check) "+checkBody+"; exit 0;; esac\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	ch := make(chan Heard, 40)
	return &Listener{Bin: bin, Emit: func(h Heard) { ch <- h }}, ch
}

// 假助手对 --check 的回答。
const checkBody = `echo '{"ok":true,"available":true,"local":true,"speech":3,"microphone":3,"mic":"内置麦克风"}'`

func next(t *testing.T, ch chan Heard) Heard {
	t.Helper()
	select {
	case h := <-ch:
		return h
	case <-time.After(20 * time.Second):
		t.Fatal("没有动静")
	}
	return Heard{}
}

func TestListen(t *testing.T) {
	l, ch := helper(t, `echo '{"listening":true,"local":true}'; echo "{\"text\":\"你好，$1\"}"; echo '{"level":0.5}'; echo '{"level":0}'; read x; echo '{"text":"你好，开发。"}'; echo '{"done":true}'`)
	if err := l.Start([]string{"开发"}); err != nil {
		t.Fatal(err)
	}
	if l.Start(nil) == nil {
		t.Fatal("同时听两路")
	}
	if h := next(t, ch); !h.Ready || h.Online {
		t.Fatal(h)
	}
	if h := next(t, ch); h.Text != "你好，开发" {
		t.Fatal(h)
	}
	if h := next(t, ch); h.Level != 0.5 {
		t.Fatal(h)
	}
	if h := next(t, ch); h.Level != 0 || h.Done || h.Text != "" {
		t.Fatal("音量回到 0 也要报，不然界面上的光缩不回去", h)
	}
	l.Stop()
	if h := next(t, ch); h.Text != "你好，开发。" {
		t.Fatal("停下后最后一点结果要给出来", h)
	}
	if h := next(t, ch); !h.Done {
		t.Fatal(h)
	}
	if err := l.Start(nil); err != nil {
		t.Fatal("停了以后要能再开始", err)
	}
	l.Stop()
}

func TestOnline(t *testing.T) {
	l, ch := helper(t, `echo '{"listening":true,"local":false}'; read x; echo '{"done":true}'`)
	if err := l.Start(nil); err != nil {
		t.Fatal(err)
	}
	if h := next(t, ch); !h.Ready || !h.Online {
		t.Fatal("没限定在本机识别要告诉界面", h)
	}
	l.Stop()
}

func TestBrokenHelper(t *testing.T) {
	l, ch := helper(t, `echo '{"listening":true}'; exit 5`)
	if err := l.Start(nil); err != nil {
		t.Fatal(err)
	}
	next(t, ch)
	if h := next(t, ch); !h.Done || !strings.Contains(h.Problem, "意外停了") {
		t.Fatal("崩了要说", h)
	}
	l, ch = helper(t, `echo '{"listening":true}'; echo 'Failed to create tap due to format mismatch' >&2; kill -ABRT $$`)
	if err := l.Start(nil); err != nil {
		t.Fatal(err)
	}
	next(t, ch)
	if h := next(t, ch); !h.Done || !strings.Contains(h.Problem, "输入设备") {
		t.Fatal("对不上格式要说人话", h)
	}
	l, ch = helper(t, `echo '{"listening":true}'; trap '' INT TERM; while :; do sleep 1; done`)
	if err := l.Start(nil); err != nil {
		t.Fatal(err)
	}
	next(t, ch)
	l.Stop()
	if h := next(t, ch); !h.Done {
		t.Fatal("赖着不走要结束它", h)
	}
	if (&Listener{Bin: "/没有"}).Ready() || (*Listener)(nil).Ready() || (&Listener{}).Start(nil) == nil {
		t.Fatal("没有助手就不能用")
	}
}

func TestCheck(t *testing.T) {
	l, _ := helper(t, `:`)
	st, err := l.Check(context.Background())
	if err != nil || st != (Status{Helper: true, Mic: "内置麦克风", Local: true, Speech: 3, Sound: 3}) {
		t.Fatal(st, err)
	}
	for _, l := range []*Listener{{Bin: "/没有"}, nil, {}} {
		if st, err := l.Check(context.Background()); err != nil || st != (Status{}) {
			t.Fatal("没有助手就说不带，不算出错", st, err)
		}
	}
	bad := &Listener{Bin: filepath.Join(t.TempDir(), "listen")}
	_ = os.WriteFile(bad.Bin, []byte("#!/bin/sh\necho '不是 JSON'\n"), 0o700)
	if _, err := bad.Check(context.Background()); err == nil {
		t.Fatal("助手胡说要算出错")
	}
}

// 真的助手：没有麦克风时要好好说，有麦克风时别去动用户的麦克风；再用系统合成的语音回放一遍，看识别这条路通不通。
//
//	KKBOTS_LISTEN=/路径/kkbots-listen go test ./internal/voice -run Real
func TestRealHelper(t *testing.T) {
	bin := os.Getenv("KKBOTS_LISTEN")
	if bin == "" || runtime.GOOS != "darwin" {
		t.Skip("设 KKBOTS_LISTEN 为编好的 kkbots-listen 再跑")
	}
	l := &Listener{Bin: bin}
	ctx := context.Background()
	st, err := l.Check(ctx)
	if err != nil || !st.Helper {
		t.Fatal(st, err)
	}
	t.Logf("状态：%+v", st)
	if st.Mic == "" {
		ch := make(chan Heard, 20)
		l.Emit = func(h Heard) { ch <- h }
		if err := l.Start([]string{"主管"}); err != nil {
			t.Fatal(err)
		}
		heard := []Heard{}
		for h := next(t, ch); !h.Done; h = next(t, ch) {
			heard = append(heard, h)
		}
		// 这台机器没有麦克风：不该弹权限，也不该说「意外停了」。
		if st.Speech == 3 && st.Sound == 3 {
			for _, h := range heard {
				if h.Ready {
					t.Fatal("没有麦克风却说开始听了", h)
				}
			}
		}
		if len(heard) != 1 || !strings.Contains(heard[0].Problem, "麦克风") || strings.Contains(heard[0].Problem, "意外") {
			t.Fatal("没有麦克风要说清楚", heard)
		}
	}
	if st.Speech != 3 {
		t.Skip("这台机器还没给语音识别授权，回放不了")
	}
	audio := filepath.Join(t.TempDir(), "say.aiff")
	// 慢一点说，系统识别得准一些。
	if err := exec.Command("say", "-v", "Tingting", "-r", "150", "-o", audio, "帮我把登录页的表单校验补上").Run(); err != nil {
		t.Skip("这台机器没有中文合成语音，造不出测试音频")
	}
	p, err := proc.Start("", os.Environ(), bin, "--from", audio, "主管")
	if err != nil {
		t.Fatal(err)
	}
	var text, problem string
	done := false
	for m := range p.In {
		if t := proc.Str(m, "text"); t != "" {
			text = t
		}
		problem = proc.Str(m, "problem")
		done, _ = m["done"].(bool)
	}
	if !done || problem != "" || text == "" {
		t.Fatalf("回放没听出字：done=%v problem=%q text=%q stderr=%s", done, problem, text, p.Stderr())
	}
	hits := 0
	for _, w := range []string{"登录页", "表单", "校验", "补上"} {
		if strings.Contains(text, w) {
			hits++
		}
	}
	t.Logf("回放听到：%q", text)
	if hits < 2 {
		t.Fatalf("听出来的字和说的差得远：%q", text)
	}
}
