// Package web 是界面接口（HTTP + 事件流）和给 bot 命令行用的接口。两者分开监听，凭据不通用。
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/core"
	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/remote"
	"github.com/kirin233x/kkbots/internal/voice"
)

// Host 是桌面壳提供的能力，网页版里为空。
type Host interface {
	PickDirectory() (string, error)
	Reveal(path string) error
	OpenFile(path string) error
	// SaveFile 让用户选地方存下来，取消时返回空路径。
	SaveFile(name string, data []byte) (string, error)
}

// UI 是界面接口。
type UI struct {
	Core   *core.Core
	Assets fs.FS
	Token  string // 网页版必填；桌面版在进程内访问，留空
	Host   Host
	Voice  *voice.Listener // 语音输入，只有带着助手的桌面版才有
	Phones *remote.Host    // 手机绑定，给手机用的那份留空
	Phone  bool            // 这份是给手机用的
	peeks  peeks
}

type request struct {
	ID       string         `json:"id"`
	ChatID   string         `json:"chatId"`
	Before   int64          `json:"before"`
	Text     string         `json:"text"`
	Yes      bool           `json:"yes"`
	Title    string         `json:"title"`
	Detail   string         `json:"detail"`
	Assignee string         `json:"assignee"`
	Bot      core.BotInput  `json:"bot"`
	Soul     string         `json:"soul"`
	File     string         `json:"file"`
	Name     string         `json:"name"`
	Members  []string       `json:"members"`
	Leader   string         `json:"leader"`
	Settings model.Settings `json:"settings"`
	Files    []string       `json:"files"`
	Backend  string         `json:"backend"`
	Routine  model.Routine  `json:"routine"`
	Data     []byte         `json:"data"` // base64，macOS 的网页视图传不了二进制请求体
}

