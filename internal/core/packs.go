package core

// bot 包：人格、技能、定时和（可选的）记忆装在一个 zip 里。
// 导入导出、自带的模板、bot 提议的新 bot，用的都是它。

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kirin233x/kkbots/internal/model"
)

const (
	packKind   = "kkbots-bot"
	packMax    = 20 << 20 // 整个包展开后
	packFile   = 2 << 20  // 单个文件
	packFiles  = 300
	packSkills = 50
)

//go:embed templates
var builtin embed.FS

// packInfo 是包里的 bot.json。
type packInfo struct {
	Kind     string          `json:"kind"`
	Version  int             `json:"version"`
	Name     string          `json:"name"`
	Avatar   string          `json:"avatar"`
	Color    string          `json:"color"`
	Intro    string          `json:"intro"`
	Backend  string          `json:"backend,omitempty"`
	Model    string          `json:"model,omitempty"`
	Effort   string          `json:"effort,omitempty"`
	Routines []model.Routine `json:"routines,omitempty"`
}

type pack struct {
	packInfo
	soul, memory string
	skills       map[string]map[string][]byte // 技能名 → 文件 → 内容
	dropped      int                          // 去掉了几行像密钥的
}

// clean 去掉像密钥的行。包是要给别人的，也可能是别人给的。
func (p *pack) clean(text string) string {
	lines := strings.Split(text, "\n")
	kept := slices.DeleteFunc(lines, func(l string) bool {
		if secret.MatchString(l) {
			p.dropped++
			return true
		}
		return false
	})
	return strings.Join(kept, "\n")
}

// readPack 从一个目录树里读出包。来路不明，样样都要检查。
func readPack(root fs.FS) (*pack, error) {
	p := &pack{skills: map[string]map[string][]byte{}}
	total, count := 0, 0
	read := func(name string) ([]byte, error) {
		f, err := root.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, packFile+1))
		if err != nil {
			return nil, err
		}
		if total, count = total+len(b), count+1; len(b) > packFile || total > packMax || count > packFiles {
			return nil, errors.New("包太大了")
		}
		return b, nil
	}
	b, err := read("bot.json")
	if err != nil || json.Unmarshal(b, &p.packInfo) != nil || p.Kind != packKind {
		return nil, errors.New("这不是 kkbots 导出的 bot")
	}
	if p.Version > 1 {
		return nil, errors.New("这个包是更新的版本导出的，先升级应用")
	}
	p.Name, p.Intro = clip(strings.TrimSpace(p.Name), 20), clip(strings.TrimSpace(p.Intro), 200)
	if !strings.HasPrefix(p.Avatar, "shape:") && utf8.RuneCountInString(p.Avatar) > 4 {
		p.Avatar = ""
	}
	if len(p.Color) > 20 {
		p.Color = ""
	}
	for name, to := range map[string]*string{"SOUL.md": &p.soul, "MEMORY.md": &p.memory} {
		b, err := read(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		*to = p.clean(clip(string(b), 40000))
	}
	err = fs.WalkDir(root, "skills", func(name string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && name == "skills" {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		parts := strings.SplitN(name, "/", 3)
		if len(parts) < 3 || !d.Type().IsRegular() || strings.HasPrefix(path.Base(name), ".") {
			return nil
		}
		if _, err := (&Core{}).skillDir("", parts[1]); err != nil {
			return fmt.Errorf("技能「%s」的名字不能用", clip(parts[1], 40))
		}
		b, err := read(name)
		if err != nil {
			return err
		}
		if utf8.Valid(b) {
			b = []byte(p.clean(string(b)))
		}
		if p.skills[parts[1]] == nil {
			p.skills[parts[1]] = map[string][]byte{}
		}
		p.skills[parts[1]][parts[2]] = b
		return nil
	})
	if err != nil {
		return nil, err
	}
	for name, files := range p.skills {
		if files["SKILL.md"] == nil {
			delete(p.skills, name)
		}
	}
	if len(p.skills) > packSkills {
		return nil, errors.New("技能太多了")
	}
	p.Routines = p.Routines[:min(len(p.Routines), 20)]
	return p, nil
}

func openPack(data []byte) (*pack, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("这不是 kkbots 导出的 bot")
	}
	return readPack(z)
}

