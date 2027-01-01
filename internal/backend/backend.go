// Package backend 定义后端接口。核心逻辑只认这个接口，不区分具体是哪一种。
package backend

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/kirin233x/kkbots/internal/policy"
)

// Followup 是做的过程中用户补充的话。用户消息和候补的那一轮都落库之后才会送来。
type Followup struct {
	Text   string
	Accept func()
}

// Request 是一次叫醒要做的事。
type Request struct {
	Followups    <-chan Followup
	SessionID    string // 空表示新会话
	Prompt       string
	SystemPrompt string // 人格、记忆、群规则
	Model        string // 空表示后端默认
	Effort       string // 思考强度，空表示默认
	Workdir      string
	Dirs         []string // 工作目录以外也允许写的地方（bot 自己的文件夹）
	Env          []string // 完整环境变量
	Binary       string   // 可执行文件，空表示用默认名字
	Auto         bool     // 用后端自带的自动审查；否则由应用全部放行（四类仍要问）
	ReadOnly     bool     // 只看不改。后端有只读沙箱就用上，没有就靠 Observer 拒绝
	Trigger      string   // 叫醒它的那句话
	Images       []string // 用户这次发来的图片。能直接给模型看的后端就给，路径在 Prompt 里也有
}

// Observer 接收后端干活时发生的事。实现要能并发调用。
type Observer interface {
	Session(id string)
	Delta(text string) // 回复的增量
	Reset()            // 之前的增量作废（中间插了工具调用）
	// Check 在每一次工具调用时调用。
	Check(c policy.Call) policy.Verdict
	// Confirm 问用户要不要放行，阻塞到用户回答或 ctx 结束。note 是用户的附言。
	Confirm(ctx context.Context, c policy.Call, v policy.Verdict) (allow bool, note string)
	Log(line string)
}

// Result 是干完后的最终回复。
type Result struct {
	Text   string
	Tokens Tokens // 这一轮用了多少，后端不报就是零
}

// Info 是给界面看的介绍。
type Info struct {
	Name  string `json:"name"`
	Order int    `json:"-"` // 界面里的先后
	Extra bool   `json:"-"` // 没装就不在界面里提
	Curt  bool   `json:"-"` // 拒绝工具调用时带不了原因，模型会当成用户不同意
}

// Model 是一个可选的模型。应用不认识具体型号，都由后端报上来。
type Model struct {
	ID      string   `json:"id"` // 空表示跟随后端默认
	Name    string   `json:"name"`
	Note    string   `json:"note"`
	Efforts []string `json:"efforts"` // 支持的思考强度，从低到高；空表示不能调
	Effort  string   `json:"effort"`  // 不指定强度时用的档位，不知道就空着
	More    bool     `json:"more"`    // 旧型号，收在「更多」里
}

// Catalog 是后端现在能用的模型。
type Catalog struct {
	Models  []Model `json:"models"`
	Problem string  `json:"problem"` // 能装能跑但还缺什么，例如没登录
}

// Backend 是一种智能体后端。取消 ctx 表示停止。
type Backend interface {
	Info() Info
	// Locate 找可执行文件。configured 是用户在设置里填的路径。
	Locate(configured string) (string, error)
	// Catalog 查可选的模型，不调用模型。只看 req 里的 Workdir、Env、Binary。
	Catalog(ctx context.Context, req Request) (Catalog, error)
	Run(ctx context.Context, req Request, obs Observer) (Result, error)
}

// Image 读出一张图片，给要内嵌内容的后端用。
func Image(path string) (mime, data string, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	return http.DetectContentType(b), base64.StdEncoding.EncodeToString(b), nil
}

// Find 找可执行文件：先看用户填的，再看 PATH，最后看常见位置（~ 开头表示用户目录）。
func Find(title, name, configured string, places ...string) (string, error) {
	if configured != "" {
		p, err := exec.LookPath(configured)
		if err != nil {
			return "", fmt.Errorf("设置里填的 %s 路径用不了：%s", title, configured)
		}
		return p, nil
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	for _, p := range append([]string{"~/.local/bin/" + name, "/opt/homebrew/bin/" + name, "/usr/local/bin/" + name}, places...) {
		if rest, ok := strings.CutPrefix(p, "~/"); ok {
			p = filepath.Join(home, rest)
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("找不到 %s。请先安装，或在设置里填它的完整路径", title)
}
