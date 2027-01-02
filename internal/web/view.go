package web

// 在应用里看成果。网页可能带脚本，是 bot 写的，要关起来：
// 每次打开发一个随机网址，只够读那一个项目里的普通文件；脚本能跑，但连不到应用的接口。

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kirin233x/kkbots/internal/core"
)

type peek struct {
	root string
	only string // 附件只有这一个文件
	at   time.Time
}

// peeks 是发出去的网址，一小时后作废。
type peeks struct {
	mu   sync.Mutex
	list map[string]peek
}

func (p *peeks) add(x peek) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.list == nil {
		p.list = map[string]peek{}
	}
	for k, v := range p.list {
		if time.Since(v.at) > time.Hour {
			delete(p.list, k)
		}
	}
	key := Token()
	p.list[key] = x
	return key
}

func (p *peeks) get(key string) (peek, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	x, ok := p.list[key]
	return x, ok && time.Since(x.at) < time.Hour
}

// openWork 返回预览要的内容。网页、图片、PDF 给一个网址。
func (u *UI) openWork(id string) (any, error) {
	s, err := u.Core.OpenWork(id)
	if err != nil {
		return nil, err
	}
	link := ""
	if s.Kind == "page" || s.Kind == "image" || s.Kind == "pdf" {
		x := peek{root: s.Root, at: time.Now()}
		if strings.HasPrefix(id, "f:") {
			x.only = s.Rel
		}
		parts := strings.Split(filepath.ToSlash(s.Rel), "/")
		for i := range parts {
			parts[i] = url.PathEscape(parts[i])
		}
		link = "/view/" + u.peeks.add(x) + "/" + strings.Join(parts, "/")
	}
	return struct {
		core.Seen
		URL string `json:"url,omitempty"`
	}{s, link}, nil
}

// 连接只许去外网，不许回应用自己；样式、脚本、图片可以用同一个项目里的。
const cage = "default-src 'self' wails: http://wails.localhost https: data: blob: 'unsafe-inline' 'unsafe-eval'; connect-src https: data: blob:; form-action 'none'; base-uri 'none'; object-src 'none'; frame-src https:"

func (u *UI) view(w http.ResponseWriter, r *http.Request) {
	key, rel, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/view/"), "/")
	x, ok := u.peeks.get(key)
	if !ok || r.Method != http.MethodGet || x.only != "" && rel != x.only {
		http.NotFound(w, r)
		return
	}
	at, err := core.Inside(x.root, rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	in, err := os.Open(at)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer in.Close()
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	kind := mime.TypeByExtension(strings.ToLower(filepath.Ext(at)))
	if kind == "" {
		kind = "application/octet-stream"
	}
	h.Set("Content-Type", kind)
	switch {
	case strings.HasPrefix(kind, "application/pdf"): // 系统自带的阅读器在沙箱里打不开，它也不跑页面脚本
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; object-src 'self'; plugin-types application/pdf")
	case strings.HasPrefix(kind, "text/html"), strings.Contains(kind, "svg"), strings.Contains(kind, "xml"):
		h.Set("Content-Security-Policy", "sandbox allow-scripts allow-popups; "+cage)
		if strings.HasPrefix(kind, "text/html") {
			// 有的网页视图不认自定义协议上的响应头，页面里再写一遍。
			b, err := io.ReadAll(io.LimitReader(in, 20<<20))
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(guarded(b))
			return
		}
	}
	h.Set("Access-Control-Allow-Origin", "*") // 沙箱里的页面没有来源，字体和模块脚本要这个才读得到
	http.ServeContent(w, r, "", time.Time{}, in)
}

// guarded 在网页最前面加上限制。放在文档类型声明后面，不然会变成怪异模式。
func guarded(b []byte) []byte {
	tag := []byte(`<meta http-equiv="Content-Security-Policy" content="` + cage + `">`)
	head := bytes.ToLower(b[:min(len(b), 1024)])
	at := 0
	if i := bytes.Index(head, []byte("<!doctype")); i >= 0 {
		if j := bytes.IndexByte(head[i:], '>'); j >= 0 {
			at = i + j + 1
		}
	}
	return append(append(append([]byte{}, b[:at]...), tag...), b[at:]...)
}
