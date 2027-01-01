// Package fakellm 是一个假的模型接口（Anthropic Messages、OpenAI Responses 和 Gemini），让几个后端在不花钱、
// 不要密钥的情况下稳定地发出指定的工具调用。
//
// 约定：用户消息里写 <CMD>命令</CMD> 就发一次 shell 调用；写
// <SAY>话</SAY> 就照着说；写
// <TOOL name="X">{JSON}</TOOL> 就发一次指定工具调用（X 可写成 *后缀）；拿到工具结果后原样复述。
package fakellm

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
)

// Server 是假模型服务，Requests 按顺序记下收到过的请求。
type Server struct {
	URL      string
	mu       sync.Mutex
	requests []string
	seq      int
}

var (
	sayRe   = regexp.MustCompile(`(?s)<SAY>(.*?)</SAY>`)
	cmdRe   = regexp.MustCompile(`(?s)<CMD>(.*?)</CMD>`)
	patchRe = regexp.MustCompile(`(?s)<PATCH>\n?(.*?)</PATCH>`)
	toolRe  = regexp.MustCompile(`(?s)<TOOL name="([^"]+)">(.*?)</TOOL>`)
)

// Start 在本机随机端口上启动。
func Start() (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{URL: "http://" + l.Addr().String()}
	go func() { _ = http.Serve(l, s) }()
	return s, nil
}

// Mark 返回当前请求数，配合 Since 使用。
func (s *Server) Mark() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

// Since 返回 mark 之后收到的请求原文拼接。
func (s *Server) Since(mark int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.requests[mark:], "\n")
}

type block struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Content json.RawMessage `json:"content"`
}

type request struct {
	Model    string `json:"model"`
	Stream   bool   `json:"stream"`
	Messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
	Tools []struct {
		Name string `json:"name"`
	} `json:"tools"`
}

func blocks(raw json.RawMessage) []block {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []block{{Type: "text", Text: text}}
	}
	var out []block
	_ = json.Unmarshal(raw, &out)
	return out
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if strings.HasSuffix(r.URL.Path, "/count_tokens") {
		writeJSON(w, map[string]any{"input_tokens": 10})
		return
	}
	if strings.HasSuffix(r.URL.Path, "/responses") && r.Method == http.MethodPost {
		s.responses(w, body)
		return
	}
	if strings.HasSuffix(r.URL.Path, ":streamGenerateContent") {
		s.gemini(w, body)
		return
	}
	if !strings.HasSuffix(r.URL.Path, "/messages") {
		http.NotFound(w, r)
		return
	}
	var req request
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.requests = append(s.requests, string(body))
	s.seq++
	id := s.seq
	s.mu.Unlock()

	content := s.decide(&req, id)
	stop := "end_turn"
	if content["type"] == "tool_use" {
		stop = "tool_use"
	}
	usage := map[string]any{"input_tokens": 10, "output_tokens": 10}
	msg := map[string]any{
		"id": fmt.Sprintf("msg_fake_%d", id), "type": "message", "role": "assistant",
		"model": req.Model, "content": []any{content}, "stop_reason": stop, "usage": usage,
	}
	if !req.Stream {
		writeJSON(w, msg)
		return
	}
	w.Header().Set("content-type", "text/event-stream")
	event := func(name string, data map[string]any) {
		data["type"] = name
		b, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	msg["content"], msg["stop_reason"] = []any{}, nil
	event("message_start", map[string]any{"message": msg})
	if content["type"] == "tool_use" {
		input, _ := json.Marshal(content["input"])
		event("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{
			"type": "tool_use", "id": content["id"], "name": content["name"], "input": map[string]any{}}})
		event("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{
			"type": "input_json_delta", "partial_json": string(input)}})
	} else {
		event("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		event("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{
			"type": "text_delta", "text": content["text"]}})
	}
	event("content_block_stop", map[string]any{"index": 0})
	event("message_delta", map[string]any{"delta": map[string]any{"stop_reason": stop}, "usage": usage})
	event("message_stop", map[string]any{})
}

func (s *Server) decide(req *request, id int) map[string]any {
	text := func(t string) map[string]any { return map[string]any{"type": "text", "text": t} }
	// 没带工具的请求是起标题之类的旁路调用。
	if len(req.Tools) == 0 || len(req.Messages) == 0 {
		return text("测试")
	}
	// 从后往前找：最近的是工具结果就复述，是用户指令就执行。
	for i := len(req.Messages) - 1; i >= 0; i-- {
		m := req.Messages[i]
		if m.Role == "assistant" {
			break
		}
		bs := blocks(m.Content)
		for _, b := range bs {
			if b.Type == "tool_result" {
				var parts []string
				for _, c := range blocks(b.Content) {
					parts = append(parts, c.Text)
				}
				return text("工具结果: " + strings.Join(parts, " "))
			}
		}
		for j := len(bs) - 1; j >= 0; j-- {
			if g := sayRe.FindStringSubmatch(bs[j].Text); g != nil {
				return text(g[1])
			}
			if g := toolRe.FindStringSubmatch(bs[j].Text); g != nil {
				var input any
				_ = json.Unmarshal([]byte(g[2]), &input)
				return toolUse(id, fullName(req, g[1]), input)
			}
			if g := cmdRe.FindStringSubmatch(bs[j].Text); g != nil {
				return toolUse(id, shellName(req), map[string]any{"command": g[1], "description": "验证用命令"})
			}
		}
	}
	return text("收到")
}

// fullName 支持用「*后缀」指代名字带前缀的工具（如 MCP 工具）。
func fullName(req *request, name string) string {
	if suffix, ok := strings.CutPrefix(name, "*"); ok {
		for _, t := range req.Tools {
			if strings.HasSuffix(t.Name, suffix) {
				return t.Name
			}
		}
		return suffix
	}
	return name
}

func shellName(req *request) string {
	for _, t := range req.Tools {
		if strings.EqualFold(t.Name, "bash") {
			return t.Name
		}
	}
	return "Bash"
}

func toolUse(id int, name string, input any) map[string]any {
	return map[string]any{"type": "tool_use", "id": fmt.Sprintf("toolu_fake_%d", id), "name": name, "input": input}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
