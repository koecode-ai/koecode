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

// Messages is Anthropic's Messages API, streamed (`POST /v1/messages`,
// with or without `?beta=true`): what Claude Code speaks to the endpoint
// of ANTHROPIC_BASE_URL. `POST /v1/messages/count_tokens` answers a fixed
// count, so the CLI need not estimate.
var Messages Wire = messages{}

type messages struct{}

// messagesBlock is one content block of a message: a text, a tool_use or
// a tool_result.
type messagesBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type messagesMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

// blocks is the message's content as blocks: a plain string is one text
// block.
func (m messagesMessage) blocks() []messagesBlock {
	var s string
	if json.Unmarshal(m.Content, &s) == nil {
		return []messagesBlock{{Type: "text", Text: s}}
	}
	var out []messagesBlock
	_ = json.Unmarshal(m.Content, &out)
	return out
}

// prompt reports whether the message is the user's prompt, a user message
// with no tool_result (the CLI sends a tool's output as a user message
// too, with the reminders it adds as text blocks beside it), and its
// text blocks.
func (m messagesMessage) prompt() (bool, string) {
	user := m.Role == "user"
	var b strings.Builder
	for _, bl := range m.blocks() {
		switch bl.Type {
		case "tool_result":
			user = false
		case "text":
			b.WriteString(bl.Text)
			b.WriteString("\n")
		}
	}
	return user, b.String()
}

func (messages) decode(w http.ResponseWriter, r *http.Request) (request, bool) {
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return request{}, false
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/messages/count_tokens"):
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"input_tokens":1200}`))
		return request{}, false
	case !strings.HasSuffix(r.URL.Path, "/messages"):
		http.NotFound(w, r)
		return request{}, false
	}
	var req struct {
		Messages []messagesMessage `json:"messages"`
		Tools    []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return request{}, false
	}
	var tools []string
	for _, t := range req.Tools {
		tools = append(tools, t.Name)
	}
	// The last message of the conversation: the CLI puts messages of its
	// own after it (role system: the environment, reminders), which are
	// not the conversation's.
	last := messagesMessage{}
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role != "system" {
			last = req.Messages[i]
			break
		}
	}
	user, text := last.prompt()
	var parts []part
	var texts []string
	for _, m := range req.Messages {
		if m.Role == "system" {
			continue
		}
		p, t := partOther, ""
		if prompt, s := m.prompt(); prompt {
			p, t = partPrompt, s
		} else if m.Role == "user" {
			p = partOutput
		}
		parts, texts = append(parts, p), append(texts, t)
	}
	prompt, round := turnOf(parts, texts)
	return request{user: user, text: text, prompt: prompt, round: round, tools: tools, toolsKnown: true, log: func(call int) string {
		kind := last.Role
		if last.Role == "user" && !user {
			kind = "tool_result"
		}
		return fmt.Sprintf("call %d: last %s %.300q tools %d", call, kind, text, len(tools))
	}}, true
}

func (messages) stream(w http.ResponseWriter, _ request, call int, a Answer) {
	startStream(w)
	sendEvent(w, "message_start", map[string]any{"message": map[string]any{
		"id": fmt.Sprintf("msg_scripted_%d", call), "type": "message", "role": "assistant", "model": "scripted",
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 1200, "output_tokens": 1, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0},
	}})
	stop := "end_turn"
	if len(a.Calls) > 0 {
		stop = "tool_use"
		for i, c := range a.Calls {
			args := c.Args
			if args == nil {
				args = map[string]any{}
			}
			b, _ := json.Marshal(args)
			sendEvent(w, "content_block_start", map[string]any{"index": i, "content_block": map[string]any{
				"type": "tool_use", "id": fmt.Sprintf("toolu_scripted_%d_%d", call, i), "name": c.Name, "input": map[string]any{},
			}})
			sendEvent(w, "content_block_delta", map[string]any{"index": i, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(b)}})
			sendEvent(w, "content_block_stop", map[string]any{"index": i})
		}
	} else {
		sendEvent(w, "content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		for _, c := range a.Chunks {
			if a.Pause > 0 {
				time.Sleep(a.Pause)
			}
			if !sendEvent(w, "content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": c}}) {
				return
			}
		}
		sendEvent(w, "content_block_stop", map[string]any{"index": 0})
	}
	sendEvent(w, "message_delta", map[string]any{
		"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil},
		"usage": map[string]any{"output_tokens": 30},
	})
	sendEvent(w, "message_stop", map[string]any{})
}
