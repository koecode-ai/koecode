// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/fakekit"
)

// prompt starts the turn of a session/prompt; the turn answers it when it
// ends.
func (a *agent) prompt(req *jsonrpc.Request) {
	var p struct {
		SessionID string            `json:"sessionId"`
		Prompt    []json.RawMessage `json:"prompt"`
	}
	_ = json.Unmarshal(req.Params, &p)
	a.mu.Lock()
	s := a.sessions[p.SessionID]
	if s == nil {
		a.mu.Unlock()
		_ = req.Fail(codeResourceNotFound, "Resource not found: session "+p.SessionID)
		return
	}
	if s.cancel != nil {
		a.mu.Unlock()
		_ = req.Fail(jsonrpc.CodeInvalidRequest, "a prompt is already running")
		return
	}
	s.cancel = make(chan struct{})
	first := ""
	for _, b := range p.Prompt {
		var block struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		_ = json.Unmarshal(b, &block)
		if block.Type == "text" && first == "" {
			first = block.Text
		}
		// The conversation keeps every block the user sent, as an agent
		// replays it on session/load.
		u, _ := json.Marshal(map[string]any{"sessionUpdate": "user_message_chunk", "content": b})
		s.History = append(s.History, u)
	}
	turn := a.pick(first)
	a.save(s)
	a.mu.Unlock()
	go a.play(req, s, turn)
}

// pick is the turn the prompt plays: the first not played whose When the
// text holds, or an echo; a.mu is held.
func (a *agent) pick(text string) script.Turn {
	for i, t := range a.sc.Turns {
		if !a.played[i] && strings.Contains(text, t.When) {
			a.played[i] = true
			return t
		}
	}
	return script.Turn{Steps: []script.Step{{Text: "echo: " + text}}}
}

// play runs the turn's steps and answers the prompt.
func (a *agent) play(req *jsonrpc.Request, s *session, t script.Turn) {
	cancelled := false
	for _, st := range t.Steps {
		if a.isCancelled(s) {
			cancelled = true
			break
		}
		if a.step(s, st) {
			cancelled = true
			break
		}
	}
	a.mu.Lock()
	if !cancelled {
		select {
		case <-s.cancel:
			cancelled = true
		default:
		}
	}
	s.cancel = nil
	a.save(s)
	a.mu.Unlock()
	reason := t.StopReason
	switch {
	case cancelled:
		reason = "cancelled"
	case reason == "":
		reason = "end_turn"
	}
	select {
	case <-a.conn.Done():
		// Stdin ended: nobody is left to answer.
		return
	default:
	}
	result := map[string]any{"stopReason": reason}
	raw, _ := json.Marshal(result)
	a.log(script.Received{Reply: &script.Reply{ID: req.ID, Method: req.Method, Result: raw}})
	_ = req.Reply(result)
	if t.ExitAfter != nil {
		os.Exit(*t.ExitAfter)
	}
	if len(t.After) == 0 {
		return
	}
	select {
	case <-a.after:
	case <-a.conn.Done():
		return
	}
	for _, st := range t.After {
		a.step(s, st)
	}
}

