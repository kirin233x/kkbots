//go:build darwin || windows || gui

package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/kirin233x/kkbots/internal/app"
	"github.com/kirin233x/kkbots/internal/core"
	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/remote"
	"github.com/kirin233x/kkbots/internal/shellenv"
	"github.com/kirin233x/kkbots/internal/voice"
	"github.com/kirin233x/kkbots/internal/web"
)

type host struct{ app *application.App }

func (h host) PickDirectory() (string, error) {
	return h.app.Dialog.OpenFile().SetTitle("选择工作目录").CanChooseDirectories(true).CanChooseFiles(false).
		CanCreateDirectories(true).PromptForSingleSelection()
}

func (h host) Reveal(path string) error { return reveal(path) }

func (h host) OpenFile(path string) error { return openFile(path) }

func (h host) SaveFile(name string, data []byte) (string, error) {
	path, err := h.app.Dialog.SaveFile().SetFilename(name).CanCreateDirectories(true).PromptForSingleSelection()
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o600)
}

// notifier 包一层：没打包成 .app 时系统通知用不了，不能让应用因此起不来。
type notifier struct {
	svc   *notifications.NotificationService
	ready atomic.Bool
}

func (n *notifier) ServiceName() string { return "kkbots.notifier" }

func (n *notifier) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	if runtime.GOOS == "darwin" {
		if exe, err := os.Executable(); err != nil || !strings.Contains(exe, ".app/Contents/MacOS/") {
			return nil
		}
	}
	if err := n.svc.ServiceStartup(ctx, options); err != nil {
		fmt.Fprintln(os.Stderr, "系统通知不可用:", err)
		return nil
	}
	n.ready.Store(true)
	go func() { _, _ = n.svc.RequestNotificationAuthorization() }()
	return nil
}

func (n *notifier) send(id string, note core.Notification) {
	if !n.ready.Load() {
		return
	}
	_ = n.svc.SendNotification(notifications.NotificationOptions{
		ID: id, Title: note.Title, Body: note.Body, ThreadID: note.ChatID,
		Data: map[string]interface{}{"chatId": note.ChatID},
	})
}

