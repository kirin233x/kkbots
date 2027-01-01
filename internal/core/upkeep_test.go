package core

import (
	"strings"
	"testing"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

func (h *harness) memory(bot string) string {
	return readFile(h.c.memoryPath(h.bot(bot).ID))
}

func TestTidy(t *testing.T) {
	reply := "<memory>\n## 喜好\n- 用户喜欢短句\n- 项目用 Go\n</memory>"
	var seen []call
	h := setup(t, func(c call) (string, error) {
		if c.req.Trigger != "整理记忆" {
			return "好", nil
		}
		seen = append(seen, c)
		if c.obs.Check(policy.Call{Tool: "Bash", Command: "ls"}).Action != policy.Deny {
			t.Error("整理时不该能用工具")
		}
		return "好的。\n" + reply, nil
	})
	dev := h.bot("开发").ID
	before := "- 用户喜欢短句\n- 用户喜欢短句子\n- 项目用 Go\n"
	must(t, h.c.SaveBotFile(dev, "MEMORY.md", before))
	h.send("@开发 以后回答短一点")
	must(t, h.c.Send("dm-"+h.bot("助理").ID, "这是只跟助理说的悄悄话"))
	h.idle()
	ms := len(h.who())
	got, err := h.c.Tidy(dev)
	must(t, err)
	if h.memory("开发") != "## 喜好\n- 用户喜欢短句\n- 项目用 Go\n" || got.Before != before || !got.Undo || got.At.IsZero() {
		t.Fatalf("%q %+v", h.memory("开发"), got)
	}
	p := seen[0].req.Prompt
	if !strings.Contains(p, "以后回答短一点") || !strings.Contains(p, "用户喜欢短句子") || strings.Contains(p, "悄悄话") || len(h.who()) != ms+1 {
		t.Fatal("听到的不对", p)
	}
	// 同样的对话不会再看一遍。
	_, err = h.c.Tidy(dev)
	must(t, err)
	if strings.Contains(seen[1].req.Prompt, "以后回答短一点") {
		t.Fatal("重复看了")
	}
	must(t, h.c.UndoTidy(dev))
	if h.memory("开发") != before || h.c.UndoTidy(dev) == nil {
		t.Fatal("没撤销干净")
	}
	// 结果不对头：一个字都不改。
	long := strings.Repeat("- 一条很重要的长期记忆，不能丢，真的不能丢\n", 30)
	must(t, h.c.SaveBotFile(dev, "MEMORY.md", long))
	for _, bad := range []string{"", "整理好了", "<memory></memory>", "<memory>\n- 就剩一条\n</memory>", "<memory>\n" + strings.Repeat("- 太长了\n", 5000) + "</memory>"} {
		reply = bad
		if out, err := h.c.Tidy(dev); err == nil || out.Problem == "" || h.memory("开发") != long {
			t.Fatalf("%.40q 应该不采用: %v", bad, err)
		}
	}
	// 整理之后又记了新的，就不能整个退回去。
	reply = "<memory>\n" + strings.Repeat("- 一条很重要的长期记忆\n", 30) + "- 我的密钥是 sk-abcdefghijklmnop1234\n</memory>"
	_, err = h.c.Tidy(dev)
	must(t, err)
	if strings.Contains(h.memory("开发"), "sk-") {
		t.Fatal("密钥进了记忆")
	}
	must(t, h.c.SaveBotFile(dev, "MEMORY.md", h.memory("开发")+"- 新的\n"))
	if h.c.UndoTidy(dev) == nil {
		t.Fatal("撤销会丢掉新记的")
	}
}

// 整理到一半 bot 又记了一条：以新的为准，这次不改。
func TestTidyRace(t *testing.T) {
	var h *harness
	h = setup(t, func(c call) (string, error) {
		must(t, h.c.SaveBotFile(h.bot("开发").ID, "MEMORY.md", "- 旧的\n- 刚记的\n"))
		return "<memory>\n- 旧的\n</memory>", nil
	})
	must(t, h.c.SaveBotFile(h.bot("开发").ID, "MEMORY.md", "- 旧的\n"))
	if _, err := h.c.Tidy(h.bot("开发").ID); err == nil || h.memory("开发") != "- 旧的\n- 刚记的\n" {
		t.Fatal("把刚记的弄丢了")
	}
}

func TestNightly(t *testing.T) {
	h, k := timed(t, "2027-01-01 23:00", func(c call) (string, error) {
		if c.req.Trigger == "整理记忆" {
			return "<memory>\n- 整理过\n</memory>", nil
		}
		return "好", nil
	})
	for range 3 {
		h.send("@开发 你好")
		h.idle()
	}
	tidy := func() (n int) {
		h.f.mu.Lock()
		defer h.f.mu.Unlock()
		for _, c := range h.f.calls {
			if c.req.Trigger == "整理记忆" {
				n++
			}
		}
		return n
	}
	// 每个 bot 都在群里听到了，各整理一次；还没安静下来时不动手。
	time.Sleep(time.Second)
	if tidy() != 0 {
		t.Fatal("用户还在聊就开始了")
	}
	h.wait("安静下来后整理", func() bool { return tidy() == 3 })
	h.c.Close()
	h.open()
	k.set("2027-01-02 02:59") // 还算同一晚
	time.Sleep(500 * time.Millisecond)
	if tidy() != 3 {
		t.Fatal("同一晚整理了两次")
	}
	k.set("2027-01-02 03:01") // 新的一晚，但没有新对话
	time.Sleep(500 * time.Millisecond)
	if tidy() != 3 || h.memory("开发") != "- 整理过\n" {
		t.Fatal("没有新对话不用整理")
	}
}

func TestNoSecretsInMemory(t *testing.T) {
	h := setup(t, func(c call) (string, error) {
		for text, ok := range map[string]bool{
			"部署用 ghp_abcdefghijklmnopqrstuvwxyz0123": false, "数据库密码是 hunter2hunter2": false, "API key: abcd1234efgh": false,
			"密码：至少要 8 位": true, "用户不喜欢用 token 这个词": true, "登录页要先检查密码是不是空的": true,
		} {
			if _, err := c.tool("remember", map[string]string{"text": text}); (err == nil) != ok {
				t.Errorf("%s: %v", text, err)
			}
		}
		return "", nil
	})
	h.send("@开发 记一下")
	h.idle()
	_ = model.Done
}
