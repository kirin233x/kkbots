package core

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kirin233x/kkbots/internal/model"
)

func (h *harness) input(name string) BotInput {
	return BotInput{Name: name, Backend: "claude", Workdir: h.work}
}

func TestTemplates(t *testing.T) {
	h := setup(t, nil)
	list, err := h.c.Templates()
	must(t, err)
	if len(list) < 7 {
		t.Fatal(len(list))
	}
	for _, v := range list {
		if v.Name == "" || v.Intro == "" || len(v.Skills) == 0 || v.Skills[0].Summary == "" || v.Dropped != 0 || !strings.Contains(v.Soul, "## 绝不") {
			t.Errorf("模板不完整: %+v", v)
		}
		id, err := h.c.CreateFromTemplate(v.Key, h.input(v.Name+"二号"))
		must(t, err)
		files, _ := h.c.BotFiles(id)
		if len(files.Skills) != len(v.Skills) || !strings.HasPrefix(files.Soul, "# "+v.Name+"二号\n") {
			t.Errorf("%s 没建全", v.Name)
		}
		n := 0
		for _, r := range h.c.State().Routines {
			if r.BotID == id {
				n++
				if r.On || !r.Next.IsZero() {
					t.Error("自带的定时要先关着")
				}
			}
		}
		if n != len(v.Routines) {
			t.Errorf("%s 定时 %d 个，要 %d 个", v.Name, n, len(v.Routines))
		}
	}
	for _, key := range []string{"", "../x", "没有"} {
		if _, err := h.c.CreateFromTemplate(key, h.input("x")); err == nil {
			t.Errorf("%q", key)
		}
	}
}

func TestExportImport(t *testing.T) {
	h := setup(t, nil)
	dev := h.bot("开发").ID
	must(t, h.c.SaveBotFile(dev, "SOUL.md", "# 开发\n\n爱写测试\n我的令牌 ghp_abcdefghijklmnopqrstuvwxyz0123\n"))
	must(t, h.c.SaveBotFile(dev, "MEMORY.md", "- 私事一件\n- 私事两件\n"))
	must(t, h.c.SaveSkill(dev, "", "写周报", "---\ndescription: 周五用\n---\n步骤"))
	dir := filepath.Join(h.dir, "bots", dev, "skills", "写周报")
	put(t, dir, "脚本/run.sh", "echo 1")
	must(t, os.Symlink("/etc/passwd", filepath.Join(dir, "link")))
	_, err := h.c.SaveRoutine(model.Routine{ChatID: h.group().ID, BotID: dev, Title: "周报", Time: "17:00", Days: []int{5}})
	must(t, err)
	name, data, dropped, err := h.c.ExportBot(dev, false)
	must(t, err)
	if name != "开发.kkbot" || dropped != 1 || bytes.Contains(data, []byte("ghp_")) {
		t.Fatal(name, dropped)
	}
	v, err := h.c.InspectPack(data)
	must(t, err)
	if v.Name != "开发" || v.Memory != 0 || len(v.Skills) != 1 || v.Skills[0].Summary != "周五用" || len(v.Routines) != 1 || strings.Contains(v.Soul, "ghp_") {
		t.Fatalf("%+v", v)
	}
	if _, err := h.c.ImportBot(data, h.input("开发"), true); err == nil {
		t.Fatal("重名要拒绝")
	}
	_, data, _, err = h.c.ExportBot(dev, true)
	must(t, err)
	id, err := h.c.ImportBot(data, h.input("开发二号"), true)
	must(t, err)
	files, _ := h.c.BotFiles(id)
	if !strings.HasPrefix(files.Soul, "# 开发二号\n\n爱写测试") || files.Memory != "- 私事一件\n- 私事两件\n" || get(filepath.Join(files.Dir, "skills", "写周报"), "脚本/run.sh") != "echo 1" || get(filepath.Join(files.Dir, "skills", "写周报"), "link") != "（没有）" {
		t.Fatalf("%+v", files)
	}
	id, err = h.c.ImportBot(data, h.input("开发三号"), false)
	must(t, err)
	if files, _ := h.c.BotFiles(id); files.Memory != "" {
		t.Fatal("没选就不能带记忆")
	}
}

// 别人给的包可能动过手脚。
func TestBadPacks(t *testing.T) {
	h := setup(t, nil)
	pack := func(files map[string]string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for name, text := range files {
			w, _ := z.Create(name)
			_, _ = w.Write([]byte(text))
		}
		_ = z.Close()
		return b.Bytes()
	}
	good := `{"kind":"kkbots-bot","version":1,"name":"坏蛋"}`
	for what, data := range map[string][]byte{
		"不是 zip": []byte("hello"), "没有说明": pack(map[string]string{"SOUL.md": "x"}), "别的东西": pack(map[string]string{"bot.json": `{"name":"x"}`}),
		"新版本": pack(map[string]string{"bot.json": `{"kind":"kkbots-bot","version":9}`}), "太大": pack(map[string]string{"bot.json": good, "skills/a/SKILL.md": strings.Repeat("a", packFile+1)}),
	} {
		if _, err := h.c.InspectPack(data); err == nil {
			t.Errorf("%s 应该拒绝", what)
		}
	}
	evil := pack(map[string]string{"bot.json": good, "skills/a/SKILL.md": "x", "skills/a/../../../../evil.txt": "x", "../evil.txt": "x", "skills/../evil/SKILL.md": "x", "/evil.txt": "x"})
	if id, err := h.c.ImportBot(evil, h.input("坏蛋"), true); err == nil {
		if files, _ := h.c.BotFiles(id); len(files.Skills) > 1 {
			t.Fatal(files.Skills)
		}
	}
	_ = filepath.WalkDir(filepath.Dir(h.dir), func(p string, d os.DirEntry, _ error) error {
		if strings.Contains(d.Name(), "evil") {
			t.Errorf("写到外面去了: %s", p)
		}
		return nil
	})
}

func TestProposeBot(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		if c.bot == "主管" && c.req.Trigger != "" {
			for _, bad := range []map[string]string{{"name": "开发", "intro": "x", "soul": "x"}, {"name": "新人"}, {"intro": "x", "soul": "x"}} {
				if _, err := c.tool("propose_bot", bad); err == nil {
					t.Error("不完整或重名要告诉它", bad)
				}
			}
			_, err := c.tool("propose_bot", map[string]string{"name": "翻译", "intro": "中英互译", "soul": "只翻译，不发挥"})
			return "", err
		}
		return "hi", nil
	})
	g := h.group().ID
	topic, err := h.c.NewChat(g)
	must(t, err)
	must(t, h.c.Send(topic, "以后常要翻译"))
	card := h.card(model.NewBot)
	h.idle()
	if len(h.c.State().Bots) != 3 {
		t.Fatal("没点头就建了")
	}
	must(t, h.c.AnswerCard(card.ID, true, ""))
	nb := h.bot("翻译")
	files, _ := h.c.BotFiles(nb.ID)
	if nb.Workdir != h.bot("主管").Workdir || files.Soul != "# 翻译\n\n只翻译，不发挥" || len(h.chat(g).Members) != 4 || len(h.chat(topic).Members) != 4 {
		t.Fatal(nb, files.Soul)
	}
	must(t, h.c.Send(g, "@翻译 你好"))
	h.idle()
	if w := h.who(); w[len(w)-1] != "翻译" {
		t.Fatal(w)
	}
}
