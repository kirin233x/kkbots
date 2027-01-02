package awake

import (
	"os"
	"os/exec"
	"strconv"
)

// hold 用系统自带的 caffeinate。带上 -w，应用意外退出它也会跟着停。
func hold() func() {
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-s", "-w", strconv.Itoa(os.Getpid()))
	if cmd.Start() != nil {
		return func() {}
	}
	return func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}
