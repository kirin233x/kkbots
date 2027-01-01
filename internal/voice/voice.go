// Package voice 管语音输入的小助手：启动、转发它听到的字、停下来。
// 助手是单独的程序，这里只认它一行一个 JSON 的输出，不关心它怎么识别。
package voice

import (
	"errors"
	"os"
	"sync"
	"time"

	"github.com/kirin233x/kkbots/internal/backend/proc"
)

// Heard 是助手报上来的一条。
type Heard struct {
	Text    string  `json:"text,omitempty"`    // 到现在为止听到的全部
	Level   float64 `json:"level,omitempty"`   // 音量，0 到 1
	Ready   bool    `json:"ready,omitempty"`   // 开始听了
	Problem string  `json:"problem,omitempty"` // 听不了的原因
	Done    bool    `json:"done,omitempty"`    // 结束了
}

// Listener 一次只听一路。
type Listener struct {
	Bin  string // 助手程序，没有就不能用
	Emit func(Heard)

	mu sync.Mutex
	p  *proc.Proc
}

// Ready 说这台机器上能不能用。
func (l *Listener) Ready() bool {
	if l == nil || l.Bin == "" {
		return false
	}
	st, err := os.Stat(l.Bin)
	return err == nil && !st.IsDir()
}

// Start 开始听。words 是容易听错的词，例如成员的名字。
func (l *Listener) Start(words []string) error {
	if !l.Ready() {
		return errors.New("这台机器上不能语音输入")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.p != nil {
		return errors.New("已经在听了")
	}
	p, err := proc.Start("", os.Environ(), l.Bin, words...)
	if err != nil {
		return errors.New("语音助手没跑起来")
	}
	l.p = p
	go l.pump(p)
	return nil
}

func (l *Listener) pump(p *proc.Proc) {
	done := false
	for m := range p.In {
		var h Heard
		h.Text, h.Problem = proc.Str(m, "text"), proc.Str(m, "problem")
		h.Level, _ = m["level"].(float64)
		h.Ready, _ = m["listening"].(bool)
		if h.Done, _ = m["done"].(bool); h.Done {
			done = true
			l.free(p) // 先放开，界面收到结束后马上再点也行
		}
		if h != (Heard{}) {
			l.Emit(h)
		}
	}
	l.free(p)
	if !done { // 它自己崩了
		l.Emit(Heard{Problem: "语音助手意外停了", Done: true})
	}
}

func (l *Listener) free(p *proc.Proc) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.p == p {
		l.p = nil
	}
}

// Stop 不听了。助手会把最后一点结果报完再退出，赖着不走就结束它。
func (l *Listener) Stop() {
	l.mu.Lock()
	p := l.p
	l.mu.Unlock()
	if p == nil {
		return
	}
	_ = p.Send(map[string]bool{"stop": true})
	time.AfterFunc(4*time.Second, func() {
		l.mu.Lock()
		stuck := l.p == p
		l.mu.Unlock()
		if stuck {
			p.Kill()
		}
	})
}
