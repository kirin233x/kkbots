// Package change 记下目录改动前后的样子，算出改了什么，把改动合进去或者退回来。
//
// 靠 git 实现，但不碰用户仓库的暂存区、分支和提交。不是仓库的目录，版本库放在应用自己的目录里。
package change

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/kirin233x/kkbots/internal/model"
)

// 留底时跳过的东西：依赖和缓存太大，密钥不能到处存。
var (
	heavy   = []string{"node_modules", ".venv", "venv", "__pycache__", ".DS_Store", ".gradle", "Pods", ".cache", "target"}
	secrets = []string{".env", ".env.*", "*.pem", "*.key", "id_rsa", "id_ed25519", ".netrc", ".npmrc", "credentials.json"}
	// 副本里少了就跑不起来的，从原目录带过去。
	needed = []string{"node_modules", ".venv", "venv", "Pods", "vendor"}
)

// Space 是一个能留底的目录。
type Space struct {
	Dir   string // 目录最上层
	git   string // 版本库位置，空表示用目录自己的
	index string // 固定用的暂存文件，空表示每次从仓库的抄一份
}

var locks sync.Map

func (s *Space) lock() func() {
	m, _ := locks.LoadOrStore(s.git+"\x00"+s.Dir, &sync.Mutex{})
	m.(*sync.Mutex).Lock()
	return m.(*sync.Mutex).Unlock
}

func command(ctx context.Context, dir string, extra []string, stdin io.Reader, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{
		"-c", "core.hooksPath=" + os.DevNull, "-c", "core.quotePath=false", "-c", "core.fsmonitor=false", "-c", "gc.auto=0",
		"-c", "core.safecrlf=false", "-c", "advice.addEmbeddedRepo=false", "-c", "commit.gpgSign=false"}, args...)...)
	cmd.Dir, cmd.Stdin = dir, stdin
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(append(cmd.Env, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0",
		"GIT_AUTHOR_NAME=kkbots", "GIT_AUTHOR_EMAIL=kkbots@localhost", "GIT_COMMITTER_NAME=kkbots", "GIT_COMMITTER_EMAIL=kkbots@localhost"), extra...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		msg := strings.TrimSpace(errs.String())
		if len(msg) > 400 {
			msg = msg[:400]
		}
		return out.String(), fmt.Errorf("git %s: %w %s", args[0], err, msg)
	}
	return out.String(), nil
}

func (s *Space) run(ctx context.Context, index string, args ...string) (string, error) {
	var env []string
	if s.git != "" {
		env = append(env, "GIT_DIR="+s.git, "GIT_WORK_TREE="+s.Dir)
	}
	if index != "" {
		env = append(env, "GIT_INDEX_FILE="+index)
	}
	return command(ctx, s.Dir, env, nil, args...)
}

func (s *Space) line(ctx context.Context, index string, args ...string) (string, error) {
	out, err := s.run(ctx, index, args...)
	return strings.TrimSpace(out), err
}

// Repo 返回 dir 所在的仓库，sub 是 dir 在仓库里的相对位置。不是仓库或还没有提交时 ok 为假。
func Repo(ctx context.Context, dir string) (s *Space, sub string, ok bool) {
	out, err := command(ctx, dir, nil, nil, "rev-parse", "--show-toplevel", "--show-prefix", "--verify", "HEAD^{commit}")
	lines := strings.Split(out, "\n")
	if err != nil || len(lines) < 3 || lines[0] == "" {
		return nil, "", false
	}
	return &Space{Dir: filepath.FromSlash(lines[0])}, filepath.FromSlash(strings.TrimSuffix(lines[1], "/")), true
}

// InRepo 只看有没有 .git，不运行程序，用来快速判断。
func InRepo(dir string) bool {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		if filepath.Dir(d) == d {
			return false
		}
	}
}

// Copied 是一份已经建好的副本。
func Copied(dir string) *Space { return &Space{Dir: dir} }

// Key 是一个目录在 store 里的名字。
func Key(dir string) string {
	h := sha256.Sum256([]byte(dir))
	return hex.EncodeToString(h[:8])
}

