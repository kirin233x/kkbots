// dev 在电脑上跑手机那头，用浏览器当手机看，开发和走查用。
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/kirin233x/kkbots/internal/phone"
)

type vault string

func (v vault) Load() string           { b, _ := os.ReadFile(string(v)); return string(b) }
func (v vault) Save(text string) error { return os.WriteFile(string(v), []byte(text), 0o600) }

type events struct{}

func (events) Notify(_ int64, kind, title, body, _ string) {
	fmt.Println("通知", kind, title, "|", body)
}
func (events) Gone() { fmt.Println("断开") }

func main() {
	if len(os.Args) < 2 {
		fmt.Println("用法: dev <存放目录>")
		os.Exit(1)
	}
	dir := os.Args[1]
	_ = os.MkdirAll(dir, 0o700)
	c := phone.New(dir, vault(filepath.Join(dir, "bond")), events{})
	c.Dev = "android"
	if t := os.Getenv("KKBOTS_DEV_PUSH"); t != "" { // 假装是拿到了推送编号的 iPhone
		c.Dev = "ios"
		c.SetPush(t, "com.kirin233x.kkbots")
	}
	u, err := c.Open()
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	c.Listen()
	fmt.Println("手机", u)
	select {}
}
