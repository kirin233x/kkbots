//go:build !windows

// Package lock 保证同一个数据目录只有一个进程在干活，否则活会被做两遍。
package lock

import (
	"errors"
	"os"
	"syscall"
)

// ErrHeld 表示已经有别的进程拿着锁。
var ErrHeld = errors.New("应用已经在运行")

// Acquire 拿锁，进程退出时自动释放。
func Acquire(path string) (release func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, ErrHeld
	}
	return func() { f.Close() }, nil
}
