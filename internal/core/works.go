package core

// 成果：bot 发到聊天里的文件，和它在项目里新做出来、能直接看的东西（网页、图片、文档、表格）。

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

const (
	worksMax = 200
	textMax  = 1 << 20
)

// Work 是一件成果。
type Work struct {
	ID     string    `json:"id"` // f:附件 或 t:任务:路径
	Name   string    `json:"name"`
	Kind   string    `json:"kind"`           // page、image、pdf、doc、table、text、other
	Where  string    `json:"where"`          // 项目里的路径，附件没有
	Size   int64     `json:"size,omitempty"` // 字节
	BotID  string    `json:"botId"`
	ChatID string    `json:"chatId"`
	MsgID  string    `json:"msgId,omitempty"`
	Seq    int64     `json:"seq,omitempty"`
	At     time.Time `json:"at"`
}

var workKinds = map[string]string{
	".html": "page", ".htm": "page", ".svg": "image", ".png": "image", ".jpg": "image", ".jpeg": "image", ".gif": "image", ".webp": "image", ".bmp": "image",
	".pdf": "pdf", ".md": "doc", ".markdown": "doc", ".csv": "table", ".tsv": "table", ".docx": "other", ".xlsx": "other", ".pptx": "other",
}

func kindOf(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if k := workKinds[ext]; k != "" {
		return k
	}
	if slices.Contains(strings.Fields(".txt .log .json .yaml .yml .toml .xml .js .ts .tsx .jsx .css .go .py .rb .rs .java .kt .swift .c .h .cpp .sh .sql .vue .ini .conf"), ext) {
		return "text"
	}
	return "other"
}

// showable 说项目里的这个文件算不算成果：能直接看，又不是写代码的副产品。
func showable(p string) bool {
	k := workKinds[strings.ToLower(path.Ext(p))]
	if k == "" {
		return false
	}
	base := strings.ToLower(path.Base(p))
	return !(k == "doc" && slices.Contains([]string{"readme.md", "changelog.md", "agents.md", "claude.md"}, base)) && !hiddenPath(p) && !strings.Contains("/"+p, "/node_modules/")
}

func hiddenPath(p string) bool {
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(p), "/"), func(s string) bool { return strings.HasPrefix(s, ".") })
}

// Works 列出成果，新的在前。给 bot 就是它做的，给会话就是这个会话里的。
func (c *Core) Works(botID, chatID string) ([]Work, error) {
	msgs, err := c.st.Files(chatID, botID, worksMax)
	if err != nil {
		return nil, err
	}
	out := []Work{}
	for _, m := range msgs {
		if m.Sender == model.UserID {
			continue
		}
		for _, f := range m.Files {
			k := kindOf(f.Name)
			if strings.HasPrefix(f.Type, "image/") {
				k = "image"
			}
			out = append(out, Work{ID: "f:" + f.ID, Name: f.Name, Kind: k, Size: f.Size, BotID: m.Sender, ChatID: m.ChatID, MsgID: m.ID, Seq: m.Seq, At: m.Created})
		}
	}
	seen := map[string]bool{}
	c.mu.Lock()
	var tasks []*model.Task
	for _, t := range c.tasks {
		if !t.Dropped && (botID == "" || t.Assignee == botID) && (chatID == "" || t.ChatID == chatID) {
			cp := *t
			tasks = append(tasks, &cp)
		}
	}
	c.mu.Unlock()
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].Updated.After(tasks[j].Updated) })
	for _, t := range tasks {
		for _, x := range t.Changes {
			for _, f := range x.Files {
				at := filepath.Join(x.Dir, filepath.FromSlash(f.Path))
				if f.Status != "A" || !showable(f.Path) || seen[at] {
					continue
				}
				seen[at] = true
				if _, err := c.made(t.ID, f.Path); err != nil {
					continue // 后来删了或者改名了
				}
				out = append(out, Work{ID: "t:" + t.ID + ":" + f.Path, Name: path.Base(f.Path), Kind: kindOf(f.Path), Where: f.Path, BotID: t.Assignee, ChatID: t.ChatID, At: t.Updated})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out[:min(len(out), worksMax)], nil
}

// made 找到任务做出来的一个文件现在在哪。只认这个任务改过的，还没合进来的看副本里的。
func (c *Core) made(taskID, p string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	gone := errors.New("这个文件不在了")
	t := c.tasks[taskID]
	if t == nil {
		return "", gone
	}
	for _, x := range t.Changes {
		if !slices.ContainsFunc(x.Files, func(f model.File) bool { return f.Path == p && f.Status != "D" }) {
			continue
		}
		dir := x.Dir
		if t.Copy != nil {
			dir = t.Copy.Path
		}
		at, err := Inside(dir, p)
		if err != nil {
			return "", err
		}
		return at, nil
	}
	return "", gone
}

// Inside 算出 dir 里的一个文件，不许跑到外面去，不给看隐藏文件和密钥。
func Inside(dir, p string) (string, error) {
	bad := errors.New("这个文件不能看")
	p = filepath.FromSlash(path.Clean("/" + p))
	if hiddenPath(strings.TrimPrefix(p, string(filepath.Separator))) || policy.Secret(p) {
		return "", bad
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", errors.New("这个文件不在了")
	}
	at, err := filepath.EvalSymlinks(filepath.Join(root, p))
	if err != nil {
		return "", errors.New("这个文件不在了")
	}
	if r, err := filepath.Rel(root, at); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || hiddenPath(r) || policy.Secret(at) {
		return "", bad
	}
	if st, err := os.Stat(at); err != nil || !st.Mode().IsRegular() {
		return "", bad
	}
	return at, nil
}

// Seen 是预览要用的东西。
type Seen struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
	Text string `json:"text,omitempty"` // 文字类的内容
	Cut  bool   `json:"cut,omitempty"`  // 太长，只给了开头
	Path string `json:"-"`
	Root string `json:"-"` // 网页引用的图片、样式从这里找；附件只有自己一个文件
	Rel  string `json:"-"`
}

// OpenWork 打开一件成果。
func (c *Core) OpenWork(id string) (Seen, error) {
	var s Seen
	kind, rest, _ := strings.Cut(id, ":")
	switch kind {
	case "f":
		f, at, err := c.Attachment(rest)
		if err != nil {
			return s, err
		}
		s = Seen{Name: f.Name, Kind: kindOf(f.Name), Path: at, Root: filepath.Dir(at), Rel: f.Name}
		if strings.HasPrefix(f.Type, "image/") {
			s.Kind = "image"
		}
	case "t":
		task, p, _ := strings.Cut(rest, ":")
		at, err := c.made(task, p)
		if err != nil {
			return s, err
		}
		s = Seen{Name: path.Base(p), Kind: kindOf(p), Path: at, Root: strings.TrimSuffix(at, string(filepath.Separator)+filepath.FromSlash(p)), Rel: p}
	default:
		return s, errors.New("没有这个文件")
	}
	st, err := os.Stat(s.Path)
	if err != nil {
		return s, errors.New("这个文件不在了")
	}
	s.Size = st.Size()
	if s.Kind == "doc" || s.Kind == "table" || s.Kind == "text" {
		b := make([]byte, textMax)
		f, err := os.Open(s.Path)
		if err != nil {
			return s, err
		}
		defer f.Close()
		n, _ := f.Read(b)
		s.Text, s.Cut = strings.ToValidUTF8(string(b[:n]), "�"), s.Size > int64(n)
	}
	return s, nil
}
