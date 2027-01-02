// Package voice 管语音输入的小助手：启动、转发它听到的字、停下来。
// 助手是单独的程序，这里只认它一行一个 JSON 的输出，不关心它怎么识别。
package voice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/kirin233x/kkbots/internal/backend/proc"
)

// Heard 是助手报上来的一条。
type Heard struct {
	Text    string  `json:"text,omitempty"`    // 到现在为止听到的全部
	Level   float64 `json:"level,omitempty"`   // 音量，0 到 1
	Ready   bool    `json:"ready,omitempty"`   // 开始听了
	Online  bool    `json:"online,omitempty"`  // 这次没有限定在本机识别，可能会联网
	Problem string  `json:"problem,omitempty"` // 听不了的原因
	Done    bool    `json:"done,omitempty"`    // 结束了
}

// Status 是这台机器上语音输入的状态。
type Status struct {
	Helper bool   `json:"helper"` // 带没带助手
	Mic    string `json:"mic"`    // 麦克风叫什么，没有就是空
	Local  bool   `json:"local"`  // 能只在本机识别
	Speech int    `json:"speech"` // 语音识别的授权：0 还没问过，1 拒绝，2 受限制，3 允许
	Sound  int    `json:"sound"`  // 麦克风的授权，同上
}

// 没授权、麦克风没准备好时，助手收尾要等一会儿，别太快结束它。
const settle = 8 * time.Second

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

// Check 问助手这台机器的状态。不会弹权限对话框。
func (l *Listener) Check(ctx context.Context) (Status, error) {
	if !l.Ready() {
		return Status{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, l.Bin, "--check").Output()
	if err != nil {
		return Status{}, errors.New("语音助手没跑起来")
	}
	var s struct {
		Mic    string `json:"mic"`
		Local  bool   `json:"local"`
		Speech int    `json:"speech"`
		Sound  int    `json:"microphone"`
	}
	if err := json.Unmarshal(out, &s); err != nil {
		return Status{}, errors.New("语音助手没给出能看懂的状态")
	}
	return Status{Helper: true, Mic: s.Mic, Local: s.Local, Speech: s.Speech, Sound: s.Sound}, nil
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
		if local, ok := m["local"].(bool); ok && !local {
			h.Online = true
		}
		if h.Done, _ = m["done"].(bool); h.Done {
			done = true
			l.free(p) // 先放开，界面收到结束后马上再点也行
		}
		// 音量回到 0 也要报，不然界面上那一圈光缩不回去。
		_, level := m["level"]
		if h != (Heard{}) || level {
			l.Emit(h)
		}
	}
	l.free(p)
	if !done { // 它自己崩了
		l.Emit(Heard{Problem: crash(p.Stderr()), Done: true})
	}
}

// crash 把助手的异常退出换成人话。
func crash(stderr string) string {
	if strings.Contains(stderr, "format mismatch") {
		return "麦克风和系统对不上，多半是刚换了输入设备。再按一次试试"
	}
	return "语音助手意外停了。再按一次试试，还不行就到「设置 → 通用」里看语音输入的状态"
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
	time.AfterFunc(settle, func() {
		l.mu.Lock()
		stuck := l.p == p
		l.mu.Unlock()
		if stuck {
			p.Kill()
		}
	})
}
