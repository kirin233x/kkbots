// Package appmcp 是应用挂给 bot 的最小 MCP 服务（Streamable HTTP）。
// 每次启动后端时发一个独立地址，靠地址认出调用者，不信 bot 自报的身份。
package appmcp

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
)

// Server 记录每一次工具调用。
type Server struct {
	base  string
	mu    sync.Mutex
	calls []string
}

// Start 在本机随机端口上启动。
func Start() (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{base: "http://" + l.Addr().String()}
	go func() { _ = http.Serve(l, s) }()
	return s, nil
}

// URL 返回某个调用者专用的地址。
func (s *Server) URL(token string) string { return s.base + "/mcp/" + token }

// Calls 返回「调用者:工具名」列表。
func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	caller := strings.TrimPrefix(r.URL.Path, "/mcp/")
	var req struct {
		ID     any    `json:"id"`
		Method string `json:"method"`
		Params struct {
			ProtocolVersion string `json:"protocolVersion"`
			Name            string `json:"name"`
		} `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.ID == nil { // 通知
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var result any = map[string]any{}
	switch req.Method {
	case "initialize":
		result = map[string]any{
			"protocolVersion": req.Params.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "app", "version": "0"},
		}
	case "tools/list":
		result = map[string]any{"tools": []any{map[string]any{
			"name": "ask_user", "description": "问用户一个问题",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
				"question": map[string]any{"type": "string"}}, "required": []string{"question"}},
		}}}
	case "tools/call":
		s.mu.Lock()
		s.calls = append(s.calls, caller+":"+req.Params.Name)
		s.mu.Unlock()
		result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "应用已收到，调用者=" + caller}}}
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
}
