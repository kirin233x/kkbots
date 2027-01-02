// Package remote 让绑定过的手机从局域网或 Tailscale 连进来。
package remote

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	"github.com/kirin233x/kkbots/internal/apns"
	"github.com/kirin233x/kkbots/internal/core"
	"github.com/kirin233x/kkbots/internal/link"
)

const (
	firstPort = 47610
	pairFor   = 5 * time.Minute
	pairTries = 5
	maxPhones = 10
)

// Phone 是一台绑定过的手机。
type Phone struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Platform string    `json:"platform"` // ios、android
	Print    string    `json:"print"`    // 它公钥的指纹
	Added    time.Time `json:"added"`
	Seen     time.Time `json:"seen"`
	Online   bool      `json:"online"`          // 现在连着
	Token    string    `json:"token,omitempty"` // 苹果给它的推送编号
	Topic    string    `json:"topic,omitempty"` // 手机上那个应用的标识符
	Apple    string    `json:"apple,omitempty"` // 上次推通的苹果入口
}

// Options 是开一个要的东西。
type Options struct {
	Dir       string       // 放钥匙和手机名单，数据目录
	API       http.Handler // 界面的接口，不用再查令牌
	Assets    fs.FS        // 界面文件，手机会存一份
	Subscribe func() (<-chan core.Event, func())
	Awake     func(on bool) // 插着电时别睡，手机才连得上；可以为空
	Apple     []string      // 苹果推送的入口，空着就用真的；测试用
	Addrs     []string      // 二维码里写的地址，空着就自己找；测试和演示用
}

// Host 是电脑这头。
type Host struct {
	opt  Options
	cert tls.Certificate
	ui   []byte // 界面打成的包
	hash string

	mu     sync.Mutex
	file   saved
	srv    *http.Server
	code   string
	until  time.Time
	tries  int
	paired string // 这次绑上的是哪台，界面要知道
	used   bool   // 这次运行期间有手机连过
	conns  map[net.Conn]string
	notes  notes
	stop   func()

	apns    *apns.Client
	problem string // 上次推送没成的原因
}

// saved 存在 phones.json 里。钥匙单独放在 link.pem。
type saved struct {
	Port   int     `json:"port"`
	Sleep  bool    `json:"sleep,omitempty"` // 用户说了不用一直醒着
	Push   push    `json:"push,omitzero"`
	Phones []Phone `json:"phones"`
}