func (p *pack) skillNames() []string {
	out := []string{}
	for name := range p.skills {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ExportBot 把 bot 打成一个包。记忆里可能有私事，要用户选了才带。
func (c *Core) ExportBot(id string, memory bool) (name string, data []byte, dropped int, err error) {
	c.mu.Lock()
	bot := c.bots[id]
	if bot == nil {
		c.mu.Unlock()
		return "", nil, 0, errors.New("这个 bot 不存在了")
	}
	p := &pack{packInfo: packInfo{Kind: packKind, Version: 1, Name: bot.Name, Avatar: bot.Avatar, Color: bot.Color, Intro: bot.Intro,
		Backend: bot.Backend, Model: bot.Model, Effort: bot.Effort}}
	for _, r := range c.routines {
		if r.BotID == id {
			p.Routines = append(p.Routines, model.Routine{Title: p.clean(r.Title), Detail: p.clean(r.Detail), Time: r.Time, Days: r.Days, Date: r.Date, Every: r.Every, Created: r.Created})
		}
	}
	c.mu.Unlock()
	slices.SortFunc(p.Routines, func(a, b model.Routine) int { return a.Created.Compare(b.Created) })
	for i := range p.Routines {
		p.Routines[i].Created = time.Time{}
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	total := 0
	put := func(name string, b []byte) error {
		if total += len(b); total > packMax {
			return errors.New("技能文件夹太大了，导不出来")
		}
		w, err := z.Create(name)
		if err == nil {
			_, err = w.Write(b)
		}
		return err
	}
	info, err := json.MarshalIndent(p.packInfo, "", "  ")
	if err != nil {
		return "", nil, 0, err
	}
	dir := c.botDir(id)
	err = errors.Join(put("bot.json", info), put("SOUL.md", []byte(p.clean(readFile(filepath.Join(dir, "SOUL.md"))))))
	if memory && err == nil {
		err = put("MEMORY.md", []byte(p.clean(readFile(filepath.Join(dir, "MEMORY.md")))))
	}
	skills := filepath.Join(dir, "skills")
	if err == nil {
		err = filepath.WalkDir(skills, func(at string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".") {
				return nil
			}
			if st, err := d.Info(); err != nil || st.Size() > packFile {
				return nil
			}
			b, err := os.ReadFile(at)
			if err != nil {
				return err
			}
			if utf8.Valid(b) {
				b = []byte(p.clean(string(b)))
			}
			rel, _ := filepath.Rel(dir, at)
			return put(filepath.ToSlash(rel), b)
		})
	}
	if err = errors.Join(err, z.Close()); err != nil {
		return "", nil, 0, err
	}
	return cleanName(bot.Name + ".kkbot"), out.Bytes(), p.dropped, nil
}

// Preview 是导入前给用户看的。
type Preview struct {
	Key      string   `json:"key,omitempty"` // 自带模板的编号
	Name     string   `json:"name"`
	Avatar   string   `json:"avatar"`
	Color    string   `json:"color"`
	Intro    string   `json:"intro"`
	Backend  string   `json:"backend"`
	Model    string   `json:"model"`
	Effort   string   `json:"effort"`
	Soul     string   `json:"soul"`
	Memory   int      `json:"memory"` // 记忆有几条
	Skills   []Skill  `json:"skills"`
	Routines []string `json:"routines"`
	Dropped  int      `json:"dropped"`
}

func (c *Core) describe(p *pack) Preview {
	out := Preview{Name: p.Name, Avatar: p.Avatar, Color: p.Color, Intro: p.Intro, Backend: p.Backend, Model: p.Model, Effort: p.Effort,
		Soul: p.soul, Skills: []Skill{}, Routines: []string{}, Dropped: p.dropped}
	if c.opt.Backends[out.Backend] == nil {
		out.Backend, out.Model, out.Effort = "", "", ""
	}
	for _, l := range strings.Split(p.memory, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "- ") {
			out.Memory++
		}
	}
	for _, name := range p.skillNames() {
		out.Skills = append(out.Skills, Skill{Name: name, Summary: summary(string(p.skills[name]["SKILL.md"]))})
	}
	for _, r := range p.Routines {
		out.Routines = append(out.Routines, whenText(&r)+"："+r.Title)
	}
	return out
}

// InspectPack 看一个包里有什么，不导入。
func (c *Core) InspectPack(data []byte) (Preview, error) {
	p, err := openPack(data)
	if err != nil {
		return Preview{}, err
	}
	return c.describe(p), nil
}

func template(key string) (*pack, error) {
	if key == "" || strings.ContainsAny(key, `/\.`) {
		return nil, errors.New("没有这个模板")
	}
	sub, err := fs.Sub(builtin, "templates/"+key)
	if err != nil {
		return nil, err
	}
	return readPack(sub)
}

// Templates 是自带的模板。
func (c *Core) Templates() ([]Preview, error) {
	entries, err := builtin.ReadDir("templates")
	if err != nil {
		return nil, err
	}
	out := []Preview{}
	for _, e := range entries {
		p, err := template(e.Name())
		if err != nil {
			return nil, fmt.Errorf("模板 %s: %w", e.Name(), err)
		}
		v := c.describe(p)
		v.Key = e.Name()
		out = append(out, v)
	}
	return out, nil
}

// CreateFrom 照着一个包新建 bot。in 里是用户在界面上定下来的名字、样子、后端和目录。
// 自带的定时都先关着，要用户自己打开。
func (c *Core) createFrom(in BotInput, p *pack, memory bool) (string, error) {
	soul := p.soul
	if first, rest, ok := strings.Cut(soul, "\n"); ok && strings.HasPrefix(first, "# ") {
		soul = "# " + strings.TrimSpace(in.Name) + "\n" + rest
	}
	id, err := c.CreateBot(in, soul)
	if err != nil {
		return "", err
	}
	dir := c.botDir(id)
	for name, files := range p.skills {
		root := filepath.Join(dir, "skills", name)
		for file, b := range files {
			at := filepath.Join(root, filepath.FromSlash(path.Clean("/"+file)))
			if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
				return id, err
			}
			if err := os.WriteFile(at, b, 0o600); err != nil {
				return id, err
			}
		}
	}
	if memory && strings.TrimSpace(p.memory) != "" {
		if err := writeFile(c.memoryPath(id), p.memory); err != nil {
			return id, err
		}
	}
	return id, c.do(func(b *batch) error {
		for _, r := range p.Routines {
			r.ID, r.ChatID, r.BotID, r.On = newID("s"), "dm-"+id, id, false
			r.Created, r.Next, r.Last, r.LastTask = time.Now(), time.Time{}, time.Time{}, ""
			if c.checkRoutine(&r) != nil { // 只做一次的多半已经过期了
				continue
			}
			c.routines[r.ID] = &r
			b.put("routine", r.ID, &r)
		}
		return nil
	})
}

