// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package hooktest holds what the tests of tuihooks and of the providers
// built on it share to drive a hook route: a server, hook bodies posted as
// an agent posts them, a sink that records what the route accepted and a
// host that records what it was asked.
package hooktest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"sync"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// StartServer is a hook server closed with the test.
func StartServer(t *testing.T) *tuihooks.HookServer {
	t.Helper()
	s, err := tuihooks.StartHookServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// Post posts body (bytes as they are, anything else as JSON) to url and
// returns the answer's status and body.
func Post(t *testing.T, url string, body any) (int, []byte) {
	t.Helper()
	var data []byte
	switch b := body.(type) {
	case []byte:
		data = b
	default:
		var err error
		if data, err = json.Marshal(b); err != nil {
			t.Fatal(err)
		}
	}
	resp, err := http.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

// Parse is the hook of body, as the hook server reads it.
func Parse(t *testing.T, body string) tuihooks.HookEvent {
	t.Helper()
	ev, err := tuihooks.ParseHookEvent([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// Hook is the body of hook name of conversation session in /tmp, with the
// extra fields given as name, value pairs.
func Hook(name, session string, extra ...string) map[string]any {
	m := map[string]any{"hook_event_name": name, "session_id": session, "cwd": "/tmp"}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i]] = extra[i+1]
	}
	return m
}

// Recorder is a route's sink that keeps the hooks it accepted.
type Recorder struct {
	mu     sync.Mutex
	events []tuihooks.HookEvent
}

// Sink is the route's tuihooks.HookSink.
func (r *Recorder) Sink(ev tuihooks.HookEvent) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
}

// Events are the hooks accepted so far, in order.
func (r *Recorder) Events() []tuihooks.HookEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

// Names are the hooks accepted so far as «name:session_id».
func (r *Recorder) Names() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, ev := range r.events {
		out = append(out, ev.HookEventName+":"+ev.SessionID)
	}
	return out
}

// Host is a provider.Host that answers prompts with Voice, Lang and Extra,
// denies every tool with Deny as the reason when it is set, and records
// what it was asked.
type Host struct {
	Voice bool
	Lang  string
	Extra string
	Deny  string

	mu       sync.Mutex
	prompts  []string
	tools    []provider.ToolRequest
	sessions []string
}

// PromptSubmitted implements provider.Host.
func (h *Host) PromptSubmitted(sessionID, text string) provider.PromptContext {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prompts = append(h.prompts, text)
	h.sessions = append(h.sessions, sessionID)
	return provider.PromptContext{Voice: h.Voice, Language: h.Lang, Extra: h.Extra}
}

// PromptSent implements provider.Host.
func (h *Host) PromptSent(sessionID string, p provider.Prompt) provider.PromptContext {
	return h.PromptSubmitted(sessionID, p.Text)
}

// ToolUse implements provider.Host.
func (h *Host) ToolUse(sessionID string, req provider.ToolRequest) provider.ToolDecision {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tools = append(h.tools, req)
	return provider.ToolDecision{Deny: h.Deny != "", Reason: h.Deny}
}

// Prompts are the prompts' texts the host was asked about, in order.
func (h *Host) Prompts() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.prompts)
}

// Sessions are the engine's session ids of those prompts.
func (h *Host) Sessions() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.sessions)
}

// Tools are the tool calls the host was asked about, in order.
func (h *Host) Tools() []provider.ToolRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.tools)
}

var _ provider.Host = (*Host)(nil)
