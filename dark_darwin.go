package main

import (
	"os/exec"
	"strings"
)

// systemDark 在窗口创建之前就要知道，那时 Wails 还读不到。浅色时这个键不存在，命令会报错。
func systemDark() bool {
	out, err := exec.Command("/usr/bin/defaults", "read", "-g", "AppleInterfaceStyle").Output()
	return err == nil && strings.TrimSpace(string(out)) == "Dark"
}
