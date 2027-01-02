//go:build !darwin && !windows

package awake

func hold() func() { return func() {} }