// ImportBot 导入一个包。
func (c *Core) ImportBot(data []byte, in BotInput, memory bool) (string, error) {
	p, err := openPack(data)
	if err != nil {
		return "", err
	}
	return c.createFrom(in, p, memory)
}

// CreateFromTemplate 用自带模板新建。
func (c *Core) CreateFromTemplate(key string, in BotInput) (string, error) {
	p, err := template(key)
	if err != nil {
		return "", err
	}
	return c.createFrom(in, p, false)
}

// proposeBot 让 bot 提议新建一个成员，用户点头才建。
func (c *Core) proposeBot(b *batch, run *model.Run, chat *model.Chat, bot *model.Bot, in toolArgs) (string, error) {
	draft := BotInput{Name: in.Name, Intro: strings.TrimSpace(in.Intro), Backend: bot.Backend, Model: bot.Model, Effort: bot.Effort, Workdir: bot.Workdir}
	if err := c.checkBot("", &draft); err != nil {
		return "", err
	}
	soul := strings.TrimSpace(in.Soul)
	if soul == "" || draft.Intro == "" {
		return "", errors.New("intro 和 soul 都要写：它负责什么、怎么做事、绝不做什么")
	}
	m := c.message(chat.ID, bot.ID, model.NewBot, "")
	m.RunID, m.RootID = run.ID, run.RootID
	m.Card = &model.Card{Title: draft.Name, Detail: clip(draft.Intro, 200), Soul: clip(soul, 12000)}
	c.addCard(b, m, "decide")
	return "已提议，用户同意后才会新建。建好之前不要给它派活", nil
}

// answerNewBot 照着提议新建，拉进提议时的那个群。需要持有锁。
func (c *Core) answerNewBot(b *batch, card *PendingCard, m model.Message) error {
	in := BotInput{Name: m.Card.Title, Intro: m.Card.Detail}
	if by := c.bots[card.BotID]; by != nil {
		in.Backend, in.Model, in.Effort, in.Workdir = by.Backend, by.Model, by.Effort, by.Workdir
	}
	soul := m.Card.Soul
	if !strings.HasPrefix(soul, "#") {
		soul = "# " + in.Name + "\n\n" + soul
	}
	id, err := c.createBot(b, in, soul)
	if err != nil {
		return err
	}
	chat := c.chats[card.ChatID]
	if chat != nil && chat.Parent != "" {
		chat = c.chats[chat.Parent]
	}
	if chat != nil && chat.Kind == model.Group {
		for _, ch := range append(c.topics(chat.ID), chat) {
			ch.Members = append(slices.Clone(ch.Members), id)
			b.put("chat", ch.ID, ch)
		}
		c.notice(b, card.ChatID, in.Name+" 加入了群聊")
	}
	return nil
}