// Shadow 返回版本库放在 store 里的 Space，任何目录都能用，也不往目录里写东西。
func Shadow(ctx context.Context, store, dir string) (*Space, error) {
	git := filepath.Join(store, Key(dir))
	s := &Space{Dir: dir, git: git, index: filepath.Join(git, "index")}
	defer s.lock()()
	if _, err := os.Stat(filepath.Join(git, "ready")); err == nil {
		return s, nil
	}
	_ = os.RemoveAll(git)
	if err := os.MkdirAll(store, 0o700); err != nil {
		return nil, err
	}
	if _, err := command(ctx, dir, []string{"GIT_DIR=" + git, "GIT_WORK_TREE=" + dir}, nil, "init", "-q"); err != nil {
		return nil, err
	}
	for _, kv := range [][2]string{{"core.autocrlf", "false"}, {"core.worktree", dir}} {
		if _, err := s.run(ctx, "", "config", kv[0], kv[1]); err != nil {
			return nil, err
		}
	}
	_ = os.MkdirAll(filepath.Join(git, "info"), 0o700)
	if err := os.WriteFile(filepath.Join(git, "info", "exclude"), []byte(strings.Join(heavy, "\n")+"\n"), 0o600); err != nil {
		return nil, err
	}
	return s, os.WriteFile(filepath.Join(git, "ready"), []byte(dir), 0o600)
}

// Roots 列出 dir 里要分别留底的目录：它自己，和它下面的仓库（git 不看仓库里的仓库）。
func Roots(dir string) []string {
	out := []string{dir}
	if InRepo(dir) {
		return out
	}
	var walk func(string, int)
	walk = func(d string, depth int) {
		entries, err := os.ReadDir(d)
		if err != nil || depth > 3 {
			return
		}
		for _, e := range entries {
			if !e.IsDir() || e.Name() == ".git" || slices.Contains(heavy, e.Name()) {
				continue
			}
			p := filepath.Join(d, e.Name())
			if _, err := os.Stat(filepath.Join(p, ".git")); err == nil {
				if len(out) < 20 {
					out = append(out, p)
				}
				continue
			}
			walk(p, depth+1)
		}
	}
	walk(dir, 1)
	return out
}

// staged 准备一份暂存文件，里面是目录现在的样子。
func (s *Space) staged(ctx context.Context) (index string, done func(), err error) {
	done = func() {}
	index = s.index
	if index == "" {
		f, err := os.CreateTemp("", "kkbots-index-")
		if err != nil {
			return "", done, err
		}
		f.Close()
		index = f.Name()
		done = func() { _ = os.Remove(index); _ = os.Remove(index + ".lock") }
		// 抄一份现成的，没动过的文件就不用重新读。
		at, err := s.line(ctx, "", "rev-parse", "--path-format=absolute", "--git-path", "index")
		if err != nil {
			done()
			return "", func() {}, err
		}
		if b, err := os.ReadFile(at); err == nil {
			err = os.WriteFile(index, b, 0o600)
			if err != nil {
				done()
				return "", func() {}, err
			}
		} else {
			_ = os.Remove(index)
		}
	} else {
		_ = os.Remove(index + ".lock") // 上次中途退出留下的
	}
	args := []string{"add", "-A", "--ignore-errors", "--", "."}
	for _, p := range secrets {
		args = append(args, ":(exclude,glob)**/"+p)
	}
	// 个别文件读不了时返回 1，其余的照样记下了。
	var exit *exec.ExitError
	if _, err := s.run(ctx, index, args...); err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		done()
		return "", func() {}, err
	}
	return index, done, nil
}

// Snapshot 记下目录现在的样子，返回它的编号。
func (s *Space) Snapshot(ctx context.Context) (string, error) {
	defer s.lock()()
	index, done, err := s.staged(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	return s.line(ctx, index, "write-tree")
}

const listed = 300

// Files 列出从 a 到 b 改了哪些文件。太多时只列前面一部分，more 是没列出来的个数。
func (s *Space) Files(ctx context.Context, a, b string) (files []model.File, more int, err error) {
	if a == b {
		return nil, 0, nil
	}
	out, err := s.run(ctx, "", "diff-tree", "-r", "-z", "-M", "--no-commit-id", "--raw", "--numstat", a, b)
	if err != nil {
		return nil, 0, err
	}
	parts := strings.Split(out, "\x00")
	at := map[string]int{}
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		switch {
		case strings.HasPrefix(p, ":"):
			meta := strings.Fields(p)
			if len(meta) < 5 || i+1 >= len(parts) {
				continue
			}
			f := model.File{Status: meta[4][:1]}
			i++
			f.Path = parts[i]
			if f.Status == "R" || f.Status == "C" {
				i++
				f.Old, f.Path = f.Path, parts[i]
			}
			at[f.Path] = len(files)
			files = append(files, f)
		case strings.Contains(p, "\t"):
			n := strings.SplitN(p, "\t", 3)
			if len(n) < 3 {
				continue
			}
			path := n[2]
			if path == "" && i+2 < len(parts) { // 改名：后面跟着旧名和新名
				path = parts[i+2]
				i += 2
			}
			j, ok := at[path]
			if !ok {
				continue
			}
			files[j].Binary = n[0] == "-"
			files[j].Add, _ = strconv.Atoi(n[0])
			files[j].Del, _ = strconv.Atoi(n[1])
		}
	}
	if len(files) > listed {
		more = len(files) - listed
		files = files[:listed]
	}
	return files, more, nil
}