func desktop() error {
	_ = shellenv.Load()

	var handler atomic.Pointer[http.Handler]
	var window *application.WebviewWindow
	var opened *app.App
	var linked *remote.Host
	show := func() {
		if window == nil {
			return
		}
		window.Show()
		window.UnMinimise()
		window.Focus()
	}

	note := &notifier{svc: notifications.New()}
	// 换了数据目录的就是另一个实例（比如新版先开着试用，不影响正在干活的那个），不去叫醒原来那个。
	// 锁文件拿它当名字，所以目录路径要换成一小段摘要，不能带斜杠。
	unique := "com.kirin233x.kkbots"
	if os.Getenv("KKBOTS_DATA") != "" {
		if d, err := app.DataDir(); err == nil {
			sum := sha256.Sum256([]byte(d))
			unique += fmt.Sprintf(":%x", sum[:6])
		}
	}
	wapp := application.New(application.Options{
		Name:        "kkbots",
		Description: "本机多 bot 群聊",
		Icon:        appIcon,
		Assets: application.AssetOptions{
			DisableLogging: true,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if h := handler.Load(); h != nil {
					(*h).ServeHTTP(w, r)
					return
				}
				http.Error(w, "正在启动", http.StatusServiceUnavailable)
			}),
		},
		Services: []application.Service{application.NewService(note)},
		Mac:      application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               unique,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { show() },
		},
		OnShutdown: func() {
			if linked != nil {
				linked.Close()
			}
			if opened != nil {
				opened.Close()
			}
		},
	})

	// 单实例检查在 New 里做过了，之后再打开数据。
	a, err := app.Open()
	if err != nil {
		return failed(wapp, &handler, err)
	}
	opened = a
	linked = phones(a)
	var ui http.Handler = &web.UI{Core: a.Core, Assets: assets(), Host: host{wapp}, Phones: linked, Voice: &voice.Listener{Bin: listenBin(), Emit: func(h voice.Heard) { wapp.Event.Emit("kkbots:voice", h) }}}
	handler.Store(&ui)

	// macOS 上没有编辑菜单的话，输入框里不能复制粘贴。
	menu := wapp.Menu.New()
	if runtime.GOOS == "darwin" {
		menu.AddRole(application.AppMenu)
		menu.AddRole(application.FileMenu) // ⌘W 关窗口
	}
	menu.AddRole(application.EditMenu)
	menu.AddRole(application.WindowMenu)
	wapp.Menu.SetApplicationMenu(menu)

	// 网页画出来之前的底色，和界面的深浅色一致，打开时不闪。
	backdrop := application.NewRGB(244, 244, 245)
	if t := a.Core.State().Settings.Theme; t == "dark" || t != "light" && systemDark() {
		backdrop = application.NewRGB(12, 12, 13)
	}
	// 用的是别的数据目录时在标题上说明，免得和平时开着的那个弄混。
	title := "kkbots"
	if os.Getenv("KKBOTS_DATA") != "" {
		title += " · 预览"
	}
	window = wapp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: title, Width: 1180, Height: 800, MinWidth: 780, MinHeight: 520, URL: "/",
		BackgroundColour: backdrop,
		Mac:              application.MacWindow{TitleBar: application.MacTitleBarHiddenInset},
	})
	// 关窗口只是藏起来，任务继续跑。
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		window.Hide()
		e.Cancel()
	})
	wapp.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) { show() })

	tray := wapp.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayIcon)
	} else {
		tray.SetIcon(appIcon)
	}
	tm := wapp.Menu.New()
	tm.Add("打开 kkbots").OnClick(func(*application.Context) { show() })
	tm.AddSeparator()
	tm.Add("退出（正在做的任务下次接着做）").OnClick(func(*application.Context) { wapp.Quit() })
	tray.SetMenu(tm)

	note.svc.OnNotificationResponse(func(r notifications.NotificationResult) {
		show()
		if id, ok := r.Response.UserInfo["chatId"].(string); ok {
			wapp.Event.Emit("kkbots:open", id)
		}
	})

	stream, cancel := a.Core.Subscribe()
	go func() {
		defer func() { cancel() }()
		n, badge := 0, -1
		for {
			e, ok := <-stream
			if !ok { // 跟不上了：重新订阅，让界面整体刷新
				cancel()
				stream, cancel = a.Core.Subscribe()
				state := a.Core.State()
				e = core.Event{Type: "state", State: &state}
			}
			wapp.Event.Emit("kkbots", e)
			switch {
			case e.State != nil:
				if c := waiting(e.State.Cards); c != badge && runtime.GOOS == "darwin" {
					badge = c
					label := ""
					if c > 0 {
						label = fmt.Sprintf(" %d", c)
					}
					tray.SetLabel(label)
				}
			case e.Notify != nil:
				if a.Core.State().Settings.Notify && !(window.IsVisible() && window.IsFocused()) {
					n++
					note.send(fmt.Sprintf("kkbots-%s-%d", e.Notify.ChatID, n), *e.Notify)
				}
			}
		}
	}()
	return wapp.Run()
}

// failed 在窗口里说明为什么没启动起来：从访达打开的应用看不到终端输出。
func failed(wapp *application.App, handler *atomic.Pointer[http.Handler], cause error) error {
	var page http.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><body style="font:15px/1.8 sans-serif;padding:48px;background:#121317;color:#e9eaef"><h2>kkbots 没能启动</h2><p>%s</p>`, html.EscapeString(cause.Error()))
	})
	handler.Store(&page)
	wapp.Window.NewWithOptions(application.WebviewWindowOptions{Title: "kkbots", Width: 520, Height: 300, URL: "/"})
	_ = wapp.Run()
	return cause
}

// waiting 是等用户处理的件数。建议看不看都行，不算。
func waiting(cards []core.PendingCard) int {
	n := 0
	for _, c := range cards {
		if c.Kind != model.Idea {
			n++
		}
	}
	return n
}

// listenBin 是和应用放在一起的语音助手，打包 macOS 版时编出来。
func listenBin() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "kkbots-listen")
}