func (u *UI) call(method string, in request) (any, error) {
	c := u.Core
	switch method {
	case "state":
		return map[string]any{"state": c.State(), "streams": c.Streams(), "host": u.Host != nil, "voice": u.Voice.Ready(), "phone": u.Phone, "phones": u.Phones != nil}, nil
	case "listen":
		if !u.Voice.Ready() {
			return nil, errors.New("这台机器上不能语音输入")
		}
		return nil, u.Voice.Start(c.Names(in.ChatID))
	case "hush":
		if u.Voice != nil {
			u.Voice.Stop()
		}
		return nil, nil
	case "voice":
		if u.Voice == nil {
			return voice.Status{}, nil
		}
		return u.Voice.Check(context.Background())
	case "messages":
		return c.Messages(in.ChatID, in.Before)
	case "search":
		return c.Search(in.Text)
	case "since":
		return c.Since(in.ChatID, in.Before)
	case "skillsFor":
		return c.SkillsFor(in.ChatID, in.Text), nil
	case "send":
		return nil, c.Reply(in.ChatID, in.Text, in.ID, in.Detail, in.Files...)
	case "upload":
		return c.AddFile(in.Name, bytes.NewReader(in.Data))
	case "openFile":
		if u.Host == nil {
			return nil, errors.New("网页版不能打开本机文件")
		}
		_, path, err := c.Attachment(in.ID)
		if err != nil {
			return nil, err
		}
		return nil, u.Host.OpenFile(path)
	case "works":
		return c.Works(in.ID, in.ChatID)
	case "openWork":
		return u.openWork(in.ID)
	case "launchWork":
		if u.Host == nil {
			return nil, errors.New("网页版不能打开本机文件")
		}
		s, err := c.OpenWork(in.ID)
		if err != nil {
			return nil, err
		}
		return nil, u.Host.OpenFile(s.Path)
	case "here":
		if u.Phones != nil {
			u.Phones.Here()
		}
		return nil, nil
	case "pairPhone", "stopPairing", "phones", "removePhone", "stayAwake", "savePush", "dropPush", "testPush":
		if u.Phones == nil {
			return nil, errors.New("这里不能绑定手机")
		}
		switch method {
		case "pairPhone":
			return u.Phones.Pair()
		case "stopPairing":
			u.Phones.StopPairing()
			return nil, nil
		case "savePush": // text 是密钥，只存进文件，不回显
			return nil, u.Phones.SavePush(in.Text, in.Name, in.Title, in.Yes)
		case "dropPush":
			return nil, u.Phones.DropPush()
		case "testPush":
			return nil, u.Phones.TestPush()
		case "stayAwake":
			return nil, u.Phones.StayAwake(in.Yes)
		case "removePhone":
			return nil, u.Phones.Remove(in.ID)
		}
		return u.Phones.Status(), nil
	case "allowAlways":
		return nil, c.AllowAlways(in.ID)
	case "removeAllow":
		return nil, c.RemoveAllow(in.ID)
	case "setTrust":
		return nil, c.SetTrust(in.ChatID, in.Yes)
	case "stop":
		return nil, c.Stop(in.ChatID)
	case "read":
		return nil, c.MarkRead(in.ChatID)
	case "newChat":
		id, err := c.NewChat(in.ChatID)
		return map[string]string{"id": id}, err
	case "renameChat":
		return nil, c.RenameChat(in.ChatID, in.Name)
	case "clearGroupHistory":
		return nil, c.ClearGroupHistory(in.ChatID, in.Before)
	case "deleteChat":
		return nil, c.DeleteChat(in.ChatID)
	case "pinChat":
		return nil, c.PinChat(in.ChatID, in.Yes)
	case "moveChat":
		return nil, c.MoveChat(in.ChatID, in.ID)
	case "saveFolder":
		id, err := c.SaveFolder(in.ID, in.Name)
		return map[string]string{"id": id}, err
	case "deleteFolder":
		return nil, c.DeleteFolder(in.ID)
	case "newTopic":
		return nil, c.NewTopic(in.ChatID)
	case "answer":
		return nil, c.AnswerCard(in.ID, in.Yes, in.Text)
	case "createTask":
		return c.CreateTask(in.ChatID, in.Title, in.Detail, in.Assignee)
	case "approveTask":
		return nil, c.ApproveTask(in.ID)
	case "rejectTask":
		return nil, c.RejectTask(in.ID, in.Text)
	case "discardTask":
		return nil, c.DiscardTask(in.ID)
	case "diff":
		return c.Diff(in.ID, int(in.Before), in.File)
	case "saveRoutine":
		id, err := c.SaveRoutine(in.Routine)
		return map[string]string{"id": id}, err
	case "switchRoutine":
		return nil, c.SwitchRoutine(in.ID, in.Yes)
	case "deleteRoutine":
		return nil, c.DeleteRoutine(in.ID)
	case "runRoutine":
		return nil, c.RunRoutine(in.ID)
	case "startTask":
		return nil, c.StartTask(in.ID)
	case "stopTask":
		return nil, c.StopTask(in.ID)
	case "deleteTask":
		return nil, c.DeleteTask(in.ID)
	case "templates":
		return c.Templates()
	case "inspectBot":
		return c.InspectPack(in.Data)
	case "importBot":
		id, err := c.ImportBot(in.Data, in.Bot, in.Yes)
		return map[string]string{"id": id}, err
	case "exportBot":
		return u.export(in.ID, in.Yes)
	case "createBot":
		if in.Name != "" {
			id, err := c.CreateFromTemplate(in.Name, in.Bot)
			return map[string]string{"id": id}, err
		}
		id, err := c.CreateBot(in.Bot, in.Soul)
		return map[string]string{"id": id}, err
	case "updateBot":
		return nil, c.UpdateBot(in.ID, in.Bot)
	case "deleteBot":
		return nil, c.DeleteBot(in.ID)
	case "botFiles":
		return c.BotFiles(in.ID)
	case "saveBotFile":
		return nil, c.SaveBotFile(in.ID, in.File, in.Text)
	case "saveGroup":
		id, err := c.SaveGroup(in.ID, in.Name, in.Members, in.Leader)
		return map[string]string{"id": id}, err
	case "deleteGroup":
		return nil, c.DeleteGroup(in.ID)
	case "catalog":
		return c.Catalog(in.ID, in.Yes)
	case "saveSettings":
		return nil, c.SaveSettings(in.Settings)
	case "common":
		return map[string]string{"text": c.Common()}, nil
	case "saveCommon":
		return nil, c.SaveCommon(in.Text)
	case "sharedSkills":
		return c.SharedSkills(), nil
	case "skill":
		text, err := c.ReadSkill(in.ID, in.Name)
		return map[string]string{"text": text}, err
	case "saveSkill":
		return nil, c.SaveSkill(in.ID, in.File, in.Name, in.Text)
	case "deleteSkill":
		return nil, c.DeleteSkill(in.ID, in.Name)
	case "shareSkill":
		return nil, c.ShareSkill(in.ID, in.Name)
	case "setLook":
		return nil, c.SetLook(in.ID, in.Yes)
	case "look":
		return c.LookAround(in.ID)
	case "quota":
		return c.Quota(in.ID, in.Yes)
	case "usage":
		return c.Usages(), nil
	case "accounts":
		return c.Accounts(in.ID)
	case "saveAccount":
		id, err := c.SaveAccount(in.ID, in.Backend, in.Name)
		return map[string]string{"id": id}, err
	case "useAccount":
		return nil, c.UseAccount(in.Backend, in.ID)
	case "deleteAccount":
		return nil, c.DeleteAccount(in.ID)
	case "login":
		return nil, c.StartLogin(in.Backend, in.ID)
	case "loginCode":
		return nil, c.LoginCode(in.Backend, in.ID, in.Text)
	case "cancelLogin":
		c.CancelLogin(in.Backend, in.ID)
		return nil, nil
	case "tidy":
		return c.Tidy(in.ID)
	case "undoTidy":
		return nil, c.UndoTidy(in.ID)
	case "logs":
		return c.Logs(in.ID)
	case "pickDirectory":
		if u.Host == nil {
			return nil, errors.New("网页版不能弹目录选择框，请直接填路径")
		}
		p, err := u.Host.PickDirectory()
		return map[string]string{"path": p}, err
	case "reveal":
		if u.Host == nil {
			return nil, errors.New("网页版不能打开文件夹")
		}
		return nil, u.reveal(in.ID)
	}
	return nil, fmt.Errorf("没有接口 %s", method)
}

