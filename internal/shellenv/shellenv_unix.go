//go:build !windows

// Package shellenv 从登录 shell 读环境变量。从访达启动的应用拿不到终端里的 PATH 和网关地址。
package shellenv

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Load 把登录 shell 的环境变量并进当前进程。读不到就保持原样。
func Load() error {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	const mark = "__KKBOTS_ENV__"
	// -i 让 .zshrc 里设的变量也生效。
	cmd := exec.CommandContext(ctx, shell, "-ilc", "printf "+mark+"; env -0; printf "+mark)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	parts := bytes.Split(out, []byte(mark))
	if len(parts) < 3 {
		return err
	}
	for _, kv := range strings.Split(string(parts[1]), "\x00") {
		k, v, ok := strings.Cut(kv, "=")
		if ok && k != "" && k != "SHLVL" && k != "PWD" && k != "OLDPWD" && k != "_" {
			_ = os.Setenv(k, v)
		}
	}
	return nil
}
