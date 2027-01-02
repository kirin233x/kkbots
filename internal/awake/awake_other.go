//go:build !darwin && !windows

package awake

func hold(bool) func() { return func() {} }
