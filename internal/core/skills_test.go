package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

func TestSkills(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		if c.bot == "开发" && strings.Contains(c.req.Trigger, "共享") {
			if _, err := c.tool("propose_skill", map[string]string{"name": "没有的"}); err == nil {
				t.Error("没有的技能不能提议")
			}
			_, err := c.tool("propose_skill", map[string]string{"name": "写周报"})
			return "好", err
		}
		shared := filepath.Join(filepath.Dir(filepath.Dir(c.req.Dirs[0])), "shared", "skills", "写周报", "SKILL.md")
		if c.obs.Check(policy.Call{Tool: "Read", Path: shared}).Action != policy.Allow || c.obs.Check(policy.Call{Tool: "Edit", Path: shared}).Action != policy.Deny {
			t.Error("共享技能只能读")
		}
		return "好", nil
	})
	dev := h.bot("开发").ID
	text := "---\ndescription: \"每周五写周报时用\"\n---\n\n1. 看提交记录\n"
	must(t, h.c.SaveSkill(dev, "", "写周报", text))
	put(t, filepath.Join(h.dir, "bots", dev, "skills", "写周报"), "模板.md", "模板")
	for _, name := range []string{"", "../x", "a/b", ".藏", strings.Repeat("长", 41)} {
		if h.c.SaveSkill(dev, "", name, text) == nil {
			t.Errorf("%q 不该能用", name)
		}
	}
	if h.c.SaveSkill(dev, "", "写周报", text) == nil || h.c.SaveSkill(dev, "", "空", " ") == nil || h.c.SaveSkill("没有", "", "x", text) == nil {
		t.Fatal("重名、空内容、没有的 bot 都要拒绝")
	}
	must(t, h.c.SaveSkill(dev, "写周报", "周报", text))
	must(t, h.c.SaveSkill(dev, "周报", "写周报", text))
	files, _ := h.c.BotFiles(dev)
	if len(files.Skills) != 1 || files.Skills[0].Summary != "每周五写周报时用" {
		t.Fatal(files.Skills)
	}
	h.send("@开发 把周报技能共享给大家")
	card := h.card(model.ShareSkill)
	h.idle()
	if len(h.c.SharedSkills()) != 0 {
		t.Fatal("没点头就共享了")
	}
	must(t, h.c.AnswerCard(card.ID, true, ""))
	if s := h.c.SharedSkills(); len(s) != 1 || !s[0].Shared || get(filepath.Dir(s[0].Path), "模板.md") != "模板" {
		t.Fatal(s)
	}
	h.send("@助理 你好")
	h.idle()
	calls := h.f.calls
	if !strings.Contains(calls[len(calls)-1].req.SystemPrompt, "写周报：每周五写周报时用") {
		t.Fatal("别的成员看不到共享技能")
	}
	must(t, h.c.SaveSkill(dev, "", "写周报", text))
	if h.c.ShareSkill(dev, "写周报") == nil {
		t.Fatal("同名的不能盖掉")
	}
	must(t, h.c.DeleteSkill("", "写周报"))
	if _, err := h.c.ReadSkill("", "写周报"); err == nil {
		t.Fatal("没删掉")
	}
	if e, _ := os.ReadDir(filepath.Join(h.dir, "trash")); len(e) != 1 {
		t.Fatal("删掉的要能找回来")
	}
}
