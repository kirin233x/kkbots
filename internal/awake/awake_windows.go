package awake

import (
	"runtime"
	"syscall"
)

var setState = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")

const (
	continuous = 0x80000000
	system     = 0x00000001
)

// hold 这个设置跟着线程走，所以占住一个线程。
func hold() func() {
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		_, _, _ = setState.Call(continuous | system)
		<-done
		_, _, _ = setState.Call(continuous)
	}()
	return func() { close(done) }
}
