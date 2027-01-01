package voice

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func helper(t *testing.T, body string) (*Listener, chan Heard) {
	if runtime.GOOS == "windows" {
		t.Skip("用 sh 装成助手")
	}
	bin := filepath.Join(t.TempDir(), "listen")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	ch := make(chan Heard, 20)
	return &Listener{Bin: bin, Emit: func(h Heard) { ch <- h }}, ch
}

func next(t *testing.T, ch chan Heard) Heard {
	t.Helper()
	select {
	case h := <-ch:
		return h
	case <-time.After(8 * time.Second):
		t.Fatal("没有动静")
	}
	return Heard{}
}

func TestListen(t *testing.T) {
	l, ch := helper(t, `echo '{"listening":true,"local":true}'; echo "{\"text\":\"你好，$1\"}"; echo '{"level":0.5}'; read x; echo '{"text":"你好，开发。"}'; echo '{"done":true}'`)
	if err := l.Start([]string{"开发"}); err != nil {
		t.Fatal(err)
	}
	if l.Start(nil) == nil {
		t.Fatal("同时听两路")
	}
	if h := next(t, ch); !h.Ready {
		t.Fatal(h)
	}
	if h := next(t, ch); h.Text != "你好，开发" {
		t.Fatal(h)
	}
	if h := next(t, ch); h.Level != 0.5 {
		t.Fatal(h)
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

func TestBrokenHelper(t *testing.T) {
	l, ch := helper(t, `echo '{"listening":true}'; exit 5`)
	if err := l.Start(nil); err != nil {
		t.Fatal(err)
	}
	next(t, ch)
	if h := next(t, ch); !h.Done || h.Problem == "" {
		t.Fatal("崩了要说", h)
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
