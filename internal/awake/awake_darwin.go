package awake

import (
	"os"
	"os/exec"
	"strconv"
)

// hold 用系统自带的 caffeinate。带上 -w，应用意外退出它也会跟着停。
func hold(plugged bool) func() {
	how := "-is"
	if plugged {
		how = "-s" // 系统自己会看有没有插电
	}
	cmd := exec.Command("/usr/bin/caffeinate", how, "-w", strconv.Itoa(os.Getpid()))
	if cmd.Start() != nil {
		return func() {}
	}
	return func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}
