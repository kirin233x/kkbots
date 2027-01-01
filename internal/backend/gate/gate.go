// Package gate 是授权口：后端动手前跑钩子程序（kkbots guard），钩子把内容交到这里，等一个答复。
// 只监听本机，地址里带一次性的随机路径。
package gate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"sync"
)

// Gate 是一次运行用的授权口。
type Gate struct {
	URL  string
	Ctx  context.Context // 关掉后取消，等用户点卡片的请求靠它放手
	path string
	l    net.Listener
	done context.CancelFunc
	once sync.Once
}

// Open 占好端口，但先不接请求。
func Open() (*Gate, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	g := &Gate{l: l, path: "/" + hex.EncodeToString(b[:])}
	g.URL = "http://" + l.Addr().String() + g.path
	g.Ctx, g.done = context.WithCancel(context.Background())
	return g, nil
}

// Serve 开始接请求。
func (g *Gate) Serve(h http.HandlerFunc) {
	go func() {
		_ = http.Serve(g.l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != g.path || r.Method != http.MethodPost {
				http.NotFound(w, r)
				return
			}
			h(w, r)
		}))
	}()
}

// Close 放掉还在等的请求并停止监听。可以重复调用。
func (g *Gate) Close() {
	g.once.Do(func() {
		g.done()
		_ = g.l.Close()
	})
}

// Bin 从环境变量里取应用自己的可执行文件，钩子命令用它。
func Bin(env []string) string {
	bin := "kkbots"
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "KKBOTS_BIN="); ok {
			bin = v
		}
	}
	return bin
}
