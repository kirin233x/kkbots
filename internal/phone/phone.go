// Package phone 是手机应用里的连接程序，iPhone 和安卓共用。
//
// 它在手机本机开一个只有自己能用的小服务，网页视图打开它就是 kkbots 的界面；
// 界面的请求由它加密转给电脑。绑定、挑地址、断线重连都在这里。
package phone

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kirin233x/kkbots/internal/link"
)

//go:embed page
var pages embed.FS

// Vault 是系统的安全存储（钥匙串、Keystore）。
type Vault interface {
	Load() string
	Save(text string) error
}

// Events 是要告诉手机应用的事。
type Events interface {
	Notify(id int64, kind, title, body, chatID string)
	Gone() // 电脑那边断开了这台手机
}

// bond 是绑定的结果，整个存进安全存储。
type bond struct {
	Name  string   `json:"name"`
	Print string   `json:"print"`
	Addrs []string `json:"addrs"`
	Last  string   `json:"last"` // 上次连上的地址，先试它
	Key   string   `json:"key"`  // 这台手机的钥匙
	Note  int64    `json:"note"` // 通知看到哪了
}

// Client 是手机这头。
type Client struct {
	Dev string // 开发时用浏览器当手机，绑定从网页上做；值是假装的系统

	dir    string
	vault  Vault
	events Events
	token  string

	mu     sync.Mutex
	bond   *bond
	tr     *http.Transport
	conns  map[net.Conn]bool
	ln     net.Listener
	port   int
	seen   time.Time // 上次确实连着电脑
	listen context.CancelFunc
	pushed bool   // 电脑会通过苹果推送
	device string // 苹果给这台手机的推送编号
	topic  string
	sent   *bond // 编号报给过哪台
}

var errOff = errors.New("没连上电脑。它可能睡着了，或者和手机不在同一个网络")

// New 打开。dir 放界面的缓存，可以随时删。
func New(dir string, v Vault, e Events) *Client {
	var b [16]byte
	_, _ = rand.Read(b[:])
	c := &Client{dir: dir, vault: v, events: e, token: hex.EncodeToString(b[:]), conns: map[net.Conn]bool{}}
	var x bond
	if s := v.Load(); s != "" && json.Unmarshal([]byte(s), &x) == nil && x.Print != "" {
		c.bond = &x
		c.tr = c.transport(&x)
	}
	return c
}

// Open 保证本机的小服务开着，返回网页视图要打开的网址。从后台回来要再调一次，系统可能已经把它关了。
func (c *Client) Open() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ln != nil {
		if d, err := net.DialTimeout("tcp", c.ln.Addr().String(), time.Second); err == nil {
			d.Close()
		} else {
			c.ln.Close()
			c.ln = nil
		}
	}
	if c.ln == nil {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", c.port))
		if err != nil {
			if l, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
				return "", err
			}
		}
		c.ln, c.port = l, l.Addr().(*net.TCPAddr).Port
		go func() { _ = (&http.Server{Handler: c, ReadHeaderTimeout: 10 * time.Second}).Serve(l) }()
	}
	return fmt.Sprintf("http://127.0.0.1:%d/?token=%s", c.port, c.token), nil
}

// Paired 说绑定了没有。
func (c *Client) Paired() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bond != nil
}

// Moved 在换网络、从后台回来时调。旧连接可能已经死了，断掉重连最快。
func (c *Client) Moved() {
	c.mu.Lock()
	if c.bond == nil {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	if c.hello(1500*time.Millisecond) == nil {
		return
	}
	c.cut()
}

func (c *Client) cut() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for x := range c.conns {
		x.Close()
	}
	if c.tr != nil {
		c.tr.CloseIdleConnections()
	}
}

type tracked struct {
	net.Conn
	c *Client
}

func (t tracked) Close() error {
	go func() { t.c.mu.Lock(); delete(t.c.conns, t.Conn); t.c.mu.Unlock() }()
	return t.Conn.Close()
}

