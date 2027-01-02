package phone

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/kirin233x/kkbots/internal/core"
)

// 锁屏通知：手机报编号，电脑发给苹果；应用自己不再弹；手机上删了应用就不再发。
func TestPush(t *testing.T) {
	var mu sync.Mutex
	var got []string
	code := 200
	apple := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		got = append(got, r.URL.Path+string(b))
		w.WriteHeader(code)
		if code != 200 {
			_, _ = io.WriteString(w, `{"reason":"Unregistered"}`)
		}
	}))
	defer apple.Close()
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(got) }
	r := &rig{t: t, dir: t.TempDir(), page: "x", v: &vault{}, e: &told{}, apple: []string{apple.URL}}
	r.up()
	t.Cleanup(func() { r.host.Close(); r.c.Unpair() })
	r.c = New(t.TempDir(), r.v, r.e)
	r.open()
	token := strings.Repeat("ab", 32)
	r.c.SetPush(token, "com.x") // 还没绑定就拿到了编号，绑上后要补报
	p, err := r.host.Pair()
	must(t, err)
	must(t, r.c.Pair(p.Link, "iPhone", "ios"))
	if s := r.host.Status(); s.Push.On || s.Push.Ready != 1 || s.Phones[0].Token != "" {
		t.Fatalf("%+v", s)
	}
	if r.c.Pushed() {
		t.Fatal("电脑还没设好推送，应用要自己弹")
	}
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	text := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if r.host.SavePush("乱写", "ABC1234567", "TEAM123456", false) == nil {
		t.Fatal("密钥不对要说")
	}
	must(t, r.host.SavePush(text, "abc1234567 ", "TEAM123456", false))
	must(t, r.c.hello(5e9))
	must(t, r.host.TestPush())
	if count() != 1 || !r.c.Pushed() {
		t.Fatal(got)
	}
	r.c.Listen()
	r.events <- core.Event{Notify: &core.Notification{Kind: "decide", Title: "开发", Body: "想要推送代码", ChatID: "g1"}}
	wait(t, "发给苹果", func() bool { return count() == 2 })
	if !strings.HasPrefix(got[1], "/3/device/"+token) || !strings.Contains(got[1], "想要推送代码") || r.e.got() != "" {
		t.Fatal("苹果送了，应用就不该再弹", got[1], r.e.got())
	}
	must(t, r.host.SavePush("", "ABC1234567", "TEAM123456", true))
	r.events <- core.Event{Notify: &core.Notification{Kind: "error", Title: "开发", Body: "机密"}}
	wait(t, "不写内容", func() bool { return count() == 3 })
	if strings.Contains(got[2], "机密") || !strings.Contains(got[2], "有事找你") {
		t.Fatal(got[2])
	}
	// 人在电脑前，做完的不推。
	r.host.Here()
	r.events <- core.Event{Notify: &core.Notification{Kind: "done", Title: "x"}}
	mu.Lock()
	code = 410
	mu.Unlock()
	r.events <- core.Event{Notify: &core.Notification{Kind: "decide", Title: "y"}}
	wait(t, "应用删了就不再记着它", func() bool { return r.host.Status().Push.Ready == 0 })
	if count() != 4 {
		t.Fatal(got)
	}
	// 密钥只在自己的文件里，重启后还能用。
	b, _ := os.ReadFile(filepath.Join(r.dir, "phones.json"))
	if strings.Contains(string(b), "PRIVATE") {
		t.Fatal("密钥不该写进名单")
	}
	if st, _ := os.Stat(filepath.Join(r.dir, "apns.pem")); st.Mode().Perm() != 0o600 {
		t.Fatal(st.Mode())
	}
	r.host.Close()
	r.up()
	if s := r.host.Status().Push; !s.On || !s.Brief {
		t.Fatalf("%+v", s)
	}
	must(t, r.host.DropPush())
	if _, err := os.Stat(filepath.Join(r.dir, "apns.pem")); err == nil || r.host.Status().Push.On {
		t.Fatal("删掉要删干净")
	}
}
