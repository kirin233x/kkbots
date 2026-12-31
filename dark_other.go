//go:build windows || (gui && !darwin)

package main

// systemDark 其他系统先按浅色处理，只影响打开瞬间的底色。
func systemDark() bool { return false }
