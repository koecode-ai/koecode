// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"encoding/json"
	"strings"

	"koecode.ai/engine/internal/provider"
)

// Qwen Code's dual output (--json-file), past its session_start and
// before its session_end, which the core reads (tuihooks.ReadStream): one
// JSON object per line. The lines the session reads, as 0.29.9 writes them
// (recordings):
//
//   - user: a message to the model, the person's prompt or a turn the CLI
//     opens itself (a background subagent's task-notification), as text,
//     or the results of the model's calls (tool_result);
//   - assistant: a whole message of the model, its text, its calls and
//     its usage;
//   - control_request (can_use_tool): a permission request, named by its
//     request_id, about the call the model named tool_use_id;
//   - control_response: what became of a request, answered in the terminal
//     or from the input file (success, allowed or not), or an answer that
//     came for no open request (error).
//
// A line of a subagent's has parent_tool_use_id; the main thread's has
// null. stream_event lines (the reply's chunks as they stream) are not
// read: the assistant line has the whole message.
const (
	lineUser            = "user"
	lineAssistant       = "assistant"
	lineControlRequest  = "control_request"
	lineControlResponse = "control_response"

	// canUseTool is the subtype of a permission request.
	canUseTool = "can_use_tool"
	// responseSuccess is the subtype of a request's outcome.
	responseSuccess = "success"
	// deferredCall is the model's call of a deferred tool (the MCP
	// servers' tools, the agent tool), whose input names the tool
	// (deferredInput).
	deferredCall = "tool_call"
)

// message is a user or assistant line's message, and whether it is a
// subagent's.
type message struct {
	ParentToolUseID *string `json:"parent_tool_use_id"`
	Message         struct {
		ID      string         `json:"id"`
		Model   string         `json:"model"`
		Content []contentBlock `json:"content"`
		Usage   *lineUsage     `json:"usage"`
	} `json:"message"`
}

type contentBlock struct {
	Type  string          `json:"type"`
	Text  string          `json:"text"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type lineUsage struct {
	Input     int `json:"input_tokens"`
	Output    int `json:"output_tokens"`
	CacheRead int `json:"cache_read_input_tokens"`
}

// deferredInput is tool_call's input: the tool it runs, and its input.
type deferredInput struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// streamCall is a call of the model's, as an assistant line names it.
type streamCall struct {
	ID, Tool string
	Input    json.RawMessage
}

// readMessage reads a user or assistant line; false for one that is not
// the main thread's, or not read.
func readMessage(raw []byte) (message, bool) {
	var m message
	if err := json.Unmarshal(raw, &m); err != nil || m.ParentToolUseID != nil {
		return message{}, false
	}
	return m, true
}

// text is the message's text blocks, joined, and whether it had one (a
// user line of tool results has none).
func (m message) text() (string, bool) {
	var parts []string
	for _, b := range m.Message.Content {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n"), len(parts) > 0
}

// calls are the calls the message makes, each with its tool's own name: a
// deferred tool's call (tool_call) names the tool and its input in its
// input, as the hooks and control_request name them.
func (m message) calls() []streamCall {
	var out []streamCall
	for _, b := range m.Message.Content {
		if b.Type != "tool_use" || b.ID == "" {
			continue
		}
		c := streamCall{ID: b.ID, Tool: b.Name, Input: b.Input}
		if b.Name == deferredCall {
			var d deferredInput
			if json.Unmarshal(b.Input, &d) == nil && d.Name != "" {
				c.Tool, c.Input = d.Name, d.Arguments
			}
		}
		out = append(out, c)
	}
	return out
}

// usage is the message's usage, false when it tells none (all zero: a
// message the cancel cut).
func (m message) usage() (provider.TokenUsage, bool) {
	u := m.Message.Usage
	if u == nil || (u.Input == 0 && u.Output == 0 && u.CacheRead == 0) {
		return provider.TokenUsage{}, false
	}
	return provider.TokenUsage{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, Model: m.Message.Model,
		Unknown: provider.CountCacheWrite}, true
}

// controlRequest is a control_request line.
type controlRequest struct {
	RequestID string `json:"request_id"`
	Request   struct {
		Subtype   string          `json:"subtype"`
		ToolName  string          `json:"tool_name"`
		ToolUseID string          `json:"tool_use_id"`
		Input     json.RawMessage `json:"input"`
	} `json:"request"`
}

// controlResponse is a control_response line.
type controlResponse struct {
	Response struct {
		Subtype   string `json:"subtype"`
		RequestID string `json:"request_id"`
		Response  struct {
			Allowed *bool `json:"allowed"`
		} `json:"response"`
	} `json:"response"`
}