// dial 把几个地址错开一点同时试，谁先通用谁。局域网在前，在家自然走局域网。
func (c *Client) dial(ctx context.Context, b *bond, conf *tls.Config) (net.Conn, error) {
	c.mu.Lock()
	list := append([]string{}, b.Addrs...)
	last := b.Last
	c.mu.Unlock()
	for i, a := range list {
		if a == last {
			copy(list[1:i+1], list[:i])
			list[0] = a
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	type result struct {
		conn *tls.Conn
		raw  net.Conn
		addr string
		err  error
	}
	out := make(chan result, len(list))
	for i, a := range list {
		go func() {
			r := result{addr: a}
			defer func() { out <- r }()
			select {
			case <-time.After(time.Duration(i) * 200 * time.Millisecond):
			case <-ctx.Done():
				r.err = ctx.Err()
				return
			}
			if r.raw, r.err = (&net.Dialer{}).DialContext(ctx, "tcp", a); r.err != nil {
				return
			}
			raw := tracked{r.raw, c}
			r.conn = tls.Client(raw, conf)
			if r.err = r.conn.HandshakeContext(ctx); r.err != nil {
				raw.Close()
			}
		}()
	}
	var first error
	for n := range list {
		r := <-out
		if r.err != nil {
			if first == nil || errors.Is(r.err, link.ErrStranger) {
				first = r.err
			}
			continue
		}
		go func() { // 后到的关掉
			for range len(list) - n - 1 {
				if x := <-out; x.err == nil {
					x.conn.Close()
				}
			}
		}()
		c.mu.Lock()
		c.conns[r.raw] = true
		if b.Last != r.addr {
			b.Last = r.addr
			if c.bond == b {
				c.save()
			}
		}
		c.mu.Unlock()
		return r.conn, nil
	}
	return nil, first
}

func (c *Client) transport(b *bond) *http.Transport {
	return &http.Transport{
		ForceAttemptHTTP2: true, IdleConnTimeout: 90 * time.Second, DisableCompression: true,
		HTTP2: &http.HTTP2Config{SendPingTimeout: 25 * time.Second, PingTimeout: 8 * time.Second},
		DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			cert, err := link.Certificate(b.Key)
			if err != nil {
				return nil, err
			}
			return c.dial(ctx, b, link.ClientTLS(cert, b.Print))
		},
	}
}

// save 存下绑定。需要持有锁。
func (c *Client) save() {
	if c.bond == nil {
		_ = c.vault.Save("")
		return
	}
	b, _ := json.Marshal(c.bond)
	_ = c.vault.Save(string(b))
}

func get(tr http.RoundTripper, ctx context.Context, path string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://kkbots"+path, nil)
	if err != nil {
		return nil, err
	}
	return tr.RoundTrip(r)
}

// hello 问一声电脑在不在，顺便更新它的地址和界面。
func (c *Client) hello(wait time.Duration) error {
	c.mu.Lock()
	tr, b := c.tr, c.bond
	c.mu.Unlock()
	if b == nil {
		return errors.New("还没绑定")
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	res, err := get(tr, ctx, "/link/hello")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		c.gone(b)
		return errors.New("电脑已经断开了这台手机")
	}
	var h link.Hello
	if err := json.NewDecoder(res.Body).Decode(&h); err != nil {
		return err
	}
	c.mu.Lock()
	c.seen, c.pushed = time.Now(), h.Push
	if len(h.Addrs) > 0 && strings.Join(h.Addrs, ",") != strings.Join(b.Addrs, ",") && c.bond == b {
		b.Addrs = h.Addrs
		c.save()
	}
	c.mu.Unlock()
	c.report(tr, b)
	if h.UI != c.ui() {
		return c.fetch(tr, h.UI)
	}
	return nil
}

// SetPush 记下苹果给这台手机的推送编号，连上电脑时报过去。
func (c *Client) SetPush(token, topic string) {
	c.mu.Lock()
	if c.device != token || c.topic != topic {
		c.device, c.topic, c.sent = token, topic, nil
	}
	tr, b := c.tr, c.bond
	c.mu.Unlock()
	if b != nil {
		c.report(tr, b)
	}
}

// Pushed 说电脑会不会通过苹果推送给这台手机。会的话，应用自己就不弹了，免得响两次。
func (c *Client) Pushed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pushed && c.device != "" && c.sent != nil && c.sent == c.bond
}

