// Package proc 启动后端进程，按「一行一个 JSON」收发。
package proc

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Msg 是一条解析后的消息。
type Msg = map[string]any

// Proc 是一个运行中的后端进程。
type Proc struct {
	In    chan Msg // 进程退出后关闭
	cmd   *exec.Cmd
	stdin io.WriteCloser
	done  chan struct{}
	mu    sync.Mutex
	tail  []byte // 标准错误的最后一段
	err   error
}

// Start 启动进程。
func Start(dir string, env []string, name string, args ...string) (*Proc, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = dir, env
	setProcessGroup(cmd)
	// 子进程占着输出管道时，不无限等下去。
	cmd.WaitDelay = 2 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	r, w := io.Pipe()
	cmd.Stdout = w
	p := &Proc{In: make(chan Msg, 256), cmd: cmd, stdin: stdin, done: make(chan struct{})}
	cmd.Stderr = tailWriter{p}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		err := cmd.Wait()
		p.mu.Lock()
		p.err = err
		p.mu.Unlock()
		w.Close()
	}()
	go func() {
		defer close(p.done)
		defer close(p.In)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
		for sc.Scan() {
			var m Msg
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				p.In <- m
			}
		}
		_, _ = io.Copy(io.Discard, r)
	}()
	return p, nil
}

type tailWriter struct{ p *Proc }

func (t tailWriter) Write(b []byte) (int, error) {
	t.p.mu.Lock()
	defer t.p.mu.Unlock()
	t.p.tail = append(t.p.tail, b...)
	if len(t.p.tail) > 4096 {
		t.p.tail = t.p.tail[len(t.p.tail)-4096:]
	}
	return len(b), nil
}

// Stderr 返回标准错误的最后一段。
func (p *Proc) Stderr() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.TrimSpace(string(p.tail))
}

// Send 发一行 JSON。
func (p *Proc) Send(m any) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, err = p.stdin.Write(append(b, '\n'))
	return err
}

// Stop 温和地结束进程：关输入，再发中断和终止信号（后端会顺手停掉它启动的命令），最后强杀整组。
func (p *Proc) Stop() {
	_ = p.stdin.Close()
	drain := func(d time.Duration) bool {
		t := time.After(d)
		for {
			select {
			case _, ok := <-p.In:
				if !ok {
					return true
				}
			case <-t:
				return false
			}
		}
	}
	if drain(3 * time.Second) {
		return
	}
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		_ = p.cmd.Process.Signal(sig)
		if drain(3 * time.Second) {
			return
		}
	}
	killGroup(p.cmd)
	drain(5 * time.Second)
}

// Kill 直接结束整组进程，不等它收尾。
func (p *Proc) Kill() { killGroup(p.cmd) }

// Get 按路径取嵌套字段。
func Get(v any, path ...string) any {
	for _, k := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// Str 按路径取字符串。
func Str(v any, path ...string) string {
	s, _ := Get(v, path...).(string)
	return s
}
