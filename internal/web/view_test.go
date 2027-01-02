package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
