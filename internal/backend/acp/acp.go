// Package acp 是 Agent Client Protocol 的客户端一侧：收发请求，把更新和询问交给各后端处理。
package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/backend/proc"
)

// Conn 是和一个后端进程的连接。Call 一次只能有一个。
type Conn struct {
	Name    string // 报错时用的名字
	Ctx     context.Context
	P       *proc.Proc
	Session string
	Update  func(u any)      // session/update 的内容
	Request func(m proc.Msg) // 后端反过来问的
	next    int
}

// Error 是后端返回的错误。
type Error struct {
	Name    string
	Code    int
	Message string
	Data    any
}

// Tokens 读 session/prompt 结果里的用量。不是每家都给。
func Tokens(r proc.Msg) backend.Tokens {
	n := func(k string) int64 { v, _ := proc.Get(r, "usage", k).(float64); return int64(v) }
	return backend.Tokens{In: n("inputTokens") + n("cachedReadTokens") + n("cachedWriteTokens"), Cached: n("cachedReadTokens"), Out: n("outputTokens") + n("thoughtTokens")}
}

func (e *Error) Error() string {
	text := fmt.Sprintf("%s 返回错误: %s（%d）", e.Name, e.Message, e.Code)
	if e.Data != nil {
		b, _ := json.Marshal(e.Data)
		text += " " + string(b)
	}
	return text
}

// Code 取出后端返回的错误码，不是后端返回的错误就是 0。
func Code(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return 0
}

// Call 发一个请求并处理期间的所有消息，直到回复到达。
func (c *Conn) Call(method string, params any) (proc.Msg, error) {
	c.next++
	id := c.next
	if err := c.P.Send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, fmt.Errorf("%s 通信失败: %w %s", c.Name, err, c.P.Stderr())
	}
	// 干活的请求不设时限，由应用的任务超时管。
	var limit <-chan time.Time
	if method != "session/prompt" {
		limit = time.After(90 * time.Second)
	}
	done := c.Ctx.Done()
	for {
		select {
		case <-done:
			done = nil
			if method == "session/prompt" {
				_ = c.P.Send(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": c.Session}})
				limit = time.After(3 * time.Second)
				continue
			}
			return nil, c.Ctx.Err()
		case <-limit:
			if c.Ctx.Err() != nil {
				return nil, c.Ctx.Err()
			}
			return nil, fmt.Errorf("%s 在 %s 上超时", c.Name, method)
		case m, ok := <-c.P.In:
			if !ok {
				return nil, fmt.Errorf("%s 意外退出: %s", c.Name, c.P.Stderr())
			}
			name, _ := m["method"].(string)
			switch {
			case name == "session/update":
				if c.Update != nil {
					c.Update(proc.Get(m, "params", "update"))
				}
			case name != "" && m["id"] != nil:
				if name == "session/request_permission" && c.Request != nil {
					c.Request(m)
				} else {
					_ = c.P.Send(map[string]any{"jsonrpc": "2.0", "id": m["id"], "error": map[string]any{"code": -32601, "message": "unsupported"}})
				}
			case name == "" && fmt.Sprint(m["id"]) == strconv.Itoa(id):
				if e := m["error"]; e != nil {
					code, _ := proc.Get(e, "code").(float64)
					return nil, &Error{Name: c.Name, Code: int(code), Message: proc.Str(e, "message"), Data: proc.Get(e, "data")}
				}
				r, _ := m["result"].(map[string]any)
				return r, nil
			}
		}
	}
}

// Choose 回答一次授权询问。按种类找选项，各家的选项 id 不一样。
func (c *Conn) Choose(m proc.Msg, allow bool) {
	kind, option := "reject_once", "reject-once"
	if allow {
		kind, option = "allow_once", "allow-once"
	}
	list, _ := proc.Get(m, "params", "options").([]any)
	for _, o := range list {
		if proc.Str(o, "kind") == kind {
			option = proc.Str(o, "optionId")
		}
	}
	_ = c.P.Send(map[string]any{"jsonrpc": "2.0", "id": m["id"],
		"result": map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": option}}})
}
