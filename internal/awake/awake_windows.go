package awake

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel   = syscall.NewLazyDLL("kernel32.dll")
	setState = kernel.NewProc("SetThreadExecutionState")
	power    = kernel.NewProc("GetSystemPowerStatus")
)

const (
	continuous = 0x80000000
	system     = 0x00000001
)

// hold 这个设置跟着线程走，所以占住一个线程。
func hold(plugged bool) func() {
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer func() { _, _, _ = setState.Call(continuous) }()
		for {
			want := uintptr(continuous | system)
			if plugged && !onPower() {
				want = continuous
			}
			_, _, _ = setState.Call(want)
			select {
			case <-done:
				return
			case <-time.After(time.Minute): // 插拔电源后跟着变
			}
		}
	}()
	return func() { close(done) }
}

// onPower 说现在插着电没有。问不出来当没插。
func onPower() bool {
	var s [12]byte // SYSTEM_POWER_STATUS，第一个字节是电源
	ok, _, _ := power.Call(uintptr(unsafe.Pointer(&s[0])))
	return ok != 0 && s[0] == 1
}
