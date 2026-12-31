//go:build !darwin && !windows && !gui

package main

// 这个构建没带窗口，直接提供网页版。
func desktop() error { return serve(nil) }
