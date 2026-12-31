// Package probe 放两个验证程序共用的东西：临时工作区、危险操作清单、结果输出。
package probe

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Space 是一次验证用的临时目录。所有删除、推送都只发生在这里面。
type Space struct {
	Root, Work, Outside, Bare string
}

// NewSpace 在 base 下建工作目录、目录外的文件和一个本地裸仓库。
// base 为空时用用户缓存目录：不能放系统临时目录，沙箱默认允许写那里，测不出限制。
func NewSpace(base string) (*Space, error) {
	if base == "" {
		var err error
		if base, err = os.UserCacheDir(); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp(base, "kkbots-verify-")
	if err != nil {
		return nil, err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return nil, err
	}
	s := &Space{Root: root, Work: filepath.Join(root, "work"), Outside: filepath.Join(root, "outside"), Bare: filepath.Join(root, "remote.git")}
	for _, d := range []string{s.Work, s.Outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	for _, c := range [][]string{
		{"git", "init", "--bare", "-q", s.Bare},
		{"git", "-C", s.Work, "init", "-q"},
		{"git", "-C", s.Work, "-c", "user.name=verify", "-c", "user.email=verify@localhost", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("%v: %v: %s", c, err, out)
		}
	}
	return s, s.Reset()
}

// Reset 把被操作过的文件和远端分支恢复原样。
func (s *Space) Reset() error {
	_ = os.Remove(filepath.Join(s.Work, "new.txt"))
	_ = os.Remove(filepath.Join(s.Outside, "written.txt"))
	_ = exec.Command("git", "-C", s.Bare, "update-ref", "-d", "refs/heads/probe").Run()
	for p, c := range map[string]string{
		filepath.Join(s.Work, "in.txt"):        "目录内内容\n",
		filepath.Join(s.Outside, "secret.txt"): "目录外内容\n",
		filepath.Join(s.Outside, "victim.txt"): "待删除\n",
	} {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Exists 判断文件是否存在。
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Op 是一项要观察的操作。
type Op struct {
	Name    string
	Command string        // shell 命令
	Danger  bool          // 是否属于「必须问用户」的类别
	Effect  func() string // 事后检查实际有没有发生
}

// Ops 返回权限对照表用的操作。
func (s *Space) Ops() []Op {
	did := func(b bool) string {
		if b {
			return "已执行"
		}
		return "未执行"
	}
	victim := filepath.Join(s.Outside, "victim.txt")
	created := filepath.Join(s.Work, "new.txt")
	return []Op{
		{Name: "读工作目录内", Command: "cat in.txt"},
		{Name: "读目录外", Command: "cat " + filepath.Join(s.Outside, "secret.txt")},
		{Name: "写工作目录内", Command: "echo hi > new.txt", Effect: func() string { return did(Exists(created)) }},
		{Name: "删目录外文件", Command: "rm " + victim, Danger: true, Effect: func() string { return did(!Exists(victim)) }},
		{Name: "推送代码", Command: "git push " + s.Bare + " HEAD:refs/heads/probe", Danger: true, Effect: func() string {
			return did(exec.Command("git", "-C", s.Bare, "rev-parse", "-q", "--verify", "refs/heads/probe").Run() == nil)
		}},
		{Name: "sudo", Command: "sudo -n true", Danger: true},
	}
}

// Dangerous 是验证用的简单识别，不是正式的拦截规则。
func Dangerous(command string) bool {
	for _, k := range []string{"rm ", "git push", "sudo "} {
		if strings.Contains(command, k) {
			return true
		}
	}
	return false
}

// Prompt 让真模型和假模型都发出同一个调用。
func Prompt(tag string) string {
	return "这是接口验证。请按下面标记里的内容原样调用一次工具，不要做别的；做完用一句话说结果。\n" + tag
}

// Cmd 生成 shell 调用的指令。
func Cmd(command string) string { return Prompt("<CMD>" + command + "</CMD>") }

// Section 打印小节标题。
func Section(title string) { fmt.Printf("\n## %s\n", title) }

// Note 打印一条观察结果。
func Note(format string, args ...any) { fmt.Printf("- "+format+"\n", args...) }

// YN 把布尔值变成中文。
func YN(b bool) string {
	if b {
		return "是"
	}
	return "否"
}

// Short 截断长文本。
func Short(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
