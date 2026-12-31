//go:build !windows

package wire

import (
	"os/exec"
	"syscall"
)

// 让后端单独成组，避免终端里的 Ctrl+C 直接打到它。
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
