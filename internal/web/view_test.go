package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/core"
	"github.com/kirin233x/kkbots/internal/model"
)

func TestView(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"r.html": "<!DOCTYPE html><p>x</p>", "s/a.css": "p{}", "x.pdf": "%PDF-1.4", ".env": "K=1", "p.svg": "<svg/>"} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	u := &UI{Token: "secret"}
	all, one := u.peeks.add(peek{root: dir, at: time.Now()}), u.peeks.add(peek{root: dir, only: "r.html", at: time.Now()})
	old := u.peeks.add(peek{root: dir, at: time.Now().Add(-2 * time.Hour)})
	get := func(path, host string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "http://"+host+path, nil)
		w := httptest.NewRecorder()
		u.ServeHTTP(w, r)
		return w
	}
	w := get("/view/"+all+"/r.html", "127.0.0.1:1")
	csp := w.Header().Get("Content-Security-Policy")
	if w.Code != 200 || !strings.HasPrefix(csp, "sandbox allow-scripts") || strings.Contains(csp, "same-origin") || !strings.Contains(csp, "connect-src https: data: blob:;") {
		t.Fatal(w.Code, csp)
	}
	if b := w.Body.String(); !strings.HasPrefix(b, "<!DOCTYPE html><meta http-equiv") || !strings.HasSuffix(b, "<p>x</p>") {
		t.Fatal(b)
	}
	if w := get("/view/"+all+"/p.svg", "localhost"); !strings.HasPrefix(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatal("SVG 里也能写脚本", w.Header())
	}
	for path, want := range map[string]int{"/view/" + all + "/s/a.css": 200, "/view/" + all + "/x.pdf": 200, "/view/" + all + "/.env": 404, "/view/" + all + "/../../etc/passwd": 404, "/view/" + one + "/r.html": 200, "/view/" + one + "/s/a.css": 404, "/view/" + old + "/r.html": 404, "/view/x/r.html": 404, "/view/": 404, "/api/state": 401} {
		if w := get(path, "127.0.0.1:1"); w.Code != want {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if w := get("/view/"+all+"/r.html", "evil.com"); w.Code != 403 {
		t.Fatal("别的域名解析过来的", w.Code)
	}
}

// 手机上攒着发：同一样东西只发最新的，次序按最后一次。
func TestBatch(t *testing.T) {
	var b batch
	s := func(run string) core.Event { return core.Event{Type: "stream", Stream: &core.Stream{RunID: run}} }
	m := core.Event{Type: "message", Message: &model.Message{ID: "1"}}
	for _, e := range []core.Event{{Type: "state", State: &core.State{}}, s("a"), m, s("b"), s("a"), {Type: "notify", Notify: &core.Notification{}}, {Type: "state", State: &core.State{}}} {
		b.add(e)
	}
	got := ""
	for _, e := range b.take() {
		got += e.Type + " "
		if e.Stream != nil {
			got += e.Stream.RunID + " "
		}
	}
	if got != "message stream b stream a notify state " || len(b.take()) != 0 {
		t.Fatal(got)
	}
}
