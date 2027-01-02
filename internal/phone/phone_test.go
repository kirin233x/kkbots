package phone

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kirin233x/kkbots/internal/core"
	"github.com/kirin233x/kkbots/internal/link"
	"github.com/kirin233x/kkbots/internal/remote"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 400 {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("等不到：" + what)
}

type vault struct {
	mu   sync.Mutex
	text string
}

func (v *vault) Load() string { v.mu.Lock(); defer v.mu.Unlock(); return v.text }
func (v *vault) Save(s string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.text = s
	return nil
}

type told struct {
	mu    sync.Mutex
	notes []string
	gone  int
}

func (e *told) Notify(_ int64, kind, title, _, _ string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.notes = append(e.notes, kind+title)
}
func (e *told) Gone() { e.mu.Lock(); defer e.mu.Unlock(); e.gone++ }
func (e *told) got() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return strings.Join(e.notes, ",")
}

// rig 是一台假电脑和一台手机。
type rig struct {
	t      *testing.T
	dir    string
	host   *remote.Host
	events chan core.Event
	page   string
	c      *Client
	v      *vault
	e      *told
	web    *http.Client
	base   string
	apple  []string
}

func (r *rig) up() {
	r.events = make(chan core.Event, 10)
	api := http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/api/events" {
			fmt.Fprint(w, "data: 1\n\n")
			w.(http.Flusher).Flush()
			<-q.Context().Done()
			return
		}
		b, _ := io.ReadAll(q.Body)
		if q.Header.Get("Cookie") != "" {
			r.t.Error("手机本机的令牌不该传给电脑")
		}
		fmt.Fprint(w, q.Method, " ", q.URL.Path, " ", string(b))
	})
	h, err := remote.Open(remote.Options{Dir: r.dir, API: api, Assets: fstest.MapFS{"index.html": {Data: []byte(r.page)}, "js/a.js": {Data: []byte("1")}},
		Subscribe: func() (<-chan core.Event, func()) { return r.events, func() {} }, Addrs: []string{"127.0.0.2", "127.0.0.1"}, Apple: r.apple})
	must(r.t, err)
	r.host = h
}

func setup(t *testing.T) *rig {
	r := &rig{t: t, dir: t.TempDir(), page: "<p>界面一</p>", v: &vault{}, e: &told{}}
	r.up()
	t.Cleanup(func() { r.host.Close(); r.c.Unpair() })
	r.c = New(t.TempDir(), r.v, r.e)
	r.open()
	return r
}

func (r *rig) open() {
	u, err := r.c.Open()
	must(r.t, err)
	jar, _ := cookiejar.New(nil)
	r.web = &http.Client{Jar: jar, Timeout: 15 * time.Second}
	r.base = u[:strings.Index(u, "/?")]
	r.get("/" + u[strings.Index(u, "?"):])
}

