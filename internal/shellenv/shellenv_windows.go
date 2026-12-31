//go:build windows

// Package shellenv 从登录 shell 读环境变量。Windows 上图形程序本来就带着用户环境。
package shellenv

// Load 在 Windows 上什么都不做。
func Load() error { return nil }