func (a *agent) isCancelled(s *session) bool {
	a.mu.Lock()
	c := s.cancel
	a.mu.Unlock()
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// step plays one step; it tells whether the turn was cancelled while it
// waited for it.
func (a *agent) step(s *session, st script.Step) bool {
	switch {
	case st.Text != "":
		u := map[string]any{"sessionUpdate": "agent_message_chunk", "content": textBlock(st.Text)}
		if st.MessageID != "" {
			u["messageId"] = st.MessageID
		}
		a.update(s, u)
	case st.Thought != "":
		a.update(s, map[string]any{"sessionUpdate": "agent_thought_chunk", "content": textBlock(st.Thought)})
	case st.Plan != nil:
		a.update(s, map[string]any{"sessionUpdate": "plan", "entries": st.Plan})
	case st.ToolCall != nil:
		a.update(s, a.toolCall(s, *st.ToolCall, false))
	case st.ToolUpdate != nil:
		a.update(s, a.toolCall(s, *st.ToolUpdate, true))
	case st.Update != nil:
		a.update(s, json.RawMessage(a.expandJSON(s, st.Update)))
	case st.Stdout != "":
		_, _ = a.out.Write([]byte(st.Stdout + "\n"))
	case st.Stderr != "":
		fmt.Fprintln(os.Stderr, st.Stderr)
	case st.Request != nil:
		return a.request(s, *st.Request)
	case st.MCP != nil:
		a.mcp(s, *st.MCP)
	case st.WaitCancel:
		a.mu.Lock()
		c := s.cancel
		a.mu.Unlock()
		select {
		case <-c:
		case <-a.conn.Done():
		}
		return true
	case st.Sleep != "":
		d, _ := time.ParseDuration(st.Sleep)
		a.mu.Lock()
		c := s.cancel
		a.mu.Unlock()
		select {
		case <-time.After(d):
		case <-c:
			return true
		}
	case st.Exit != nil:
		os.Exit(*st.Exit)
	case st.CloseStdout:
		a.out.mu.Lock()
		_ = os.Stdout.Close()
		a.out.mu.Unlock()
		<-a.conn.Done()
		return true
	}
	return false
}

func textBlock(text string) map[string]any {
	return map[string]any{"type": "text", "text": text}
}

// update sends a session/update and keeps it in the conversation.
func (a *agent) update(s *session, u any) {
	b, err := json.Marshal(u)
	if err != nil {
		return
	}
	a.mu.Lock()
	s.History = append(s.History, b)
	a.mu.Unlock()
	_ = a.conn.Notify("session/update", map[string]any{"sessionId": s.ID, "update": json.RawMessage(b)})
}

// toolCall is the tool_call (or tool_call_update) of tc.
func (a *agent) toolCall(s *session, tc script.ToolCall, update bool) map[string]any {
	x := func(v string) string { return a.expand(s, v) }
	u := map[string]any{"sessionUpdate": "tool_call", "toolCallId": tc.ID}
	if update {
		u["sessionUpdate"] = "tool_call_update"
	} else {
		u["title"], u["kind"], u["status"] = tc.ID, "other", "pending"
	}
	if tc.Title != "" {
		u["title"] = x(tc.Title)
	}
	if tc.Kind != "" {
		u["kind"] = tc.Kind
	}
	if tc.Status != "" {
		u["status"] = tc.Status
	}
	if len(tc.Paths) > 0 {
		var locs []any
		for _, p := range tc.Paths {
			locs = append(locs, map[string]any{"path": x(p)})
		}
		u["locations"] = locs
	}
	if tc.RawInput != nil {
		u["rawInput"] = json.RawMessage(a.expandJSON(s, tc.RawInput))
	}
	if tc.RawOutput != nil {
		u["rawOutput"] = json.RawMessage(a.expandJSON(s, tc.RawOutput))
	}
	var content []any
	if tc.Text != "" {
		content = append(content, map[string]any{"type": "content", "content": textBlock(x(tc.Text))})
	}
	if d := tc.Diff; d != nil {
		diff := map[string]any{"type": "diff", "path": x(d.Path), "newText": d.NewText}
		if d.OldText != nil {
			diff["oldText"] = *d.OldText
		}
		content = append(content, diff)
	}
	if content != nil {
		u["content"] = content
	}
	return u
}

// request sends a request to the client, waits for its answer and logs it.
// It tells whether the answer was a permission's "cancelled" outcome,
// which a client gives only to a turn it cancels (never true when the
// script ignores the cancel).
func (a *agent) request(s *session, r script.Request) bool {
	if r.NoWait {
		r.NoWait = false
		go a.request(s, r)
		return false
	}
	params := map[string]any{}
	if r.Params != nil {
		if err := json.Unmarshal(a.expandJSON(s, r.Params), &params); err != nil {
			fmt.Fprintln(os.Stderr, "fakeacp: request params:", err)
		}
	}
	if _, ok := params["sessionId"]; !ok {
		params["sessionId"] = s.ID
	}
	sent, _ := json.Marshal(params)
	var result json.RawMessage
	err := a.conn.Call(context.Background(), r.Method, json.RawMessage(sent), &result)
	got := &script.AnswerGot{Method: r.Method, Params: sent}
	var rpcErr *jsonrpc.Error
	switch {
	case errors.As(err, &rpcErr):
		got.Error = &script.Error{Code: rpcErr.Code, Message: rpcErr.Message, Data: rpcErr.Data}
	case err != nil:
		got.Error = &script.Error{Message: err.Error()}
	default:
		got.Result = result
	}
	a.log(script.Received{Answer: got})
	var res struct {
		TerminalID string `json:"terminalId"`
		Outcome    struct {
			Outcome string `json:"outcome"`
		} `json:"outcome"`
	}
	_ = json.Unmarshal(got.Result, &res)
	if r.Method == "terminal/create" && res.TerminalID != "" {
		a.mu.Lock()
		s.terminal = res.TerminalID
		a.mu.Unlock()
	}
	return r.Method == "session/request_permission" && res.Outcome.Outcome == "cancelled" && !a.sc.IgnoreCancel
}

// mcp runs an MCP step with a server of the session's mcpServers.
func (a *agent) mcp(s *session, m script.MCP) {
	record := func(r fakekit.MCPResult) {
		a.log(script.Received{MCP: &script.MCPExchange{SessionID: s.ID, Method: r.Method, Tool: r.Tool, Result: r.Result, Error: r.Error, Failure: r.Failure}})
	}
	name := m.Server
	if name == "" {
		name = "koecode"
	}
	a.mu.Lock()
	servers := s.mcpServers
	a.mu.Unlock()
	var srv *fakekit.MCPServer
	for _, raw := range servers {
		var def struct {
			Name    string   `json:"name"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			Env     []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"env"`
		}
		if json.Unmarshal(raw, &def) != nil || def.Name != name || def.Command == "" {
			continue
		}
		srv = &fakekit.MCPServer{Command: def.Command, Args: def.Args, Env: map[string]string{}}
		for _, e := range def.Env {
			srv.Env[e.Name] = e.Value
		}
		break
	}
	if srv == nil {
		record(fakekit.MCPResult{Method: "start", Failure: "no stdio server " + name + " in mcpServers"})
		return
	}
	calls := make([]fakekit.MCPCall, len(m.Calls))
	for i, c := range m.Calls {
		calls[i] = fakekit.MCPCall{Name: c.Name, Arguments: c.Arguments}
	}
	fakekit.RunMCP("fakeacp", *srv, calls, record)
}

// cwdPath is a path the script writes under the session's folder,
// {{cwd}}/a/b: its slashes are the system's separator once expanded, as an
// agent on that system writes them.
var cwdPath = regexp.MustCompile(`\{\{cwd\}\}[^"\s]*`)

// expand replaces {{cwd}}, {{session}} and {{terminal}} in v.
func (a *agent) expand(s *session, v string) string {
	return a.expandWith(s, v, func(v string) string { return v })
}

// expandJSON is expand on the strings of raw JSON.
func (a *agent) expandJSON(s *session, raw json.RawMessage) []byte {
	return []byte(a.expandWith(s, string(raw), func(v string) string {
		q, _ := json.Marshal(v)
		return string(q[1 : len(q)-1])
	}))
}

// expandWith is expand with each value written by quote.
func (a *agent) expandWith(s *session, v string, quote func(string) string) string {
	a.mu.Lock()
	cwd, id, term := s.Cwd, s.ID, s.terminal
	a.mu.Unlock()
	v = cwdPath.ReplaceAllStringFunc(v, func(p string) string {
		return quote(cwd + filepath.FromSlash(strings.TrimPrefix(p, "{{cwd}}")))
	})
	return strings.NewReplacer("{{session}}", quote(id), "{{terminal}}", quote(term)).Replace(v)
}
