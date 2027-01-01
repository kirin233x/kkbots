package core

// 附件：用户发给 bot 的图片和文件，bot 发回来的成品。

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/kirin233x/kkbots/internal/model"
	"github.com/kirin233x/kkbots/internal/policy"
)

const (
	fileMax  = 30 << 20
	filesMax = 10
)

// savedFile 记一个附件属于哪个会话。没发出去的没有会话，隔天清掉。
type savedFile struct {
	model.Attachment
	ChatID string `json:"chatId"`
}

// 放在 shared 里：每个 bot 都能读，都不能改。
func (c *Core) filesDir() string { return filepath.Join(c.opt.DataDir, "shared", "files") }

func (c *Core) filePath(f model.Attachment) string { return filepath.Join(c.filesDir(), f.ID, f.Name) }

func cleanName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if r := []rune(name); len(r) > 100 {
		ext := filepath.Ext(name)
		name = string(r[:90]) + clipExt(ext)
	}
	if name == "" {
		name = "文件"
	}
	return name
}

func clipExt(ext string) string {
	if len(ext) > 10 {
		return ""
	}
	return ext
}

// typeOf 按内容认类型，不信文件名。
func typeOf(name string, head []byte) string {
	t := http.DetectContentType(head)
	if strings.HasPrefix(t, "text/plain") || t == "application/octet-stream" || strings.HasPrefix(t, "application/zip") {
		if byName := mime.TypeByExtension(filepath.Ext(name)); byName != "" && !strings.HasPrefix(byName, "image/") {
			t = byName
		}
	}
	t, _, _ = strings.Cut(t, ";")
	return t
}

// AddFile 存下一个还没发出去的附件。
func (c *Core) AddFile(name string, r io.Reader) (model.Attachment, error) {
	f := model.Attachment{ID: newID("f"), Name: cleanName(name)}
	dir := filepath.Join(c.filesDir(), f.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return f, err
	}
	fail := func(err error) (model.Attachment, error) {
		_ = os.RemoveAll(dir)
		return model.Attachment{}, err
	}
	out, err := os.OpenFile(filepath.Join(dir, f.Name), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return fail(err)
	}
	defer out.Close()
	n, err := io.Copy(out, io.LimitReader(r, fileMax+1))
	if err != nil {
		return fail(err)
	}
	if n > fileMax {
		return fail(fmt.Errorf("「%s」超过 %d MB", f.Name, fileMax>>20))
	}
	if n == 0 {
		return fail(fmt.Errorf("「%s」是空的", f.Name))
	}
	head := make([]byte, 512)
	k, _ := out.ReadAt(head, 0)
	f.Size, f.Type = n, typeOf(f.Name, head[:k])
	c.mu.Lock()
	defer c.mu.Unlock()
	c.files[f.ID] = &savedFile{Attachment: f}
	return f, nil
}

// take 把附件记到会话上。需要持有锁。
func (c *Core) take(b *batch, chat string, ids []string) ([]model.Attachment, error) {
	if len(ids) > filesMax {
		return nil, fmt.Errorf("一次最多发 %d 个文件", filesMax)
	}
	var out []model.Attachment
	for _, id := range ids {
		f := c.files[id]
		if f == nil || f.ChatID != "" && f.ChatID != chat {
			return nil, errors.New("有附件已经不在了，重新添加一下")
		}
		out = append(out, f.Attachment)
	}
	for _, f := range out {
		c.files[f.ID].ChatID = chat
		b.put("file", f.ID, c.files[f.ID])
	}
	return out, nil
}

// Attachment 返回附件和它的位置。
func (c *Core) Attachment(id string) (model.Attachment, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f := c.files[id]
	if f == nil {
		return model.Attachment{}, "", errors.New("这个附件不在了")
	}
	return f.Attachment, c.filePath(f.Attachment), nil
}

func (c *Core) dropFiles(b *batch, chat string) {
	for id, f := range c.files {
		if f.ChatID != chat {
			continue
		}
		delete(c.files, id)
		b.del("file", id)
		dir := filepath.Join(c.filesDir(), id)
		b.after = append(b.after, func() { _ = os.RemoveAll(dir) })
	}
}

// sweepFiles 清掉没发出去的。
func (c *Core) sweepFiles() {
	entries, _ := os.ReadDir(c.filesDir())
	for _, e := range entries {
		c.mu.Lock()
		known := c.files[e.Name()] != nil
		c.mu.Unlock()
		if st, err := e.Info(); err == nil && !known && time.Since(st.ModTime()) > 24*time.Hour {
			_ = os.RemoveAll(filepath.Join(c.filesDir(), e.Name()))
		}
	}
}

func size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// listFiles 告诉 bot 附件在哪，它自己用读文件的工具看。
func (c *Core) listFiles(files []model.Attachment) string {
	var b strings.Builder
	for _, f := range files {
		fmt.Fprintf(&b, "\n  附件「%s」（%s，%s）：%s", f.Name, f.Type, size(f.Size), c.filePath(f))
	}
	return b.String()
}

// images 是能直接递给模型看的图片。
func (c *Core) images(files []model.Attachment) []string {
	var out []string
	for _, f := range files {
		if slices.Contains([]string{"image/png", "image/jpeg", "image/gif", "image/webp"}, f.Type) && f.Size <= 4<<20 {
			out = append(out, c.filePath(f))
		}
	}
	return out
}

// share 让 bot 把做好的文件发给用户。
func (c *Core) share(token, path, text string) (string, error) {
	c.mu.Lock()
	var a *active
	for _, x := range c.active {
		if token != "" && x.token == token {
			a = x
		}
	}
	if a == nil {
		c.mu.Unlock()
		return "", errors.New("令牌无效，或者这一轮已经结束")
	}
	env := policy.Env{Workdir: a.dir, DataDir: c.opt.DataDir, BotDir: c.botDir(a.botID), Home: homeOf(c.opt.BaseEnv)}
	dir := a.dir
	c.mu.Unlock()
	if strings.TrimSpace(path) == "" {
		return "", errors.New("path 不能为空")
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		path = filepath.Join(env.Home, rest)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	if v := policy.Check(policy.Call{Tool: "Read", Path: path}, env); v.Action != policy.Allow {
		return "", errors.New(v.Reason)
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("找不到 %s", path)
	}
	if !st.Mode().IsRegular() {
		return "", errors.New("只能发单个文件，文件夹先打包")
	}
	in, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer in.Close()
	f, err := c.AddFile(filepath.Base(path), in)
	if err != nil {
		return "", err
	}
	return "已经发给用户：" + f.Name, c.do(func(b *batch) error {
		if c.active[a.runID] != a || c.chats[a.chatID] == nil {
			return errors.New("这一轮已经结束")
		}
		files, err := c.take(b, a.chatID, []string{f.ID})
		if err != nil {
			return err
		}
		m := c.message(a.chatID, a.botID, model.Text, strings.TrimSpace(text))
		m.Files, m.RunID, m.TaskID = files, a.runID, a.taskID
		b.add = append(b.add, m)
		return nil
	})
}
