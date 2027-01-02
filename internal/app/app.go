// Package app 把引擎、后端和接口装起来，桌面版和网页版共用。
package app

import (
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/awake"
	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/backend/antigravity"
	"github.com/kirin233x/kkbots/internal/backend/claude"
	"github.com/kirin233x/kkbots/internal/backend/codex"
	"github.com/kirin233x/kkbots/internal/backend/demo"
	"github.com/kirin233x/kkbots/internal/backend/dsh"
	"github.com/kirin233x/kkbots/internal/core"
	"github.com/kirin233x/kkbots/internal/lock"
	"github.com/kirin233x/kkbots/internal/web"
)

// App 是一个跑起来的应用。
type App struct {
	Core    *core.Core
	DataDir string
	tools   net.Listener
	release func()
}

// DataDir 返回数据目录。KKBOTS_DATA 可以覆盖。
func DataDir() (string, error) {
	if d := os.Getenv("KKBOTS_DATA"); d != "" {
		return filepath.Abs(d)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "kkbots"), nil
}

// 从别的智能体会话里启动应用时，这些变量会让后端以为自己是子会话。
var nested = []string{"CLAUDECODE", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_CHILD_SESSION",
	"CLAUDE_PID", "CLAUDE_CODE_MESSAGING_SOCKET", "CLAUDE_CODE_MESSAGING_TOKEN",
	"CODEX_THREAD_ID", "CODEX_SANDBOX", "CODEX_SANDBOX_NETWORK_DISABLED"}

func baseEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return strings.HasPrefix(k, "KKBOTS_") || slices.Contains(nested, k)
	})
}

// Open 打开应用并开始干活。
func Open() (*App, error) {
	dir, err := DataDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	release, err := lock.Acquire(filepath.Join(dir, "lock"))
	if err != nil {
		return nil, err
	}
	bin, err := os.Executable()
	if err != nil {
		release()
		return nil, err
	}
	workdir := os.Getenv("KKBOTS_WORKDIR")
	if workdir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			release()
			return nil, err
		}
		workdir = filepath.Join(home, "kkbots-workspace")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		release()
		return nil, err
	}
	backends := map[string]backend.Backend{"claude": claude.New(), "codex": codex.New(), "antigravity": antigravity.New(), "dsh": dsh.New()}
	// 演示模式：只用脚本假后端，不调用任何模型。
	if v := os.Getenv("KKBOTS_DEMO"); v != "" {
		slow, _ := strconv.Atoi(v) // 大于 1 时放慢几倍，给界面走查留出操作的时间
		act := func(name string, order int) *demo.Backend {
			b := demo.New(name, order)
			b.Delay *= time.Duration(max(slow, 1))
			return b
		}
		backends = map[string]backend.Backend{"claude": demo.Rich{Backend: act("Claude Code", 1)}, "codex": demo.Rich{Backend: act("Codex", 2)}, "antigravity": act("Antigravity", 3)}
	}
	// 副本的路径不能有空格，很多编译工具受不了；macOS 的数据目录里有。
	copies := ""
	if home, err := os.UserHomeDir(); err == nil && os.Getenv("KKBOTS_DATA") == "" {
		copies = filepath.Join(home, ".kkbots", "copies")
	}
	c, err := core.Open(core.Options{
		Copies:  copies,
		Awake:   new(awake.Keeper).Set,
		DataDir: dir, Backends: backends, BaseEnv: baseEnv(), Workdir: workdir,
		ToolBin: bin, ToolURL: "http://" + listener.Addr().String(), Minute: time.Minute,
	})
	if err != nil {
		listener.Close()
		release()
		return nil, err
	}
	a := &App{Core: c, DataDir: dir, tools: listener, release: release}
	srv := &http.Server{Handler: web.ToolHandler(func() *core.Core { return c }), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, net.ErrClosed) {
			panic(err)
		}
	}()
	c.Start()
	return a, nil
}

// Close 停掉正在干的活（下次打开接着做）。
func (a *App) Close() {
	a.Core.Close()
	a.tools.Close()
	a.release()
}