// Diff 返回一个文件的差异。
func (s *Space) Diff(ctx context.Context, a, b string, f model.File) (string, error) {
	args := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", a, b, "--", ":(top,literal)" + f.Path}
	if f.Old != "" {
		args = append(args, ":(top,literal)"+f.Old)
	}
	out, err := s.run(ctx, "", args...)
	if err != nil {
		return "", err
	}
	// 只留改动本身，去掉 git 的文件头。
	if i := strings.Index(out, "\n@@"); i >= 0 {
		out = out[i+1:]
	} else if !f.Binary {
		out = ""
	}
	const limit = 200 << 10
	if len(out) > limit {
		out = strings.ToValidUTF8(out[:limit], "") + "\n… 太长了，后面的没有显示"
	}
	return out, nil
}

// commit 给一棵树套一个提交，合并时要用。
func (s *Space) commit(ctx context.Context, tree string, parents ...string) (string, error) {
	args := []string{"commit-tree", tree, "-m", "kkbots：开工时的样子"}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	return s.line(ctx, "", args...)
}

// merge 把 from→to 这段改动叠到 onto 上。有冲突时 tree 里带冲突标记。
func (s *Space) merge(ctx context.Context, onto, from, to string) (tree string, conflicts []string, err error) {
	if onto == from || onto == to {
		return to, nil, nil
	}
	if from == to {
		return onto, nil, nil
	}
	base, err := s.commit(ctx, from+"^{tree}")
	if err != nil {
		return "", nil, err
	}
	ours, err := s.commit(ctx, onto+"^{tree}", base)
	if err != nil {
		return "", nil, err
	}
	theirs, err := s.commit(ctx, to+"^{tree}", base)
	if err != nil {
		return "", nil, err
	}
	out, err := s.run(ctx, "", "merge-tree", "--write-tree", "--name-only", "--no-messages", ours, theirs)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1 || len(lines[0]) < 40) {
		return "", nil, err
	}
	for _, l := range lines[1:] {
		if l != "" && !slices.Contains(conflicts, l) {
			conflicts = append(conflicts, l)
		}
	}
	return lines[0], conflicts, nil
}

