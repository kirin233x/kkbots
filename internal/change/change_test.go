package change

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kirin233x/kkbots/internal/model"
)

var ctx = context.Background()

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	p := filepath.Join(dir, name)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "（没有）"
	}
	return string(b)
}

func ok[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func repo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "我的 项目")
	_ = os.MkdirAll(dir, 0o755)
	dir, _ = filepath.EvalSymlinks(dir)
	put(t, dir, "a.txt", "1\n2\n3\n4\n5\n6\n7\n8\n")
	put(t, dir, "sub/b.txt", "b\n")
	put(t, dir, ".gitignore", "node_modules/\n.env\nbuild/\n")
	for _, a := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "第一次"}} {
		if _, err := command(ctx, dir, nil, nil, a...); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func names(files []model.File) string {
	var out []string
	for _, f := range files {
		out = append(out, f.Status+" "+f.Path)
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

// 普通目录：留底、看改了什么、退回，期间用户自己的改动要留着。
func TestShadow(t *testing.T) {
	dir, store := t.TempDir(), t.TempDir()
	put(t, dir, "稿子.md", "第一行\n中间\n中间\n中间\n中间\n最后\n")
	put(t, dir, "删我.txt", "x\n")
	put(t, dir, ".env", "KEY=1")
	put(t, dir, "node_modules/x/i.js", "x")
	s := ok[*Space](t)(Shadow(ctx, store, dir))
	a := ok[string](t)(s.Snapshot(ctx))
	put(t, dir, "稿子.md", "第一行改了\n中间\n中间\n中间\n中间\n最后\n")
	put(t, dir, "新/文件.txt", "1\n2\n")
	put(t, dir, ".env", "KEY=2")
	_ = os.Remove(filepath.Join(dir, "删我.txt"))
	s = ok[*Space](t)(Shadow(ctx, store, dir)) // 重启后接着用
	b := ok[string](t)(s.Snapshot(ctx))
	files, more, err := s.Files(ctx, a, b)
	if err != nil || more != 0 || names(files) != "A 新/文件.txt,D 删我.txt,M 稿子.md" {
		t.Fatal(err, names(files))
	}
	for _, f := range files {
		if f.Path == "稿子.md" {
			d := ok[string](t)(s.Diff(ctx, a, b, f))
			if f.Add != 1 || f.Del != 1 || !strings.Contains(d, "-第一行\n+第一行改了") || strings.Contains(d, "index ") {
				t.Fatal(f, d)
			}
		}
	}
	put(t, dir, "稿子.md", "第一行改了\n中间\n中间\n中间\n中间\n最后，我自己改的\n")
	put(t, dir, "我的.txt", "别动\n")
	if c, err := s.Apply(ctx, b, a); err != nil || len(c) > 0 {
		t.Fatal(c, err)
	}
	if get(dir, "稿子.md") != "第一行\n中间\n中间\n中间\n中间\n最后，我自己改的\n" || get(dir, "删我.txt") != "x\n" || get(dir, "新/文件.txt") != "（没有）" || get(dir, "我的.txt") != "别动\n" || get(dir, ".env") != "KEY=2" {
		t.Fatal(get(dir, "稿子.md"), get(dir, "删我.txt"), get(dir, "新/文件.txt"))
	}
	if exists(filepath.Join(dir, ".git")) {
		t.Fatal("往用户目录里写了版本库")
	}
	// 同一处后来又被改过：退不回来，什么都不能动。
	put(t, dir, "稿子.md", "第一行改了\n")
	c := ok[string](t)(s.Snapshot(ctx))
	put(t, dir, "稿子.md", "第一行又改了\n")
	if got, err := s.Apply(ctx, c, a); err != nil || len(got) != 1 || got[0] != "稿子.md" || get(dir, "稿子.md") != "第一行又改了\n" {
		t.Fatal(got, err, get(dir, "稿子.md"))
	}
}

func TestCopyAndApply(t *testing.T) {
	dir := repo(t)
	put(t, dir, "a.txt", "1 没提交的\n2\n3\n4\n5\n6\n7\n8\n")
	put(t, dir, "没入库.txt", "u\n")
	put(t, dir, ".env", "K=1")
	put(t, dir, "node_modules/m/i.js", "m")
	put(t, dir, "build/o", "大")
	if _, err := command(ctx, dir, nil, nil, "add", "没入库.txt"); err != nil {
		t.Fatal(err)
	}
	before, _ := command(ctx, dir, nil, nil, "status", "--porcelain")
	s, sub, found := Repo(ctx, filepath.Join(dir, "sub"))
	if !found || sub != "sub" || s.Dir != dir {
		t.Fatal(found, sub, s)
	}
	path := filepath.Join(t.TempDir(), "copies", "1")
	base, _, err := s.Copy(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(get(path, "a.txt"), "1 没") || get(path, "没入库.txt") != "u\n" || get(path, ".env") != "K=1" || get(path, "node_modules/m/i.js") != "m" || get(path, "build/o") != "（没有）" {
		t.Fatalf("副本和原目录不一样 %q %q %q %q %q", get(path, "a.txt"), get(path, "没入库.txt"), get(path, ".env"), get(path, "node_modules/m/i.js"), get(path, "build/o"))
	}
	if st, _ := command(ctx, path, nil, nil, "status", "--porcelain"); st != "" {
		t.Fatal("副本一开始应该是干净的: " + st)
	}
	put(t, path, "a.txt", "1 没提交的\n2\n3\n4\n5\n6\n7\n8 副本改的\n")
	put(t, path, "sub/c.txt", "c\n")
	// 在副本里提交了也要算。
	_, _ = command(ctx, path, nil, nil, "add", "-A")
	_, _ = command(ctx, path, nil, nil, "commit", "-qm", "bot 提交的")
	after := ok[string](t)(Copied(path).Snapshot(ctx))
	files, _, err := s.Files(ctx, base, after)
	if err != nil || names(files) != "A sub/c.txt,M a.txt" {
		t.Fatal(err, names(files))
	}
	put(t, dir, "a.txt", "1 没提交的又改\n2\n3\n4\n5\n6\n7\n8\n")
	for range 2 { // 合两次和合一次一样，中途退出后重来不会出错
		if c, err := s.Apply(ctx, base, after); err != nil || len(c) > 0 {
			t.Fatal(c, err)
		}
		if get(dir, "a.txt") != "1 没提交的又改\n2\n3\n4\n5\n6\n7\n8 副本改的\n" || get(dir, "sub/c.txt") != "c\n" {
			t.Fatal(get(dir, "a.txt"))
		}
	}
	// 用户的暂存区和提交不变。
	st, _ := command(ctx, dir, nil, nil, "status", "--porcelain")
	if st != before+"?? sub/c.txt\n" {
		t.Fatalf("%q → %q", before, st)
	}
	if err := s.Keep(ctx, "t1", base, after); err != nil {
		t.Fatal(err)
	}
	s.Drop(ctx, "t1")
	s.Remove(ctx, path)
	if refs, _ := command(ctx, dir, nil, nil, "for-each-ref", "refs/kkbots"); refs != "" || exists(path) {
		t.Fatal("没清干净")
	}
	if log, _ := command(ctx, dir, nil, nil, "log", "--oneline", "--all"); strings.Count(log, "\n") != 1 {
		t.Fatal(log)
	}
	if w, _ := command(ctx, dir, nil, nil, "worktree", "list"); strings.Count(w, "\n") != 1 {
		t.Fatal(w)
	}
}

// 第二份副本带上第一份还没验收的改动，自己的差异里不含它。
func TestLayers(t *testing.T) {
	dir := repo(t)
	s, _, _ := Repo(ctx, dir)
	tmp := t.TempDir()
	one, two := filepath.Join(tmp, "1"), filepath.Join(tmp, "2")
	b1, _, _ := s.Copy(ctx, one, nil)
	put(t, one, "new.txt", "一号写的\n")
	a1 := ok[string](t)(Copied(one).Snapshot(ctx))
	b2, used, err := s.Copy(ctx, two, []Layer{{b1, a1}})
	if err != nil || len(used) != 1 || get(two, "new.txt") != "一号写的\n" {
		t.Fatal(err, used, get(two, "new.txt"))
	}
	put(t, two, "test.txt", "二号写的\n")
	a2 := ok[string](t)(Copied(two).Snapshot(ctx))
	if files, _, _ := s.Files(ctx, b2, a2); names(files) != "A test.txt" {
		t.Fatal(names(files))
	}
	// 先通过二号也行，只合它自己的。
	if c, err := s.Apply(ctx, b2, a2); err != nil || len(c) > 0 || get(dir, "new.txt") != "（没有）" || get(dir, "test.txt") != "二号写的\n" {
		t.Fatal(c, err)
	}
	// 二号改了一号新写的文件：一号没通过时合不进去。
	put(t, two, "new.txt", "一号写的\n二号补的\n")
	a2 = ok[string](t)(Copied(two).Snapshot(ctx))
	if c, _ := s.Apply(ctx, b2, a2); len(c) != 1 || get(dir, "new.txt") != "（没有）" {
		t.Fatal(c)
	}
	_, _ = s.Apply(ctx, b1, a1)
	if c, err := s.Apply(ctx, b2, a2); err != nil || len(c) > 0 || get(dir, "new.txt") != "一号写的\n二号补的\n" {
		t.Fatal(c, err, get(dir, "new.txt"))
	}
}

func TestConflictAndRebase(t *testing.T) {
	dir := repo(t)
	s, _, _ := Repo(ctx, dir)
	path := filepath.Join(t.TempDir(), "1")
	base, _, err := s.Copy(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	put(t, path, "a.txt", "副本\n2\n3\n4\n5\n6\n7\n8\n")
	put(t, path, "other.txt", "o\n")
	after := ok[string](t)(Copied(path).Snapshot(ctx))
	put(t, dir, "a.txt", "用户\n2\n3\n4\n5\n6\n7\n8\n")
	if c, err := s.Apply(ctx, base, after); err != nil || len(c) != 1 || c[0] != "a.txt" || exists(filepath.Join(dir, "other.txt")) {
		t.Fatal("有冲突时不能合一半", c, err)
	}
	base = ok[string](t)(s.Rebase(ctx, path, base))
	if got := get(path, "a.txt"); !strings.Contains(got, "<<<<<<<") || !strings.Contains(got, "用户") || !strings.Contains(got, "副本") || get(path, "other.txt") != "o\n" {
		t.Fatal(got)
	}
	put(t, path, "a.txt", "用户和副本\n2\n3\n4\n5\n6\n7\n8\n")
	after = ok[string](t)(Copied(path).Snapshot(ctx))
	if c, err := s.Apply(ctx, base, after); err != nil || len(c) > 0 || !strings.HasPrefix(get(dir, "a.txt"), "用户和副本") || get(dir, "other.txt") != "o\n" {
		t.Fatal(c, err, get(dir, "a.txt"))
	}
}

func TestRoots(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "x/proj/.git/HEAD", "")
	put(t, dir, "x/proj/in/.git/HEAD", "")
	put(t, dir, "node_modules/y/.git/HEAD", "")
	if got := Roots(dir); len(got) != 2 || got[1] != filepath.Join(dir, "x", "proj") {
		t.Fatal(got)
	}
	if got := Roots(filepath.Join(dir, "x", "proj")); len(got) != 1 {
		t.Fatal(got)
	}
	if _, _, ok := Repo(ctx, dir); ok {
		t.Fatal("不是仓库")
	}
}

func TestRenameAndBinary(t *testing.T) {
	dir := repo(t)
	s, _, _ := Repo(ctx, dir)
	a := ok[string](t)(s.Snapshot(ctx))
	_ = os.Rename(filepath.Join(dir, "a.txt"), filepath.Join(dir, "改名 了.txt"))
	put(t, dir, "p.bin", "\x00\x01\x02")
	b := ok[string](t)(s.Snapshot(ctx))
	files, _, _ := s.Files(ctx, a, b)
	if names(files) != "A p.bin,R 改名 了.txt" {
		t.Fatal(names(files))
	}
	for _, f := range files {
		if f.Status == "R" && f.Old != "a.txt" || f.Path == "p.bin" && !f.Binary {
			t.Fatal(f)
		}
	}
}
