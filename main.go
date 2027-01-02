// kkbots：本机的多 bot 群聊应用。
//
//	kkbots              打开应用窗口
//	kkbots serve        不开窗口，用浏览器访问
//	kkbots tool <命令>  bot 在任务里调用应用的入口
//	kkbots guard        后端的钩子程序，动手前问应用能不能做
package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kirin233x/kkbots/internal/app"
	"github.com/kirin233x/kkbots/internal/awake"
	"github.com/kirin233x/kkbots/internal/remote"
	"github.com/kirin233x/kkbots/internal/shellenv"
	"github.com/kirin233x/kkbots/internal/web"
)

//go:embed all:frontend
var frontend embed.FS

func assets() fs.FS {
	sub, err := fs.Sub(frontend, "frontend")
	if err != nil {
		panic(err)
	}
	return sub
}

func main() {
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "tool":
		err = tool(args)
	case "guard":
		os.Exit(guard())
	case "serve":
		err = serve(args)
	case "help", "-h", "--help":
		fmt.Println("用法: kkbots [serve [--port 端口] | tool <命令> [JSON]]")
	default:
		err = desktop()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// tool 把命令转给正在运行的应用。参数是 JSON，可以放在命令行或标准输入。
func tool(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("用法: kkbots tool <命令> [JSON]")
	}
	url, token := os.Getenv("KKBOTS_URL"), os.Getenv("KKBOTS_TICKET")
	if url == "" || token == "" {
		return fmt.Errorf("这个命令只能在 bot 的任务里用")
	}
	var body []byte
	if len(args) > 1 {
		body = []byte(args[1])
	} else if st, err := os.Stdin.Stat(); err == nil && st.Mode()&os.ModeCharDevice == 0 {
		body, _ = io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	}
	req, err := http.NewRequest(http.MethodPost, url+"/tool/"+args[0], bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("authorization", "Bearer "+token)
	// 本机接口不走代理。
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{Proxy: nil}}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("连不上应用: %w", err)
	}
	defer res.Body.Close()
	var out struct {
		OK    bool   `json:"ok"`
		Data  string `json:"data"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return err
	}
	if !out.OK {
		return fmt.Errorf("%s", out.Error)
	}
	fmt.Println(out.Data)
	return nil
}

// guard 把钩子的输入转给应用，等它回答。用户要点卡片时会一直等。
// 出任何问题都用退出码 2 表示拦下。
func guard() int {
	stop := func(why string) int {
		fmt.Fprintln(os.Stderr, why)
		return 2
	}
	url := os.Getenv("KKBOTS_GUARD")
	if url == "" {
		return stop("没有连上 kkbots，先不执行")
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	res, err := client.Post(url, "application/json", os.Stdin)
	if err != nil {
		return stop("kkbots 没有回应，先不执行")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		return stop("kkbots 没有回应，先不执行")
	}
	_, _ = os.Stdout.Write(body)
	return 0
}

// phones 开手机绑定。开不了不影响别的，说一声就行。
func phones(a *app.App) *remote.Host {
	var addrs []string
	if v := os.Getenv("KKBOTS_PHONE_ADDRS"); v != "" { // 测试和演示时指定地址
		addrs = strings.Split(v, ",")
	}
	var apple []string
	if v := os.Getenv("KKBOTS_APNS"); v != "" { // 测试时指向假的苹果
		apple = strings.Split(v, ",")
	}
	h, err := remote.Open(remote.Options{Dir: a.DataDir, API: &web.UI{Core: a.Core, Assets: assets(), Phone: true}, Assets: assets(), Subscribe: a.Core.Subscribe, Awake: (&awake.Keeper{Plugged: true}).Set, Addrs: addrs, Apple: apple})
	if err != nil {
		fmt.Fprintln(os.Stderr, "手机连接不可用:", err)
	}
	return h
}

func serve(args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := flags.Int("port", 8765, "监听端口（只监听本机）")
	if err := flags.Parse(args); err != nil {
		return err
	}
	_ = shellenv.Load()
	a, err := app.Open()
	if err != nil {
		return err
	}
	defer a.Close()
	token := os.Getenv("KKBOTS_WEB_TOKEN")
	if token == "" {
		token = web.Token()
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}
	ph := phones(a)
	if ph != nil {
		defer ph.Close()
	}
	srv := &http.Server{Handler: &web.UI{Core: a.Core, Assets: assets(), Token: token, Phones: ph}, ReadHeaderTimeout: 10 * time.Second}
	fmt.Printf("kkbots 已启动，用浏览器打开：\n  http://%s/?token=%s\n数据目录：%s\n", listener.Addr(), token, a.DataDir)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		_ = srv.Close()
	}()
	if err := srv.Serve(listener); err != http.ErrServerClosed {
		return err
	}
	return nil
}
