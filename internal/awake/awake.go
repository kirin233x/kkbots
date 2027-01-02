// Package awake 在 bot 干活时不让电脑自动睡眠。合上盖子还是会睡，那个拦不住。
package awake

import "sync"

// Keeper 记住现在是不是拦着。
type Keeper struct {
	Plugged bool // 只在插着电时拦

	mu   sync.Mutex
	stop func()
}

// Set 打开或放开。重复调用没有影响。
func (k *Keeper) Set(on bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	switch {
	case on && k.stop == nil:
		k.stop = hold(k.Plugged)
	case !on && k.stop != nil:
		k.stop()
		k.stop = nil
	}
}
