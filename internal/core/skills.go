package core

// 技能：一个文件夹加一份 SKILL.md。每个 bot 有自己的，也有大家共用的。

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
)

// Skill 是一个技能。
type Skill struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Path    string `json:"path"`
	Shared  bool   `json:"shared"`
}

const skillMax = 64 << 10

// skillsDir 返回技能放哪。owner 空着表示大家共用的。
func (c *Core) skillsDir(owner string) string {
	if owner == "" {
		return filepath.Join(c.opt.DataDir, "shared", "skills")
	}
	return filepath.Join(c.botDir(owner), "skills")
}

// summary 取出技能什么时候用。没写就用正文第一行。
func summary(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "description:")), `"'`)
		if line != "" && line != "---" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "name:") {
			return clip(line, 120)
		}
	}
	return ""
}

func (c *Core) skills(owner string) []Skill {
	out := []Skill{}
	dir := c.skillsDir(owner)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		path := filepath.Join(dir, e.Name(), "SKILL.md")
		data := readFile(path)
		if data == "" {
			continue
		}
		out = append(out, Skill{Name: e.Name(), Path: path, Shared: owner == "", Summary: summary(data)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// skillDir 检查名字并返回技能的文件夹。名字来自界面和 bot，不能借它跑到别的目录去。
func (c *Core) skillDir(owner, name string) (string, error) {
	switch {
	case name == "":
		return "", errors.New("给技能起个名字")
	case len([]rune(name)) > 40:
		return "", errors.New("技能名太长了，40 个字以内")
	case name != filepath.Base(name) || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\:*?\"<>|\n"):
		return "", errors.New("技能名里不能有斜杠、冒号这类符号，也不能用点开头")
	}
	return filepath.Join(c.skillsDir(owner), name), nil
}

// owned 检查 bot 还在，再返回技能的文件夹。不能在持有锁时调。
func (c *Core) owned(owner, name string) (string, error) {
	if owner != "" && !c.exists(owner) {
		return "", errors.New("这个 bot 不存在了")
	}
	return c.skillDir(owner, name)
}

// SharedSkills 是大家共用的技能。
func (c *Core) SharedSkills() []Skill { return c.skills("") }

// ReadSkill 读一个技能。
func (c *Core) ReadSkill(owner, name string) (string, error) {
	dir, err := c.owned(owner, name)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return "", errors.New("这个技能不在了")
	}
	return string(b), nil
}

// SaveSkill 新建或修改技能。old 是原来的名字，空着表示新建。
func (c *Core) SaveSkill(owner, old, name, text string) error {
	name = strings.TrimSpace(name)
	dir, err := c.owned(owner, name)
	if err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("写一下这个技能怎么做")
	}
	if len(text) > skillMax {
		return errors.New("太长了，64 KB 以内。细节可以放在同一个文件夹的别的文件里")
	}
	_, missing := os.Stat(dir)
	if old != name {
		if missing == nil {
			return errors.New("已经有叫「" + name + "」的技能")
		}
		if old != "" {
			from, err := c.skillDir(owner, old)
			if err != nil {
				return err
			}
			if err := os.Rename(from, dir); err != nil {
				return errors.New("改名失败，这个技能可能已经不在了")
			}
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, "SKILL.md"), text)
}

// DeleteSkill 把技能挪到回收目录。
func (c *Core) DeleteSkill(owner, name string) error {
	dir, err := c.owned(owner, name)
	if err != nil {
		return err
	}
	trash := filepath.Join(c.opt.DataDir, "trash")
	if err := os.MkdirAll(trash, 0o700); err != nil {
		return err
	}
	if err := os.Rename(dir, filepath.Join(trash, "skill-"+name+"-"+time.Now().Format("20060102-150405")+"-"+newID(""))); err != nil {
		return errors.New("这个技能不在了")
	}
	return nil
}

// ShareSkill 把一个 bot 的技能交给大家用。整个文件夹一起挪过去。
func (c *Core) ShareSkill(owner, name string) error {
	if _, err := c.owned(owner, name); err != nil {
		return err
	}
	return c.moveSkill(owner, name)
}

func (c *Core) moveSkill(owner, name string) error {
	from, err := c.skillDir(owner, name)
	if err != nil {
		return err
	}
	to, err := c.skillDir("", name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(from, "SKILL.md")); owner == "" || err != nil {
		return errors.New("没有叫「" + name + "」的技能")
	}
	if _, err := os.Stat(to); err == nil {
		return errors.New("已经有同名的共享技能，先改个名字")
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return os.Rename(from, to)
}

// proposeSkill 让 bot 提议把自己的技能给大家用。
func (c *Core) proposeSkill(b *batch, run *model.Run, chat *model.Chat, bot *model.Bot, name string) (string, error) {
	for _, s := range c.skills(bot.ID) {
		if s.Name == strings.TrimSpace(name) {
			m := c.message(chat.ID, bot.ID, model.ShareSkill, "")
			m.RunID, m.RootID = run.ID, run.RootID
			m.Card = &model.Card{Title: s.Name, Detail: s.Summary}
			if c.wanted(run) {
				if err := c.moveSkill(bot.ID, s.Name); err != nil {
					return "", err
				}
				m.Card.Status = model.CardYes
				b.add = append(b.add, m)
				return "好了，所有成员都能用了", nil
			}
			c.addCard(b, m, "decide")
			return "已提议，用户同意后所有成员都能用", nil
		}
	}
	return "", errors.New("你没有这个技能。先写好 skills/名字/SKILL.md")
}
