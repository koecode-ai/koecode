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

// Responses is OpenAI's Responses API, streamed (`POST /v1/responses`):
// the only one Codex 0.167.2 speaks to a provider.
var Responses Wire = responses{}

type responses struct{}

type inputItem struct {
	Type    string          `json:"type"`
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
	Output  json.RawMessage `json:"output"`
}

func (i inputItem) text() string {
	if i.Type == "function_call_output" {
		var s string
		if json.Unmarshal(i.Output, &s) == nil {
			return s
		}
		return string(i.Output)
	}
	var s string
	if json.Unmarshal(i.Content, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(i.Content, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// responsesTool is a tool of a request: a function, or a namespace of
// functions (Codex's multi_agent_v1, an MCP server's tools).
type responsesTool struct {
	Type  string          `json:"type"`
	Name  string          `json:"name"`
	Tools []responsesTool `json:"tools"`
}

// names are the tool's functions, as namespace.name inside a namespace.
func (t responsesTool) names(ns string) []string {
	if len(t.Tools) > 0 {
		var out []string
		for _, sub := range t.Tools {
			out = append(out, sub.names(t.Name)...)
		}
		return out
	}
	if t.Name == "" {
		return []string{t.Type}
	}
	if ns != "" {
		return []string{ns + "." + t.Name}
	}
	return []string{t.Name}
}

func (responses) decode(w http.ResponseWriter, r *http.Request) (request, bool) {
	if !strings.HasSuffix(r.URL.Path, "/responses") || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return request{}, false
	}
	var req struct {
		Input []inputItem     `json:"input"`
		Tools []responsesTool `json:"tools"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return request{}, false
	}
	last := inputItem{}
	if n := len(req.Input); n > 0 {
		last = req.Input[n-1]
	}
	text := last.text()
	var tools []string
	for _, t := range req.Tools {
		tools = append(tools, t.names("")...)
	}
	parts, texts := make([]part, len(req.Input)), make([]string, len(req.Input))
	for i, it := range req.Input {
		switch {
		case it.Type == "message" && it.Role == "user":
			parts[i], texts[i] = partPrompt, it.text()
		case it.Type == "function_call_output":
			parts[i] = partOutput
		}
	}
	prompt, round := turnOf(parts, texts)
	// A request without the key lists no tools; Codex's list them.
	return request{user: last.Type == "message" && last.Role == "user", text: text, prompt: prompt, round: round, tools: tools, toolsKnown: req.Tools != nil, log: func(call int) string {
		return fmt.Sprintf("call %d: last %s/%s %.300q tools %v", call, last.Type, last.Role, text, tools)
	}}, true
}

func (responses) stream(w http.ResponseWriter, _ request, call int, a Answer) {
	startStream(w)
	sendEvent(w, "response.created", map[string]any{"response": map[string]any{"id": respID(call)}})
	if len(a.Calls) > 0 {
		for i, c := range a.Calls {
			b, _ := json.Marshal(c.Args)
			item := map[string]any{
				"type": "function_call", "id": fmt.Sprintf("fc_%d_%d", call, i), "call_id": fmt.Sprintf("call_%d_%d", call, i),
				"name": c.Name, "arguments": string(b),
			}
			if c.Namespace != "" {
				item["namespace"] = c.Namespace
			}
			sendEvent(w, "response.output_item.done", map[string]any{"output_index": i, "item": item})
		}
	} else {
		id := fmt.Sprintf("msg_%d", call)
		sendEvent(w, "response.output_item.added", map[string]any{"output_index": 0, "item": map[string]any{
			"type": "message", "id": id, "role": "assistant", "content": []any{},
		}})
		for _, c := range a.Chunks {
			if a.Pause > 0 {
				time.Sleep(a.Pause)
			}
			if !sendEvent(w, "response.output_text.delta", map[string]any{"item_id": id, "output_index": 0, "content_index": 0, "delta": c}) {
				return
			}
		}
		sendEvent(w, "response.output_item.done", map[string]any{"output_index": 0, "item": map[string]any{
			"type": "message", "id": id, "role": "assistant",
			"content": []any{map[string]any{"type": "output_text", "text": strings.Join(a.Chunks, "")}},
		}})
	}
	sendEvent(w, "response.completed", map[string]any{"response": map[string]any{
		"id": respID(call),
		"usage": map[string]any{
			"input_tokens": 1200, "input_tokens_details": map[string]any{"cached_tokens": 0},
			"output_tokens": 30, "output_tokens_details": map[string]any{"reasoning_tokens": 0},
			"total_tokens": 1230,
		},
	}})
}

func respID(call int) string { return fmt.Sprintf("resp_%d", call) }

// sendEvent sends one event of type typ.
func sendEvent(w http.ResponseWriter, typ string, v map[string]any) bool {
	v["type"] = typ
	b, _ := json.Marshal(v)
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, b); err != nil {
		return false
	}
	w.(http.Flusher).Flush()
	return true
}