// Open 读出名单。绑过手机才开端口，没用过这个功能的人不会多开一个。
func Open(opt Options) (*Host, error) {
	h := &Host{opt: opt, conns: map[net.Conn]string{}}
	h.notes.start()
	if b, err := os.ReadFile(h.path("phones.json")); err == nil {
		if err := json.Unmarshal(b, &h.file); err != nil {
			return nil, fmt.Errorf("phones.json 坏了: %w", err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var err error
	if h.ui, h.hash, err = pack(opt.Assets); err != nil {
		return nil, err
	}
	h.loadPush()
	events, cancel := opt.Subscribe()
	done := make(chan struct{})
	h.stop = func() { close(done) }
	go func() {
		defer func() { cancel() }()
		for {
			select {
			case <-done:
				return
			case e, ok := <-events:
				if !ok { // 跟不上了，重新订阅
					cancel()
					events, cancel = opt.Subscribe()
					continue
				}
				if e.Notify == nil {
					continue
				}
				if n, ok := h.notes.add(*e.Notify); ok {
					go func() { _ = h.send(n) }()
				}
			}
		}
	}()
	if len(h.file.Phones) > 0 {
		h.mu.Lock()
		err = h.listen()
		h.keep()
		h.mu.Unlock()
	}
	return h, err
}

func (h *Host) addrs() []string {
	if len(h.opt.Addrs) == 0 {
		return addrs(h.file.Port)
	}
	var out []string
	for _, a := range h.opt.Addrs {
		out = append(out, net.JoinHostPort(a, strconv.Itoa(h.file.Port)))
	}
	return out
}

func (h *Host) path(name string) string { return filepath.Join(h.opt.Dir, name) }

// keep 绑着手机时，插着电就不让电脑睡。需要持有锁。
func (h *Host) keep() {
	if h.opt.Awake != nil {
		h.opt.Awake(len(h.file.Phones) > 0 && !h.file.Sleep)
	}
}

// StayAwake 打开或关掉「插着电时别睡」。
func (h *Host) StayAwake(on bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.file.Sleep = !on
	h.keep()
	return h.save()
}

// Here 说用户正在用这台电脑。这会儿做完的事，手机就不用响了。
func (h *Host) Here() { h.notes.here() }

// Close 断开所有手机。
func (h *Host) Close() {
	h.stop()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.opt.Awake != nil {
		h.opt.Awake(false)
	}
	if h.srv != nil {
		_ = h.srv.Close()
		h.srv = nil
	}
}

func (h *Host) save() error {
	b, err := json.MarshalIndent(h.file, "", "  ")
	if err != nil {
		return err
	}
	tmp := h.path("phones.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, h.path("phones.json"))
}

// listen 开始听。端口尽量不变，手机记着它。需要持有锁。
func (h *Host) listen() error {
	if h.srv != nil {
		return nil
	}
	b, err := os.ReadFile(h.path("link.pem"))
	if errors.Is(err, fs.ErrNotExist) {
		var k string
		if k, err = link.NewKey(); err == nil {
			b = []byte(k)
			err = os.WriteFile(h.path("link.pem"), b, 0o600)
		}
	}
	if err != nil {
		return err
	}
	if h.cert, err = link.Certificate(string(b)); err != nil {
		return err
	}
	ports := []int{h.file.Port}
	if h.file.Port == 0 {
		ports = nil
	}
	for i := range 20 {
		ports = append(ports, firstPort+i)
	}
	var l net.Listener
	for _, p := range ports {
		if l, err = net.Listen("tcp", fmt.Sprintf(":%d", p)); err == nil {
			h.file.Port = p
			break
		}
	}
	if l == nil {
		return fmt.Errorf("开不了端口: %w", err)
	}
	if err := h.save(); err != nil {
		l.Close()
		return err
	}
	h.srv = &http.Server{
		Handler: http.HandlerFunc(h.serve), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, ErrorLog: log.New(io.Discard, "", 0),
		TLSConfig:   &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{h.cert}, ClientAuth: tls.RequireAnyClientCert, NextProtos: []string{"h2"}},
		ConnContext: func(ctx context.Context, c net.Conn) context.Context { return context.WithValue(ctx, connKey{}, c) },
		HTTP2:       &http.HTTP2Config{SendPingTimeout: 45 * time.Second, PingTimeout: 15 * time.Second},
		ConnState: func(c net.Conn, s http.ConnState) {
			if s == http.StateClosed || s == http.StateHijacked {
				h.mu.Lock()
				delete(h.conns, c)
				h.mu.Unlock()
			}
		},
	}
	srv := h.srv
	go func() { _ = srv.ServeTLS(homeOnly{l}, "", "") }()
	return nil
}

type connKey struct{}

// homeOnly 不理公网来的连接。
type homeOnly struct{ net.Listener }

func (l homeOnly) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if a, err := netip.ParseAddrPort(c.RemoteAddr().String()); err == nil && near(a.Addr()) {
			return c, nil
		}
		c.Close()
	}
}

// Pairing 是正在显示的二维码。
type Pairing struct {
	Link  string    `json:"link"`
	Size  int       `json:"size"` // 一边多少格
	Path  string    `json:"path"` // 画成 SVG 的路径
	Until time.Time `json:"until"`
	Addrs []string  `json:"addrs"`
}

// Pair 出一个新的二维码，旧的作废。
func (h *Host) Pair() (Pairing, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.file.Phones) >= maxPhones {
		return Pairing{}, fmt.Errorf("最多绑 %d 台，先断开不用的", maxPhones)
	}
	if err := h.listen(); err != nil {
		return Pairing{}, err
	}
	list := h.addrs()
	if len(list) == 0 {
		return Pairing{}, errors.New("这台电脑没有连网。连上 Wi-Fi 或者 Tailscale 再试")
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	h.code, h.until, h.tries, h.paired = base64.RawURLEncoding.EncodeToString(b[:]), time.Now().Add(pairFor), 0, ""
	name := hostname()
	if name == "" {
		name = "电脑"
	}
	text := link.Invite{Name: name, Addrs: list, Print: link.Print(h.cert.Leaf), Code: h.code}.String()
	c, err := qr.Encode(text, qr.L)
	if err != nil {
		return Pairing{}, err
	}
	var path strings.Builder
	for y := range c.Size {
		for x := 0; x < c.Size; x++ {
			n := 0
			for c.Black(x+n, y) {
				n++
			}
			if n > 0 {
				fmt.Fprintf(&path, "M%d %dh%dv1h-%dz", x, y, n, n)
				x += n
			}
		}
	}
	return Pairing{Link: text, Size: c.Size, Path: path.String(), Until: h.until, Addrs: list}, nil
}

// StopPairing 收起二维码，它就作废了。从没绑过手机时把端口也关掉。
func (h *Host) StopPairing() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.code = ""
	if len(h.file.Phones) == 0 && !h.used && h.srv != nil {
		_ = h.srv.Close()
		h.srv = nil
	}
}

// Status 是设置里要显示的。
type Status struct {
	Phones []Phone `json:"phones"`
	Paired string  `json:"paired"` // 刚用这个二维码绑上的那台
	Live   bool    `json:"live"`   // 二维码还有效
	Awake  bool    `json:"awake"`  // 插着电时别睡
	Push   Push    `json:"push"`
}

