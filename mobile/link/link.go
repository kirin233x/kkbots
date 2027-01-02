// Package link 是给 iPhone 和安卓应用调的入口，用 gomobile 打包。里面的事都在 internal/phone。
package link

import "github.com/kirin233x/kkbots/internal/phone"

// Vault 由手机应用实现：存在系统的安全存储里。
type Vault interface {
	Load() string
	Save(text string) error
}

// Events 由手机应用实现。
type Events interface {
	Notify(id int64, kind, title, body, chatID string)
	Gone()
}

// Computer 是绑定的那台电脑。
type Computer struct{ c *phone.Client }

// Connect 打开。dir 放界面的缓存。
func Connect(dir string, v Vault, e Events) *Computer { return &Computer{phone.New(dir, v, e)} }

// Open 返回网页视图要打开的网址。从后台回来时要再调一次。
func (l *Computer) Open() (string, error) { return l.c.Open() }

// Pair 用二维码里的内容绑定，会等到有结果才返回，别在主线程调。
func (l *Computer) Pair(text, name, platform string) error { return l.c.Pair(text, name, platform) }

// Paired 说绑定了没有。
func (l *Computer) Paired() bool { return l.c.Paired() }

// Moved 在换网络、从后台回来时调，别在主线程调。
func (l *Computer) Moved() { l.c.Moved() }

// Listen 开始等通知。
func (l *Computer) Listen() { l.c.Listen() }

// Quiet 不再等通知。
func (l *Computer) Quiet() { l.c.Quiet() }

// SetPush 记下苹果给的推送编号，连上电脑时报过去。别在主线程调。
func (l *Computer) SetPush(token, topic string) { l.c.SetPush(token, topic) }