func (c *Client) report(tr http.RoundTripper, b *bond) {
	c.mu.Lock()
	token, topic, done := c.device, c.topic, c.device == "" || c.sent == b
	c.mu.Unlock()
	if done {
		return
	}
	body, _ := json.Marshal(map[string]string{"token": token, "topic": topic})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://kkbots/link/push", bytes.NewReader(body))
	res, err := tr.RoundTrip(r)
	if err != nil {
		return
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK { // 旧版电脑没有这个接口
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.device == token && c.bond == b {
		c.sent = b
	}
}

// gone 表示电脑不认这台手机了：忘掉绑定。
func (c *Client) gone(b *bond) {
	c.mu.Lock()
	same := c.bond == b
	if same {
		c.bond = nil
		c.save()
	}
	c.mu.Unlock()
	if same {
		c.quiet()
		c.events.Gone()
	}
}

func (c *Client) ui() string {
	b, _ := os.ReadFile(filepath.Join(c.dir, "ui.now"))
	return string(b)
}

// fetch 把电脑上的界面存一份，电脑不在线时也打得开。
func (c *Client) fetch(tr http.RoundTripper, hash string) error {
	if len(hash) != 16 || strings.Trim(hash, "0123456789abcdef") != "" {
		return errors.New("界面的编号不对")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := get(tr, ctx, "/link/ui")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return err
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	dir := filepath.Join(c.dir, "ui-"+hash)
	tmp := dir + ".new"
	_ = os.RemoveAll(tmp)
	for _, f := range z.File {
		if !filepath.IsLocal(f.Name) || strings.HasSuffix(f.Name, "/") {
			continue
		}
		at := filepath.Join(tmp, filepath.FromSlash(f.Name))
		r, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err == nil {
			err = os.MkdirAll(filepath.Dir(at), 0o700)
		}
		if err == nil {
			err = os.WriteFile(at, data, 0o600)
		}
		if err != nil {
			return err
		}
	}
	_ = os.RemoveAll(dir)
	if err := os.Rename(tmp, dir); err != nil {
		return err
	}
	old := c.ui()
	if err := os.WriteFile(filepath.Join(c.dir, "ui.now"), []byte(hash), 0o600); err != nil {
		return err
	}
	if old != "" && old != hash {
		_ = os.RemoveAll(filepath.Join(c.dir, "ui-"+old))
	}
	return nil
}

// Pair 用扫到的二维码绑定。
func (c *Client) Pair(text, name, platform string) error {
	in, err := link.ParseInvite(text)
	if err != nil {
		return err
	}
	key, err := link.NewKey()
	if err != nil {
		return err
	}
	b := &bond{Name: in.Name, Print: in.Print, Addrs: in.Addrs, Key: key}
	tr := c.transport(b)
	body, _ := json.Marshal(map[string]string{"code": in.Code, "name": name, "platform": platform})
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://kkbots/link/pair", bytes.NewReader(body))
	res, err := tr.RoundTrip(r)
	if err != nil {
		if errors.Is(err, link.ErrStranger) {
			return err
		}
		return fmt.Errorf("连不上「%s」。手机和电脑要在同一个 Wi-Fi，或者都开着 Tailscale；电脑弹防火墙提示时要选允许", in.Name)
	}
	defer res.Body.Close()
	var out struct {
		OK    bool
		Error string
		Note  int64
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return err
	}
	if !out.OK {
		return errors.New(out.Error)
	}
	b.Note = out.Note
	c.mu.Lock()
	c.bond, c.tr = b, tr
	c.save()
	c.mu.Unlock()
	return c.hello(30 * time.Second)
}

// Unpair 忘掉这台电脑。电脑那边的名单要在电脑上删。
func (c *Client) Unpair() {
	c.quiet()
	c.cut()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bond = nil
	c.save()
}

// Listen 一直等通知，断了自己重连。再调一次没有影响。
func (c *Client) Listen() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.listen != nil || c.bond == nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	c.listen = stop
	go c.follow(ctx)
}

// Quiet 不再等通知。
func (c *Client) Quiet() { c.quiet() }

func (c *Client) quiet() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.listen != nil {
		c.listen()
		c.listen = nil
	}
}

func (c *Client) follow(ctx context.Context) {
	wait := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		c.read(ctx)
		if time.Since(start) > time.Minute {
			wait = time.Second
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		wait = min(wait*2, 2*time.Minute)
	}
}

func (c *Client) read(ctx context.Context) {
	c.mu.Lock()
	tr, b := c.tr, c.bond
	if b == nil {
		c.mu.Unlock()
		return
	}
	after := b.Note
	c.mu.Unlock()
	res, err := get(tr, ctx, fmt.Sprintf("/link/notes?after=%d", after))
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		c.gone(b)
		return
	}
	s := bufio.NewScanner(res.Body)
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		data, ok := strings.CutPrefix(s.Text(), "data: ")
		var n link.Note
		if !ok || json.Unmarshal([]byte(data), &n) != nil {
			continue
		}
		c.mu.Lock()
		dup := n.ID <= b.Note
		if !dup {
			b.Note = n.ID
			if c.bond == b {
				c.save()
			}
		}
		c.mu.Unlock()
		if !dup && !c.Pushed() {
			c.events.Notify(n.ID, n.Kind, n.Title, n.Body, n.ChatID)
		}
	}
}

