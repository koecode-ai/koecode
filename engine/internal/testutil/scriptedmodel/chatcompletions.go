// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package scriptedmodel

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// ChatCompletions is OpenAI's chat completions, streamed (`POST
// /v1/chat/completions`): what OpenCode's openai-compatible provider
// speaks.
var ChatCompletions Wire = chatCompletions{}

type chatCompletions struct{}

type chatMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

func (c chatMessage) text() string {
	var s string
	if json.Unmarshal(c.Content, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(c.Content, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

func (chatCompletions) decode(w http.ResponseWriter, r *http.Request) (request, bool) {
	if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
		http.NotFound(w, r)
		return request{}, false
	}
	var req struct {
		Messages []chatMessage `json:"messages"`
		Tools    []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return request{}, false
	}
	var tools []string
	for _, t := range req.Tools {
		tools = append(tools, t.Function.Name)
	}
	last := chatMessage{}
	if n := len(req.Messages); n > 0 {
		last = req.Messages[n-1]
	}
	text := last.text()
	parts, texts := make([]part, len(req.Messages)), make([]string, len(req.Messages))
	for i, m := range req.Messages {
		switch m.Role {
		case "user":
			parts[i], texts[i] = partPrompt, m.text()
		case "tool":
			parts[i] = partOutput
		}
	}
	prompt, round := turnOf(parts, texts)
	return request{user: last.Role == "user", text: text, prompt: prompt, round: round, tools: tools, toolsKnown: true, log: func(call int) string {
		return fmt.Sprintf("call %d: last %s %.300q tools %v", call, last.Role, text, tools)
	}}, true
}

func (c chatCompletions) stream(w http.ResponseWriter, _ request, call int, a Answer) {
	startStream(w)
	sendData(w, chunk(call, map[string]any{"role": "assistant", "content": ""}, ""))
	reason := "stop"
	if len(a.Calls) > 0 {
		reason = "tool_calls"
		for i, tc := range a.Calls {
			b, _ := json.Marshal(tc.Args)
			sendData(w, chunk(call, map[string]any{"tool_calls": []any{map[string]any{
				"index": i, "id": fmt.Sprintf("call_%d_%d", call, i), "type": "function",
				"function": map[string]any{"name": tc.Name, "arguments": string(b)},
			}}}, ""))
		}
	} else {
		for _, ch := range a.Chunks {
			if a.Pause > 0 {
				time.Sleep(a.Pause)
			}
			if !sendData(w, chunk(call, map[string]any{"content": ch}, "")) {
				return
			}
		}
	}
	sendData(w, chunk(call, map[string]any{}, reason))
	sendData(w, map[string]any{
		"id": fmt.Sprintf("chatcmpl-%d", call), "object": "chat.completion.chunk", "model": "scripted",
		"choices": []any{}, "usage": map[string]any{"prompt_tokens": 1200, "completion_tokens": 30, "total_tokens": 1230},
	})
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	w.(http.Flusher).Flush()
}

func chunk(call int, delta map[string]any, finish string) map[string]any {
	choice := map[string]any{"index": 0, "delta": delta}
	if finish != "" {
		choice["finish_reason"] = finish
	}
	return map[string]any{
		"id": fmt.Sprintf("chatcmpl-%d", call), "object": "chat.completion.chunk",
		"created": time.Now().Unix(), "model": "scripted", "choices": []any{choice},
	}
}

// sendData sends one `data:` line of the stream.
func sendData(w http.ResponseWriter, v any) bool {
	b, _ := json.Marshal(v)
	if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
		return false
	}
	w.(http.Flusher).Flush()
	return true
}
