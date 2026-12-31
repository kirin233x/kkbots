// Package wire 启动一个后端进程，按「一行一个 JSON」收发消息，并记下原始收发内容。
package wire

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sync"
	"syscall"
	"time"
)

// Msg 是一条解析后的 JSON 消息。
type Msg = map[string]any

// Proc 是一个正在运行的后端进程。
type Proc struct {
	In    chan Msg // 后端发来的消息；进程退出后关闭
	cmd   *exec.Cmd
	stdin io.WriteCloser
	log   io.Writer
	mu    sync.Mutex
	done  chan struct{}
}

// 日志里不能出现密钥（项目规则 6）。
var secretRe = regexp.MustCompile(`(?i)(sk-[A-Za-z0-9_\-]{8,}|bearer\s+[A-Za-z0-9._\-]{8,}|("(?:api[_-]?key|authorization|token|secret)"\s*:\s*")[^"]+)`)

func redact(s string) string {
	return secretRe.ReplaceAllString(s, "${2}[已打码]")
}

// Start 启动进程。log 收原始收发内容（已打码），可以是 io.Discard。
func Start(log io.Writer, dir string, env []string, name string, args ...string) (*Proc, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	setProcessGroup(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	p := &Proc{In: make(chan Msg, 1024), cmd: cmd, stdin: stdin, log: log, done: make(chan struct{})}
	cmd.Stderr = &prefixWriter{p: p, prefix: "err "}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			p.logf("<-- %s", line)
			var m Msg
			if json.Unmarshal([]byte(line), &m) == nil {
				p.In <- m
			}
		}
		_ = cmd.Wait()
		close(p.In)
		close(p.done)
	}()
	return p, nil
}

func (p *Proc) logf(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fmt.Fprintln(p.log, redact(fmt.Sprintf(format, args...)))
}

// Send 发一行 JSON 给后端。
func (p *Proc) Send(m any) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	p.logf("--> %s", b)
	_, err = p.stdin.Write(append(b, '\n'))
	return err
}

// Pid 返回进程号。
func (p *Proc) Pid() int { return p.cmd.Process.Pid }

// Close 关掉输入让后端自己退出，超时则杀掉。返回是否是自己退出的。
func (p *Proc) Close(timeout time.Duration) bool {
	_ = p.stdin.Close()
	select {
	case <-p.done:
		return true
	case <-time.After(timeout):
		p.Kill()
		return false
	}
}

// Signal 给后端进程发信号，返回它是否在 timeout 内退出。
func (p *Proc) Signal(sig os.Signal, timeout time.Duration) bool {
	_ = p.cmd.Process.Signal(sig)
	select {
	case <-p.done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// Kill 只杀后端进程本身（模拟应用崩溃），不杀它的子进程。
func (p *Proc) Kill() {
	_ = p.cmd.Process.Signal(syscall.SIGKILL)
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		fmt.Fprintln(os.Stderr, "警告：进程被杀后 5 秒仍未结束（可能有子进程占着输出管道）")
	}
}

type prefixWriter struct {
	p      *Proc
	prefix string
}

func (w *prefixWriter) Write(b []byte) (int, error) {
	w.p.logf("%s%s", w.prefix, b)
	return len(b), nil
}

// Get 按路径取嵌套字段，取不到返回 nil。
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
