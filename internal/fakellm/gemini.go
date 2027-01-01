package fakellm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Gemini 接口，Antigravity 用。约定和 Messages 那边一样，另外 <FAIL> 让接口报错。

type geminiRequest struct {
	Contents []struct {
		Role  string `json:"role"`
		Parts []struct {
			Text string `json:"text"`
			Call any    `json:"functionCall"`
			Done *struct {
				Response json.RawMessage `json:"response"`
			} `json:"functionResponse"`
		} `json:"parts"`
	} `json:"contents"`
	Tools []any `json:"tools"`
}

func (s *Server) gemini(w http.ResponseWriter, body []byte) {
	var req geminiRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.requests = append(s.requests, string(body))
	s.mu.Unlock()
	part := req.decide()
	if part == nil {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":401,"message":"假的报错","status":"UNAUTHENTICATED"}}`))
		return
	}
	b, _ := json.Marshal(map[string]any{
		"candidates":    []any{map[string]any{"index": 0, "finishReason": "STOP", "content": map[string]any{"role": "model", "parts": []any{part}}}},
		"usageMetadata": map[string]any{"promptTokenCount": 10, "candidatesTokenCount": 10, "totalTokenCount": 20}})
	w.Header().Set("content-type", "text/event-stream")
	fmt.Fprintf(w, "data: %s\n\n", b)
}

func (r *geminiRequest) decide() map[string]any {
	text := func(t string) map[string]any { return map[string]any{"text": t} }
	call := func(name string, args any) map[string]any {
		return map[string]any{"functionCall": map[string]any{"name": name, "args": args}}
	}
	if len(r.Tools) == 0 { // 起标题之类的旁路调用
		return text("测试")
	}
	for i := len(r.Contents) - 1; i >= 0; i-- {
		c := r.Contents[i]
		for j := len(c.Parts) - 1; j >= 0; j-- {
			p := c.Parts[j]
			if p.Done != nil { // Antigravity 发回来时角色写的是 model
				return text("工具结果: " + string(p.Done.Response))
			}
			if c.Role == "model" {
				return text("收到")
			}
			if strings.Contains(p.Text, "<FAIL>") {
				return nil
			}
			if g := sayRe.FindStringSubmatch(p.Text); g != nil {
				return text(g[1])
			}
			if g := toolRe.FindStringSubmatch(p.Text); g != nil {
				var args any
				_ = json.Unmarshal([]byte(g[2]), &args)
				return call(g[1], args)
			}
			if g := cmdRe.FindStringSubmatch(p.Text); g != nil {
				return call("run_command", map[string]any{"CommandLine": g[1], "WaitMsBeforeAsync": 10000, "toolSummary": "验证用命令"})
			}
		}
	}
	return text("收到")
}
