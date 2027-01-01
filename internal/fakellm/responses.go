package fakellm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// OpenAI Responses 接口，Codex 用。约定和 Messages 那边一样，另外支持 <PATCH>…</PATCH> 发一次 apply_patch。

type item struct {
	Type    string          `json:"type"`
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
	Output  json.RawMessage `json:"output"`
	Tools   json.RawMessage `json:"tools"`
}

type responsesRequest struct {
	Model string `json:"model"`
	Input []item `json:"input"`
	code  bool   // 代码模式：工具要写在一段 JS 里调
	Tools []struct {
		Type string `json:"type"`
		Name string `json:"name"`
	} `json:"tools"`
}

func (s *Server) responses(w http.ResponseWriter, body []byte) {
	var req responsesRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.requests = append(s.requests, string(body))
	s.seq++
	id := s.seq
	s.mu.Unlock()

	w.Header().Set("content-type", "text/event-stream")
	event := func(name string, data map[string]any) {
		data["type"] = name
		b, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	rid := fmt.Sprintf("resp_fake_%d", id)
	event("response.created", map[string]any{"response": map[string]any{"id": rid}})
	out := req.decide(id)
	say := func(text string) {
		mid := fmt.Sprintf("msg_fake_%d", id)
		msg := func(t string) map[string]any {
			content := []any{}
			if t != "" {
				content = append(content, map[string]any{"type": "output_text", "text": t, "annotations": []any{}})
			}
			return map[string]any{"type": "message", "role": "assistant", "id": mid, "content": content}
		}
		event("response.output_item.added", map[string]any{"output_index": 0, "item": msg("")})
		event("response.output_text.delta", map[string]any{"output_index": 0, "content_index": 0, "item_id": mid, "delta": text})
		event("response.output_item.done", map[string]any{"output_index": 0, "item": msg(text)})
	}
	if text, ok := out["text"].(string); ok {
		say(text)
	} else {
		at := 0
		if before, _ := out["before"].(string); before != "" {
			say(before)
			at = 1
		}
		delete(out, "before")
		event("response.output_item.done", map[string]any{"output_index": at, "item": out})
	}
	event("response.completed", map[string]any{"response": map[string]any{"id": rid, "usage": map[string]any{
		"input_tokens": 10, "output_tokens": 10, "total_tokens": 20}}})
}

func (r *responsesRequest) tool(names ...string) (string, bool) {
	for _, want := range names {
		for _, t := range r.Tools {
			if t.Name == want {
				return want, true
			}
		}
	}
	return names[0], false
}

func (r *responsesRequest) decide(id int) map[string]any {
	call := fmt.Sprintf("call_fake_%d", id)
	function := func(name string, args any) map[string]any {
		b, _ := json.Marshal(args)
		return map[string]any{"type": "function_call", "id": "fc_" + call, "call_id": call, "name": name, "arguments": string(b)}
	}
	for _, it := range r.Input {
		r.code = r.code || it.Type == "additional_tools" && strings.Contains(string(it.Tools), "tools.exec_command")
	}
	script := func(tool string, arg any) map[string]any {
		b, _ := json.Marshal(arg)
		return map[string]any{"type": "custom_tool_call", "id": "ctc_" + call, "call_id": call, "namespace": "functions", "name": "exec",
			"input": "const r = await tools." + tool + "(" + string(b) + ");\ntext(r);"}
	}
	again := false
	for i := len(r.Input) - 1; i >= 0; i-- {
		it := r.Input[i]
		switch {
		case it.Type == "function_call_output" || it.Type == "custom_tool_call_output":
			var text string
			if json.Unmarshal(it.Output, &text) != nil {
				var parts []string
				for _, b := range blocks(it.Output) {
					parts = append(parts, b.Text)
				}
				text = strings.Join(parts, " ")
			}
			if again = again || strings.Contains(text, reminder); again {
				continue
			}
			return map[string]any{"text": "工具结果: " + text}
		case it.Role == "assistant" || it.Type == "function_call" || it.Type == "custom_tool_call":
			if again {
				continue
			}
			return map[string]any{"text": "收到"}
		case it.Role != "user":
			continue
		}
		bs := blocks(it.Content)
		for j := len(bs) - 1; j >= 0; j-- {
			if g := patchRe.FindStringSubmatch(bs[j].Text); g != nil {
				if r.code {
					return withWord(script("apply_patch", g[1]), again)
				}
				return withWord(map[string]any{"type": "custom_tool_call", "id": "ctc_" + call, "call_id": call, "name": "apply_patch", "input": g[1]}, again)
			}
			if say, ok := aside(bs[j].Text); ok {
				return map[string]any{"text": say}
			}
			if g := sayRe.FindStringSubmatch(bs[j].Text); g != nil {
				return map[string]any{"text": g[1]}
			}
			if g := toolRe.FindStringSubmatch(bs[j].Text); g != nil {
				var args any
				_ = json.Unmarshal([]byte(g[2]), &args)
				if r.code {
					return withWord(script(g[1], args), again)
				}
				return withWord(function(g[1], args), again)
			}
			if g := cmdRe.FindStringSubmatch(bs[j].Text); g != nil {
				if r.code {
					return withWord(script("exec_command", map[string]any{"cmd": g[1], "yield_time_ms": 30000}), again)
				}
				name, _ := r.tool("exec_command", "shell_command", "shell")
				switch name {
				case "exec_command":
					return withWord(function(name, map[string]any{"cmd": g[1], "yield_time_ms": 30000}), again)
				case "shell":
					return withWord(function(name, map[string]any{"command": []string{"bash", "-lc", g[1]}}), again)
				}
				return withWord(function(name, map[string]any{"command": g[1]}), again)
			}
		}
	}
	return map[string]any{"text": "收到"}
}