const cookie = "kkbots"

// ServeHTTP 给网页视图用。手机上别的应用也能连本机端口，所以要令牌。
func (c *Client) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	same := func(s string) bool { return subtle.ConstantTimeCompare([]byte(s), []byte(c.token)) == 1 }
	if host, _, err := net.SplitHostPort(r.Host); err != nil || host != "127.0.0.1" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if t := r.URL.Query().Get("token"); t != "" && same(t) {
		http.SetCookie(w, &http.Cookie{Name: cookie, Value: t, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		to := "/"
		if id := r.URL.Query().Get("chat"); id != "" {
			to = "/#chat=" + url.QueryEscape(id)
		}
		http.Redirect(w, r, to, http.StatusFound)
		return
	}
	// 沙箱里的成果页面带不了 cookie，凭网址里电脑发的随机串。
	if k, err := r.Cookie(cookie); !strings.HasPrefix(r.URL.Path, "/view/") && (err != nil || !same(k.Value)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	switch p := r.URL.Path; {
	case p == "/link/status":
		c.mu.Lock()
		out := map[string]any{"paired": c.bond != nil, "seen": c.seen.UnixMilli()}
		if c.bond != nil {
			out["name"] = c.bond.Name
			out["home"] = !strings.HasPrefix(c.bond.Last, "100.")
		}
		if c.seen.IsZero() {
			out["seen"] = 0
		}
		c.mu.Unlock()
		answer(w, out)
	case p == "/link/pair" && c.Dev != "" && post(r):
		var in struct{ Link string }
		_ = json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in)
		if err := c.Pair(in.Link, "测试手机", c.Dev); err != nil {
			answer(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		c.Listen()
		answer(w, map[string]any{"ok": true})
	case p == "/link/retry" && post(r):
		c.cut()
		if err := c.hello(6 * time.Second); err != nil {
			answer(w, map[string]any{"ok": false, "error": errOff.Error()})
			return
		}
		answer(w, map[string]any{"ok": true})
	case p == "/link/unpair" && post(r):
		c.Unpair()
		answer(w, map[string]any{"ok": true})
	case strings.HasPrefix(p, "/api/"), strings.HasPrefix(p, "/files/"), strings.HasPrefix(p, "/view/"):
		c.forward(w, r)
	default:
		c.static(w, r)
	}
}

func post(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasPrefix(r.Header.Get("content-type"), "application/json")
}

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (c *Client) static(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	page, _ := fs.Sub(pages, "page")
	if strings.HasPrefix(r.URL.Path, "/page/") {
		http.StripPrefix("/page", http.FileServerFS(page)).ServeHTTP(w, r)
		return
	}
	if !c.Paired() {
		http.ServeFileFS(w, r, page, "index.html")
		return
	}
	if r.URL.Path == "/" { // 打开时看看界面有没有更新，电脑不在就用存着的
		_ = c.hello(2 * time.Second)
		if !c.Paired() {
			http.ServeFileFS(w, r, page, "index.html")
			return
		}
	}
	now := c.ui()
	if now == "" {
		http.ServeFileFS(w, r, page, "index.html")
		return
	}
	http.FileServerFS(os.DirFS(filepath.Join(c.dir, "ui-"+now))).ServeHTTP(w, r)
}

func (c *Client) forward(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	tr, b := c.tr, c.bond
	c.mu.Unlock()
	off := func(w http.ResponseWriter) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": errOff.Error()})
	}
	if b == nil {
		off(w)
		return
	}
	(&httputil.ReverseProxy{
		Transport: tr, FlushInterval: -1, ErrorLog: log.New(io.Discard, "", 0),
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme, p.Out.URL.Host, p.Out.Host = "https", "kkbots", "kkbots"
			p.Out.Header.Del("Cookie")
		},
		ModifyResponse: func(res *http.Response) error {
			if res.StatusCode == http.StatusUnauthorized {
				go c.gone(b)
				return nil
			}
			c.mu.Lock()
			c.seen = time.Now()
			c.mu.Unlock()
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { off(w) },
	}).ServeHTTP(w, r)
}
