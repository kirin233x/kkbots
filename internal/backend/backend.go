// Package backend 定义后端接口。核心逻辑只认这个接口，不区分具体是哪一种。
package backend

import (
	"context"

	"github.com/kirin233x/kkbots/internal/policy"
)

// Request 是一次叫醒要做的事。
type Request struct {
	SessionID    string // 空表示新会话
	Prompt       string
	SystemPrompt string // 人格、记忆、群规则
	Model        string
	Workdir      string
	Env          []string // 完整环境变量
	Binary       string   // 可执行文件，空表示用默认名字
	Auto         bool     // 用后端自带的自动审查；否则由应用全部放行（四类仍要问）
	Trigger      string   // 叫醒它的那句话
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
type Result struct{ Text string }

// Backend 是一种智能体后端。取消 ctx 表示停止。
type Backend interface {
	Run(ctx context.Context, req Request, obs Observer) (Result, error)
}
