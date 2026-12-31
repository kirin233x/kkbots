//go:build windows

package wire

import "os/exec"

func setProcessGroup(*exec.Cmd) {}