// Apply 把 from→to 这段改动合进目录现在的样子，目录里别的改动保留。
// 有冲突时什么都不动，返回冲突的文件。同一段改动合两次，第二次不起作用。
func (s *Space) Apply(ctx context.Context, from, to string) (conflicts []string, err error) {
	defer s.lock()()
	index, done, err := s.staged(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	now, err := s.line(ctx, index, "write-tree")
	if err != nil {
		return nil, err
	}
	next, conflicts, err := s.merge(ctx, now, from, to)
	if err != nil || len(conflicts) > 0 || next == now {
		return conflicts, err
	}
	_, err = s.run(ctx, index, "read-tree", "-m", "-u", now, next)
	return nil, err
}

// Layer 是一段还没合进去的改动。
type Layer struct{ From, To string }

// Copy 在 path 建一份独立副本：仓库现在的样子（含没提交的改动），再叠上 layers。
// 叠不上的跳过，used 是叠上的那些的下标。返回副本开工时的编号。
func (s *Space) Copy(ctx context.Context, path string, layers []Layer) (base string, used []int, err error) {
	// 先确认合得回来。git 太旧就别建副本，不然做完了拿不出来。
	if _, err := s.run(ctx, "", "merge-tree", "--write-tree", "HEAD", "HEAD"); err != nil {
		return "", nil, fmt.Errorf("git 版本太旧，要 2.38 以上: %w", err)
	}
	now, err := s.Snapshot(ctx)
	if err != nil {
		return "", nil, err
	}
	tree := now
	for i, l := range layers {
		next, conflicts, err := s.merge(ctx, tree, l.From, l.To)
		if err != nil || len(conflicts) > 0 {
			continue
		}
		tree = next
		used = append(used, i)
	}
	head, err := s.line(ctx, "", "rev-parse", "HEAD")
	if err != nil {
		return "", nil, err
	}
	at := head
	if t, err := s.line(ctx, "", "rev-parse", "HEAD^{tree}"); err != nil || t != tree {
		if at, err = s.commit(ctx, tree, head); err != nil {
			return "", nil, err
		}
	}
	s.Remove(ctx, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", nil, err
	}
	if _, err := s.run(ctx, "", "worktree", "add", "-f", "--detach", path, at); err != nil {
		s.Remove(ctx, path)
		return "", nil, err
	}
	s.carry(ctx, path)
	return tree, used, nil
}

// carry 把 git 不管、但少了跑不起来的东西带进副本。带不过去不算错。
func (s *Space) carry(ctx context.Context, path string) {
	out, err := s.run(ctx, "", "ls-files", "-o", "-i", "--exclude-standard", "--directory", "-z")
	if err != nil {
		return
	}
	for _, p := range strings.Split(out, "\x00") {
		name := filepath.Base(p)
		src, dst := filepath.Join(s.Dir, p), filepath.Join(path, p)
		if p == "" || exists(dst) {
			continue
		}
		if name == ".env" || strings.HasPrefix(name, ".env.") {
			if b, err := os.ReadFile(src); err == nil {
				_ = os.MkdirAll(filepath.Dir(dst), 0o755)
				_ = os.WriteFile(dst, b, 0o600)
			}
			continue
		}
		if !strings.HasSuffix(p, "/") || !slices.Contains(needed, name) {
			continue
		}
		_ = os.MkdirAll(filepath.Dir(dst), 0o755)
		// APFS 能秒级克隆整个目录，不占空间。别的系统退一步：建真目录，里面逐项链接，
		// 这样忽略规则（node_modules/）还认得它，装新依赖也不会写进原目录。
		if runtime.GOOS == "darwin" && exec.CommandContext(ctx, "cp", "-cRp", filepath.Clean(src), filepath.Clean(dst)).Run() == nil {
			continue
		}
		_ = os.RemoveAll(dst)
		_ = os.MkdirAll(dst, 0o755)
		entries, _ := os.ReadDir(src)
		for _, e := range entries {
			_ = os.Symlink(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()))
		}
	}
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// Rebase 把副本挪到仓库现在的样子上，冲突的地方留下标记，等人来改。返回新的开工编号。
func (s *Space) Rebase(ctx context.Context, path, from string) (base string, err error) {
	now, err := s.Snapshot(ctx)
	if err != nil {
		return "", err
	}
	w := Copied(path)
	defer w.lock()()
	index, done, err := w.staged(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	mine, err := w.line(ctx, index, "write-tree")
	if err != nil {
		return "", err
	}
	next, _, err := s.merge(ctx, now, from, mine)
	if err != nil {
		return "", err
	}
	if _, err := w.run(ctx, index, "read-tree", "-m", "-u", mine, next); err != nil {
		return "", err
	}
	head, err := s.line(ctx, "", "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	at, err := s.commit(ctx, now, head)
	if err != nil {
		return "", err
	}
	if _, err := w.run(ctx, "", "update-ref", "--no-deref", "HEAD", at); err != nil {
		return "", err
	}
	_, err = w.run(ctx, "", "reset", "-q")
	return now, err
}

// Remove 删掉一份副本。不存在也不算错。
func (s *Space) Remove(ctx context.Context, path string) {
	_, _ = s.run(ctx, "", "worktree", "remove", "-f", "-f", path)
	_ = os.RemoveAll(path)
	_, _ = s.run(ctx, "", "worktree", "prune")
}

// Keep 让仓库自己的清理不要删掉这些编号。name 一样的会被换掉。
func (s *Space) Keep(ctx context.Context, name string, ids ...string) error {
	for i, id := range ids {
		if _, err := s.run(ctx, "", "update-ref", fmt.Sprintf("refs/kkbots/%s/%d", name, i), id); err != nil {
			return err
		}
	}
	return nil
}

// Drop 撤掉 Keep。
func (s *Space) Drop(ctx context.Context, name string) {
	out, _ := s.run(ctx, "", "for-each-ref", "--format=%(refname)", "refs/kkbots/"+name+"/")
	for _, r := range strings.Fields(out) {
		_, _ = s.run(ctx, "", "update-ref", "-d", r)
	}
}