// Status 列出手机。
func (h *Host) Status() Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := Status{Phones: slices.Clone(h.file.Phones), Paired: h.paired, Live: h.code != "" && time.Now().Before(h.until), Awake: !h.file.Sleep, Push: h.pushStatus()}
	for i := range s.Phones {
		s.Phones[i].Token = "" // 界面用不着
		for _, p := range h.conns {
			s.Phones[i].Online = s.Phones[i].Online || p == s.Phones[i].Print
		}
	}
	if s.Phones == nil {
		s.Phones = []Phone{}
	}
	return s
}

// Remove 断开一台，立刻生效。
func (h *Host) Remove(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	i := slices.IndexFunc(h.file.Phones, func(p Phone) bool { return p.ID == id })
	if i < 0 {
		return errors.New("这台已经断开了")
	}
	print := h.file.Phones[i].Print
	h.file.Phones = slices.Delete(h.file.Phones, i, i+1)
	if err := h.save(); err != nil {
		return err
	}
	for c, p := range h.conns {
		if p == print {
			_ = c.Close()
		}
	}
	h.keep()
	return nil // 端口先留着：它再来时要告诉它已经断开，不然它只知道连不上
}

func (h *Host) serve(w http.ResponseWriter, r *http.Request) {
	print := link.Print(r.TLS.PeerCertificates[0])
	if r.URL.Path == "/link/pair" && r.Method == http.MethodPost {
		h.pair(w, r, print)
		return
	}
	if !h.known(r, print) {
		reply(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "这台手机没有绑定，或者已经在电脑上断开了"})
		return
	}
	switch p := r.URL.Path; {
	case p == "/link/hello":
		h.mu.Lock()
		list, push := h.addrs(), h.apns != nil
		h.mu.Unlock()
		reply(w, http.StatusOK, link.Hello{Addrs: list, UI: h.hash, Push: push})
	case p == "/link/ui":
		w.Header().Set("content-type", "application/zip")
		_, _ = w.Write(h.ui)
	case p == "/link/push" && r.Method == http.MethodPost:
		h.register(w, r, print)
	case p == "/link/notes":
		h.notes.serve(w, r)
	case strings.HasPrefix(p, "/api/"):
		if m := strings.TrimPrefix(p, "/api/"); m != "events" && !Allowed[m] {
			reply(w, http.StatusOK, map[string]any{"ok": false, "error": "这个要在电脑上改"})
			return
		}
		h.opt.API.ServeHTTP(w, r)
	case strings.HasPrefix(p, "/files/"), strings.HasPrefix(p, "/view/"):
		h.opt.API.ServeHTTP(w, r)
	default:
		http.NotFound(w, r)
	}
}

// known 认出绑定过的手机，顺便记下它的连接，断开时用。
func (h *Host) known(r *http.Request, print string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	i := slices.IndexFunc(h.file.Phones, func(p Phone) bool { return p.Print == print })
	if i < 0 {
		return false
	}
	h.used = true
	if c, ok := r.Context().Value(connKey{}).(net.Conn); ok {
		h.conns[c] = print
	}
	if p := &h.file.Phones[i]; time.Since(p.Seen) > time.Minute {
		p.Seen = time.Now()
		_ = h.save()
	}
	return true
}

func (h *Host) pair(w http.ResponseWriter, r *http.Request, print string) {
	var in struct{ Code, Name, Platform string }
	if json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	fail := func(s string) { reply(w, http.StatusForbidden, map[string]any{"ok": false, "error": s}) }
	if h.code == "" || time.Now().After(h.until) {
		fail("二维码过期了，在电脑上重新出一个")
		return
	}
	if subtle.ConstantTimeCompare([]byte(in.Code), []byte(h.code)) != 1 {
		if h.tries++; h.tries >= pairTries {
			h.code = ""
		}
		fail("二维码不对，在电脑上重新出一个")
		return
	}
	h.code = "" // 只能用一次
	name := strings.TrimSpace(in.Name)
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
	}
	if name == "" {
		name = "手机"
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	p := Phone{ID: "ph" + hex.EncodeToString(b[:]), Name: name, Platform: in.Platform, Print: print, Added: time.Now(), Seen: time.Now()}
	// 同一台重新绑，换掉旧的那条。
	h.file.Phones = append(slices.DeleteFunc(h.file.Phones, func(x Phone) bool { return x.Print == print }), p)
	if err := h.save(); err != nil {
		fail("电脑上存不下来：" + err.Error())
		return
	}
	h.paired = p.ID
	h.keep()
	reply(w, http.StatusOK, map[string]any{"ok": true, "note": h.notes.last()})
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// pack 把界面打成一个包，附上指纹。同样的内容每次打出来都一样。
func pack(assets fs.FS) ([]byte, string, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	err := fs.WalkDir(assets, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(assets, p)
		if err != nil {
			return err
		}
		w, err := z.Create(p)
		if err == nil {
			_, err = w.Write(b)
		}
		return err
	})
	if err == nil {
		err = z.Close()
	}
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:8]), err
}
