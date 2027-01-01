package core

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kirin233x/kkbots/internal/model"
)

// 1×1 的 PNG。
var pixel, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

func TestSendFiles(t *testing.T) {
	h := setup(t, nil)
	img, err := h.c.AddFile("../../截图.png", bytes.NewReader(pixel))
	must(t, err)
	doc, err := h.c.AddFile("说明.md", strings.NewReader("# 你好"))
	must(t, err)
	if img.Name != "截图.png" || img.Type != "image/png" || doc.Type == "image/png" {
		t.Fatal(img, doc)
	}
	must(t, h.c.Send(h.group().ID, "@开发 看图", img.ID, doc.ID))
	h.idle()
	req := h.f.calls[0].req
	if len(req.Images) != 1 || !strings.Contains(req.Prompt, "截图.png") || !strings.Contains(req.Prompt, "说明.md") || get(filepath.Dir(req.Images[0]), "截图.png") != string(pixel) {
		t.Fatal(req.Images, req.Prompt)
	}
	// 只发图不写字也行；重启后还在。
	again, _ := h.c.AddFile("b.png", bytes.NewReader(pixel))
	h.c.Close()
	h.open()
	if h.c.Send(h.group().ID, "", again.ID) == nil {
		t.Fatal("没发出去的附件重启后不算数")
	}
	again, _ = h.c.AddFile("b.png", bytes.NewReader(pixel))
	must(t, h.c.Send(h.group().ID, "", again.ID))
	h.idle()
	if _, _, err := h.c.Attachment(img.ID); err != nil {
		t.Fatal(err)
	}
	if h.c.Send(h.group().ID, "") == nil || h.c.Send(h.group().ID, "x", "没有") == nil {
		t.Fatal("空消息和不存在的附件要拒绝")
	}
	other := "dm-" + h.bot("助理").ID
	if h.c.Send(other, "x", img.ID) == nil {
		t.Fatal("别的会话的附件不能直接拿来用")
	}
	if _, err := h.c.AddFile("大.bin", bytes.NewReader(make([]byte, fileMax+1))); err == nil {
		t.Fatal("太大要拒绝")
	}
	// 删群时一起删。
	_, path, _ := h.c.Attachment(img.ID)
	must(t, h.c.DeleteGroup(h.group().ID))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("会话删了附件还在")
	}
}

func TestShareFile(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		put(t, c.req.Workdir, "out/图.png", string(pixel))
		for path, ok := range map[string]bool{"out/图.png": true, "没有.png": false, "out": false, "": false,
			filepath.Join(filepath.Dir(c.req.Dirs[0]), "别人", "MEMORY.md"): false} {
			if _, err := c.tool("share_file", map[string]string{"path": path, "text": "画好了"}); (err == nil) != ok {
				t.Errorf("%q: %v", path, err)
			}
		}
		return "", nil
	})
	h.send("@开发 画图")
	h.idle()
	ms, _ := h.c.Messages(h.group().ID, 0)
	var got []model.Message
	for _, m := range ms {
		if len(m.Files) > 0 {
			got = append(got, m)
		}
	}
	if len(got) != 1 || got[0].Text != "画好了" || got[0].Files[0].Name != "图.png" || got[0].Sender != h.bot("开发").ID {
		t.Fatal(got)
	}
}

func TestSearch(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		return "登录页的 **表单校验** 在 src/login.ts，100% 完成", nil
	})
	g := h.group().ID
	for range 30 {
		h.send("@开发 随便说点什么，<b>标签</b> & 符号")
		h.idle()
	}
	h.send("@开发 帮我找 Login 的表单")
	h.idle()
	for q, want := range map[string]int{"表单校验": 31, "LOGIN 表单": 32, "login.ts 完成": 31, "100%": 31, "1%0": 0, "没有这个词": 0, "<b>标签": 30, "": 0} {
		hits, err := h.c.Search(q)
		if err != nil || len(hits) != want {
			t.Errorf("%q: %d 条 %v", q, len(hits), err)
		}
	}
	hits, _ := h.c.Search("帮我找")
	if len(hits) != 1 || hits[0].ChatID != g || !strings.Contains(hits[0].Text, "帮我找 Login") {
		t.Fatal(hits)
	}
	first, _ := h.c.Since(g, 1)
	if len(first) != 62 || first[0].Seq > first[61].Seq {
		t.Fatal(len(first))
	}
	dev := h.bot("开发").ID
	must(t, h.c.SaveSkill(dev, "", "写周报", "步骤"))
	must(t, h.c.SaveSkill("", "", "查日志", "步骤"))
	if a, b := h.c.SkillsFor(g, ""), h.c.SkillsFor(g, "@开发 "); len(a) != 1 || len(b) != 2 || b[0].Owner != dev {
		t.Fatal(a, b)
	}
}
