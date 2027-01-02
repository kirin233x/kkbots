package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kirin233x/kkbots/internal/policy"
)

func TestWorks(t *testing.T) {
	h := easy(t, func(c call) (string, error) {
		for name, text := range map[string]string{"out/report.html": "<h1>好</h1>", "out/a.css": "h1{}", "数据.csv": "a,b\n1,2\n", "main.go": "package x", "README.md": "# x", ".hidden/x.html": "x"} {
			at := filepath.Join(c.req.Workdir, name)
			c.obs.Check(policy.Call{Tool: "Write", Path: at})
			_ = os.MkdirAll(filepath.Dir(at), 0o755)
			_ = os.WriteFile(at, []byte(text), 0o644)
		}
		return c.tool("share_file", map[string]string{"path": "数据.csv", "text": "表在这"})
	})
	dev := h.bot("开发").ID
	dm := "dm-" + dev
	must(t, h.c.Send(dm, "出个报告"))
	h.idle()
	h.wait("合进来", func() bool { s := h.c.State().Tasks; return len(s) == 1 && s[0].Trusted })
	list, err := h.c.Works(dev, "")
	must(t, err)
	got := map[string]string{}
	for _, w := range list {
		got[w.ID[:1]+w.Name] = w.Kind
		s, err := h.c.OpenWork(w.ID)
		must(t, err)
		if w.Kind == "table" && s.Text != "a,b\n1,2\n" {
			t.Error(s)
		}
	}
	if len(got) != 3 || got["treport.html"] != "page" || got["f数据.csv"] != "table" || got["t数据.csv"] != "table" {
		t.Fatal("代码、说明、隐藏文件不算成果", got)
	}
	if none, _ := h.c.Works(h.bot("助理").ID, ""); len(none) != 0 {
		t.Fatal("别人的不算它的", none)
	}
	id := "t:" + h.c.State().Tasks[0].ID + ":"
	for _, bad := range []string{id + "../../etc/passwd", id + "没改过.html", id + ".hidden/x.html", "f:没有", "x:1", ""} {
		if _, err := h.c.OpenWork(bad); err == nil {
			t.Errorf("%q 不该打得开", bad)
		}
	}
	must(t, os.Remove(filepath.Join(h.work, "out/report.html")))
	if list, _ = h.c.Works("", dm); len(list) != 2 {
		t.Fatal("删掉的不再列", list)
	}
}

func TestInside(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "a/ok.html", "x")
	put(t, dir, ".env", "KEY=1")
	put(t, dir, "a/server.pem", "x")
	put(t, dir, ".git/config", "x")
	must(t, os.Symlink("/etc/hosts", filepath.Join(dir, "a", "link.txt")))
	must(t, os.Symlink(filepath.Join(dir, ".env"), filepath.Join(dir, "a", "env.txt")))
	for p, want := range map[string]bool{"a/ok.html": true, "/a/ok.html": true, "a/../a/ok.html": true, ".env": false, "a/server.pem": false, ".git/config": false, "a/link.txt": false, "a/env.txt": false, "../x": false, "a": false, "": false, "没有": false} {
		at, err := Inside(dir, p)
		if (err == nil) != want || want && !strings.HasSuffix(at, "ok.html") {
			t.Errorf("%q: %s %v", p, at, err)
		}
	}
}