// reveal 只打开应用认识的目录：数据目录或某个 bot 的目录。
func (u *UI) reveal(id string) error {
	s := u.Core.State()
	if id == "" {
		return u.Host.Reveal(s.DataDir)
	}
	for _, b := range s.Bots {
		if b.ID == id {
			files, err := u.Core.BotFiles(id)
			if err != nil {
				return err
			}
			return u.Host.Reveal(files.Dir)
		}
	}
	for _, t := range s.Tasks {
		if t.ID == id && t.Copy != nil {
			return u.Host.Reveal(t.Copy.Path)
		}
	}
	return errors.New("找不到要打开的目录")
}

// export 桌面版弹保存框，网页版把内容交给页面去下载。
func (u *UI) export(id string, memory bool) (any, error) {
	name, data, dropped, err := u.Core.ExportBot(id, memory)
	if err != nil {
		return nil, err
	}
	if u.Host == nil {
		return map[string]any{"name": name, "data": data, "dropped": dropped}, nil
	}
	path, err := u.Host.SaveFile(name, data)
	return map[string]any{"path": path, "dropped": dropped}, err
}

const cookie = "kkbots"

// local 防止别的网页用域名解析绕到本机。
func (u *UI) local(w http.ResponseWriter, r *http.Request) bool {
	if u.Token == "" {
		return true
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if host != "127.0.0.1" && host != "localhost" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	return true
}

func (u *UI) allowed(w http.ResponseWriter, r *http.Request) bool {
	if u.Token == "" {
		return true
	}
	same := func(s string) bool { return subtle.ConstantTimeCompare([]byte(s), []byte(u.Token)) == 1 }
	if !u.local(w, r) {
		return false
	}
	if t := r.URL.Query().Get("token"); t != "" && same(t) {
		http.SetCookie(w, &http.Cookie{Name: cookie, Value: t, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, "/", http.StatusFound)
		return false
	}
	if c, err := r.Cookie(cookie); err == nil && same(c.Value) {
		return true
	}
	http.Error(w, "请用启动时打印的带 token 的地址打开", http.StatusUnauthorized)
	return false
}

// ServeHTTP 实现 http.Handler。
func (u *UI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/view/") { // 沙箱里的页面带不了 cookie，凭网址里的随机串
		if u.local(w, r) {
			u.view(w, r)
		}
		return
	}
	if !u.allowed(w, r) {
		return
	}
	switch {
	case r.URL.Path == "/api/events":
		u.events(w, r)
	case strings.HasPrefix(r.URL.Path, "/files/"):
		u.file(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/"):
		// 只收 JSON 请求，别的网页发不出这种跨站请求。
		if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("content-type"), "application/json") {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var in request
		if err := json.NewDecoder(io.LimitReader(r.Body, 48<<20)).Decode(&in); err != nil {
			writeError(w, err)
			return
		}
		out, err := u.call(strings.TrimPrefix(r.URL.Path, "/api/"), in)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "data": out})
	default:
		w.Header().Set("Cache-Control", "no-cache")
		http.FileServerFS(u.Assets).ServeHTTP(w, r)
	}
}