func (r *rig) get(path string) string {
	r.t.Helper()
	res, err := r.web.Get(r.base + path)
	must(r.t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

func (r *rig) post(path, body string) string {
	r.t.Helper()
	res, err := r.web.Post(r.base+path, "application/json", strings.NewReader(body))
	must(r.t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

func (r *rig) pair() {
	r.t.Helper()
	p, err := r.host.Pair()
	must(r.t, err)
	must(r.t, r.c.Pair(p.Link, "小米", "android"))
}

func TestPairAndUse(t *testing.T) {
	r := setup(t)
	if got := r.get("/"); strings.Contains(got, "界面一") || !strings.Contains(got, "绑定你的电脑") || !strings.Contains(r.get("/page/pair.js"), "kkPaired") {
		t.Fatal("没绑定时先看到绑定页")
	}
	r.pair()
	if s := r.host.Status(); len(s.Phones) != 1 || s.Phones[0].Name != "小米" || s.Paired != s.Phones[0].ID || s.Live || !s.Phones[0].Online {
		t.Fatalf("%+v", s)
	}
	if got := r.get("/"); got != "<p>界面一</p>" {
		t.Fatal(got)
	}
	if got := r.post("/api/send", `{"text":"好"}`); got != `POST /api/send {"text":"好"}` {
		t.Fatal(got)
	}
	if got := r.post("/api/saveSettings", "{}"); !strings.Contains(got, "要在电脑上改") {
		t.Fatal(got)
	}
	if got := r.post("/api/allowAlways", "{}"); !strings.Contains(got, "要在电脑上改") {
		t.Fatal(got)
	}
	if b, _ := os.ReadFile(filepath.Join(r.dir, "phones.json")); strings.Contains(string(b), "PRIVATE") || strings.Contains(r.v.Load(), "PRIVATE") == false {
		t.Fatal("电脑不该有手机的钥匙，手机自己要有")
	}
	// 电脑重启、界面更新：端口不变，手机不用重新绑。
	r.host.Close()
	if got := r.post("/api/send", "{}"); !strings.Contains(got, "没连上电脑") {
		t.Fatal(got)
	}
	if got := r.get("/"); got != "<p>界面一</p>" {
		t.Fatal("电脑不在也要打得开", got)
	}
	r.page = "<p>界面二</p>"
	r.up()
	wait(t, "连回来并换上新界面", func() bool { return r.get("/") == "<p>界面二</p>" })
	// 手机应用重启。
	r.c = New(r.c.dir, r.v, r.e)
	r.open()
	if got := r.post("/api/stop", "{}"); got != "POST /api/stop {}" {
		t.Fatal(got)
	}
}

func TestRemovePhone(t *testing.T) {
	r := setup(t)
	r.pair()
	res, err := r.web.Get(r.base + "/api/events")
	must(t, err)
	defer res.Body.Close()
	buf := make([]byte, 9)
	_, err = io.ReadFull(res.Body, buf)
	must(t, err)
	must(t, r.host.Remove(r.host.Status().Phones[0].ID))
	if _, err := io.ReadAll(res.Body); err == nil && len(r.host.Status().Phones) != 0 {
		t.Fatal("正在看的也要立刻断")
	}
	r.post("/api/send", "{}")
	wait(t, "手机知道自己被断开", func() bool { return !r.c.Paired() && r.v.Load() == "" })
	wait(t, "应用也知道", func() bool { r.e.mu.Lock(); defer r.e.mu.Unlock(); return r.e.gone == 1 })
}

func TestPairOnce(t *testing.T) {
	r := setup(t)
	p, err := r.host.Pair()
	must(t, err)
	s := p.Link
	wrong := strings.Replace(s, "c=", "c=x", 1)
	if err := r.c.Pair(wrong, "a", "ios"); err == nil || !strings.Contains(err.Error(), "不对") {
		t.Fatal(err)
	}
	must(t, r.c.Pair(s, "a", "ios"))
	two := New(t.TempDir(), &vault{}, &told{})
	if err := two.Pair(s, "b", "ios"); err == nil || two.Paired() {
		t.Fatal("二维码只能用一次")
	}
	p, _ = r.host.Pair()
	s = p.Link
	for range 5 {
		_ = two.Pair(strings.Replace(s, "c=", "c=x", 1), "b", "ios")
	}
	if two.Pair(s, "b", "ios") == nil {
		t.Fatal("猜错几次就作废")
	}
	// 冒充的电脑：地址对，钥匙不对。
	p, _ = r.host.Pair()
	in, _ := link.ParseInvite(p.Link)
	in.Print = strings.Repeat("A", 43)
	if err := two.Pair(in.String(), "b", "ios"); err != link.ErrStranger && (err == nil || !strings.Contains(err.Error(), "不是绑定过的")) {
		t.Fatal(err)
	}
	r.host.StopPairing()
	if two.Pair(p.Link, "b", "ios") == nil {
		t.Fatal("收起二维码就作废")
	}
	for _, bad := range []string{"", "https://x", "kkbots://pair", "kkbots://pair?v=2&a=1.1.1.1:1&k=x&c=y", "kkbots://pair?v=1&a=x&k=x&c=y"} {
		if two.Pair(bad, "", "") == nil {
			t.Error(bad)
		}
	}
}

func TestStrangersStayOut(t *testing.T) {
	r := setup(t)
	r.pair()
	_, port, _ := net.SplitHostPort(r.c.bond.Last)
	key, _ := link.NewKey()
	cert, _ := link.Certificate(key)
	get := func(conf *tls.Config) (int, error) {
		res, err := (&http.Client{Transport: &http.Transport{TLSClientConfig: conf, ForceAttemptHTTP2: true}}).Get("https://127.0.0.1:" + port + "/link/ui")
		if err != nil {
			return 0, err
		}
		res.Body.Close()
		return res.StatusCode, nil
	}
	if code, err := get(link.ClientTLS(cert, r.c.bond.Print)); err != nil || code != 401 {
		t.Fatal("没绑定的手机", code, err)
	}
	if code, err := get(&tls.Config{InsecureSkipVerify: true, NextProtos: []string{"h2"}}); err == nil {
		t.Fatal("没带钥匙的连不上", code)
	}
	// 手机本机的小服务也要令牌，别的应用、别的域名进不来。
	for _, host := range []string{"", "evil.com"} {
		q := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1/api/state", nil)
		if host != "" {
			q.Host = host
		}
		w := httptest.NewRecorder()
		r.c.ServeHTTP(w, q)
		if w.Code != 403 {
			t.Error(host, w.Code)
		}
	}
}

func TestNotes(t *testing.T) {
	r := setup(t)
	r.events <- core.Event{Notify: &core.Notification{Kind: "done", Title: "绑定前的"}}
	time.Sleep(50 * time.Millisecond)
	r.pair()
	r.c.Listen()
	r.c.Listen()
	r.events <- core.Event{Notify: &core.Notification{Kind: "decide", Title: "一"}}
	wait(t, "第一条", func() bool { return r.e.got() == "decide一" })
	// 人在电脑前时，做完的不用说，要他决定的还是说。
	r.host.Here()
	r.events <- core.Event{Notify: &core.Notification{Kind: "done", Title: "不说"}}
	r.events <- core.Event{Notify: &core.Notification{Kind: "error", Title: "二"}}
	wait(t, "只说第二条", func() bool { return r.e.got() == "decide一,error二" })
	// 断线时攒着，连上补，不重复。
	r.c.Quiet()
	time.Sleep(100 * time.Millisecond)
	r.events <- core.Event{Notify: &core.Notification{Kind: "error", Title: "三"}}
	r.events <- core.Event{Notify: &core.Notification{Kind: "decide", Title: "四"}}
	r.c = New(r.c.dir, r.v, r.e)
	r.c.Listen()
	wait(t, "补上两条", func() bool { return r.e.got() == "decide一,error二,error三,decide四" })
}

func TestMoved(t *testing.T) {
	r := setup(t)
	r.pair()
	r.c.cut() // 换了网络，旧连接都没了
	if got := r.post("/api/stop", "{}"); got != "POST /api/stop {}" {
		t.Fatal(got)
	}
	r.c.Moved()
	var s struct {
		Paired bool
		Seen   int64
	}
	must(t, json.Unmarshal([]byte(r.get("/link/status")), &s))
	if !s.Paired || s.Seen == 0 {
		t.Fatal(s)
	}
	// 系统把本机端口收走了，再开还是原来的网址。
	before, _ := r.c.Open()
	r.c.ln.Close()
	after, err := r.c.Open()
	must(t, err)
	if before != after {
		t.Fatal(before, after)
	}
}