// file 送出附件。只有常见图片在页面里显示，别的一律下载，防止里面的脚本在应用页面里跑起来。
func (u *UI) file(w http.ResponseWriter, r *http.Request) {
	f, path, err := u.Core.Attachment(strings.TrimPrefix(r.URL.Path, "/files/"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	in, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer in.Close()
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	kind := "application/octet-stream"
	if slices.Contains([]string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp"}, f.Type) {
		kind = f.Type
	} else {
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	}
	h.Set("Content-Type", kind)
	http.ServeContent(w, r, "", time.Time{}, in)
}

func (u *UI) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "不支持事件流", http.StatusNotImplemented)
		return
	}
	events, cancel := u.Core.Subscribe()
	defer cancel()
	w.Header().Set("content-type", "text/event-stream")
	w.Header().Set("cache-control", "no-store")
	fmt.Fprint(w, "retry: 1000\n\n")
	flusher.Flush()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	// 手机上攒 80 毫秒发一次，同一样东西只发最新的：干活时一秒能变十几次，手机不用每次都整页重画。
	var waiting batch
	var due <-chan time.Time
	for {
		select {
		case <-due:
			due = nil
			for _, e := range waiting.take() {
				if err := send(w, e); err != nil {
					return
				}
			}
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
		case e, ok := <-events:
			if !ok { // 跟不上了，让界面重连后整体刷新
				return
			}
			if u.Phone {
				if waiting.add(e); due == nil {
					due = time.After(80 * time.Millisecond)
				}
				continue
			}
			if err := send(w, e); err != nil {
				return
			}
		}
		flusher.Flush()
	}
}

func send(w io.Writer, e core.Event) error {
	b, err := json.Marshal(e)
	if err != nil {
		log.Print(err)
		return nil
	}
	_, err = fmt.Fprintf(w, "data: %s\n\n", b)
	return err
}

// batch 攒着要发的事。后来的顶掉同一样东西先前的那份，排在后来的位置。
type batch struct {
	list []core.Event
	keys []string
}

func (b *batch) add(e core.Event) {
	key := ""
	switch {
	case e.State != nil:
		key = "state"
	case e.Message != nil:
		key = "m" + e.Message.ID
	case e.Stream != nil:
		key = "s" + e.Stream.RunID
	}
	if i := slices.Index(b.keys, key); key != "" && i >= 0 {
		b.list, b.keys = slices.Delete(b.list, i, i+1), slices.Delete(b.keys, i, i+1)
	}
	b.list, b.keys = append(b.list, e), append(b.keys, key)
}

func (b *batch) take() []core.Event {
	out := b.list
	b.list, b.keys = nil, nil
	return out
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
}

// ToolHandler 是 bot 命令行工具调的接口。
func ToolHandler(c func() *core.Core) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, "/tool/")
		token, bearer := strings.CutPrefix(r.Header.Get("authorization"), "Bearer ")
		if r.Method != http.MethodPost || !ok || !bearer || c() == nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			writeError(w, err)
			return
		}
		out, err := c().Tool(token, name, body)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "data": out})
	})
}

// Token 生成一个随机令牌。
func Token() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
