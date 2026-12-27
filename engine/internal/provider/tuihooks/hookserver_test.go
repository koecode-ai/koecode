// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil/hooktest"
)

// TestHookServerKeepsTheConnection: the HTTP hooks of one agent's process
// go over one connection, the server's answers (a decision, an error) read
// to their end by the client as the CLI does.
func TestHookServerKeepsTheConnection(t *testing.T) {
	s := hooktest.StartServer(t)
	var rec hooktest.Recorder
	route, err := s.Register(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: "A1", Sink: rec.Sink})
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{}}
	t.Cleanup(client.CloseIdleConnections)
	var mu sync.Mutex
	conns := 0
	trace := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) {
		if !i.Reused {
			mu.Lock()
			conns++
			mu.Unlock()
		}
	}}
	bodies := [][]byte{}
	for _, name := range []string{"UserPromptSubmit", "PreToolUse", "PostToolUse", "Stop"} {
		b, _ := json.Marshal(hooktest.Hook(name, "A1"))
		bodies = append(bodies, b)
	}
	bodies = append(bodies, []byte("not json"))
	for _, b := range bodies {
		req, err := http.NewRequestWithContext(httptrace.WithClientTrace(t.Context(), trace), http.MethodPost, route.URL(), bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	mu.Lock()
	defer mu.Unlock()
	if conns != 1 {
		t.Fatalf("%d hooks opened %d connections, want 1", len(bodies), conns)
	}
}

func TestHookServerRouting(t *testing.T) {
	s := hooktest.StartServer(t)
	var rec hooktest.Recorder
	route, err := s.Register(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: "A1", Sink: rec.Sink})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(route.URL(), fmt.Sprintf("http://127.0.0.1:%d/hook/", s.Port())) || s.Port() == 0 {
		t.Fatalf("url = %s", route.URL())
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", s.Port())

	for _, path := range []string{"/hook/unknown", "/hook/", "/", "/claude-event", "/hook/" + strings.Repeat("0", 64)} {
		if code, _ := hooktest.Post(t, base+path, hooktest.Hook("Stop", "A1")); code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, code)
		}
	}
	if code, _ := hooktest.Post(t, route.URL()+"/extra", hooktest.Hook("Stop", "A1")); code != http.StatusNotFound {
		t.Errorf("sub-path = %d", code)
	}
	resp, err := http.Get(route.URL())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET = %d", resp.StatusCode)
	}
	if code, _ := hooktest.Post(t, route.URL(), []byte("not json")); code != http.StatusBadRequest {
		t.Errorf("bad json = %d", code)
	}
	if code, _ := hooktest.Post(t, route.URL(), map[string]any{"session_id": "A1"}); code != http.StatusBadRequest {
		t.Errorf("no event name = %d", code)
	}

	if code, body := hooktest.Post(t, route.URL(), hooktest.Hook("Stop", "A1")); code != 200 || len(body) != 0 {
		t.Errorf("own hook = %d %q", code, body)
	}
	// Another conversation's hook is answered (the CLI must not report a
	// hook error) but goes nowhere.
	if code, body := hooktest.Post(t, route.URL(), hooktest.Hook("Stop", "OTHER")); code != 200 || len(body) != 0 {
		t.Errorf("foreign hook = %d %q", code, body)
	}
	if got := rec.Names(); len(got) != 1 || got[0] != "Stop:A1" {
		t.Fatalf("events = %v", got)
	}
	ev := rec.Events()[0]
	if string(ev.Raw) == "" || ev.Cwd != "/tmp" {
		t.Fatalf("event = %+v", ev)
	}

	// A second session has its own secret; neither sees the other's hooks.
	var rec2 hooktest.Recorder
	route2, err := s.Register(tuihooks.HookRouteConfig{SessionID: "S2", AgentSessionID: "A2", Sink: rec2.Sink})
	if err != nil {
		t.Fatal(err)
	}
	if route2.URL() == route.URL() {
		t.Fatal("same secret for two sessions")
	}
	hooktest.Post(t, route2.URL(), hooktest.Hook("Stop", "A1"))
	hooktest.Post(t, route2.URL(), hooktest.Hook("Stop", "A2"))
	if got := rec2.Names(); len(got) != 1 || got[0] != "Stop:A2" {
		t.Fatalf("session 2 events = %v", got)
	}
	if got := rec.Names(); len(got) != 1 {
		t.Fatalf("session 1 got session 2's hook: %v", got)
	}

	route.Unregister()
	if code, _ := hooktest.Post(t, route.URL(), hooktest.Hook("Stop", "A1")); code != http.StatusNotFound {
		t.Errorf("after unregister = %d", code)
	}
}

func TestUserPromptSubmitAnswer(t *testing.T) {
	s := hooktest.StartServer(t)
	host := &hooktest.Host{}
	route, err := s.Register(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: "A1", Host: host})
	if err != nil {
		t.Fatal(err)
	}
	// Typed prompt: the app's text-mode context is empty, so no body.
	code, body := hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", "hola"))
	if code != 200 || len(body) != 0 {
		t.Fatalf("typed = %d %q", code, body)
	}
	host.Voice, host.Lang = true, "es"
	_, body = hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", "dime algo"))
	want := `{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"Voice mode: respond in spoken Spanish for TTS. No markdown, no file paths, no URLs, no code. Usually use one to three short, natural sentences. Answer first, then ask one question if needed. Omit how you verified things and unrequested context. Briefly flag important failures or risks. If there's more, offer it briefly and wait. Expand only on request. Describe actions in plain language. If the user asks you to close voice mode, call the KoeCode tool end_voice_mode. If this and the previous voice message are both clearly not meant for you (the user talking to someone else, a video or TV, words that make no sense), call end_voice_mode with a short reason in Spanish and answer nothing else: never for a single message, an ambiguous one, or one that mentions you or the work."}}`
	if string(body) != want {
		t.Fatalf("voice answer =\n%s\nwant\n%s", body, want)
	}
	host.Extra = "More context."
	_, body = hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", "x"))
	var got struct {
		Out struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(got.Out.AdditionalContext, "or one that mentions you or the work.\n\nMore context.") {
		t.Fatalf("extra = %q", got.Out.AdditionalContext)
	}
	// A foreign conversation's prompt never reaches the engine's registry.
	hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "OTHER", "prompt", "intruso"))
	prompts, sessions := host.Prompts(), host.Sessions()
	if fmt.Sprint(prompts) != "[hola dime algo x]" || sessions[0] != "S1" {
		t.Fatalf("prompts = %v sessions = %v", prompts, sessions)
	}
}

func TestPreToolUseExtensionPoint(t *testing.T) {
	s := hooktest.StartServer(t)
	host := &hooktest.Host{}
	route, err := s.Register(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: "A1", Host: host})
	if err != nil {
		t.Fatal(err)
	}
	pre := hooktest.Hook("PreToolUse", "A1", "tool_name", "Bash", "tool_use_id", "tu1")
	pre["tool_input"] = map[string]any{"command": "ls"}
	// No deny asked for: answers empty.
	if code, body := hooktest.Post(t, route.URL(), pre); code != 200 || len(body) != 0 {
		t.Fatalf("allow = %d %q", code, body)
	}
	host.Deny = "tripwire"
	_, body := hooktest.Post(t, route.URL(), pre)
	want := `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"tripwire"}}`
	if string(body) != want {
		t.Fatalf("deny = %s", body)
	}
	tools := host.Tools()
	if len(tools) != 2 || tools[0].Tool != "Bash" || tools[0].ToolUseID != "tu1" || string(tools[0].Input) != `{"command":"ls"}` {
		t.Fatalf("tools = %+v", tools)
	}

	// No host: provider.AllowAll.
	r2, _ := s.Register(tuihooks.HookRouteConfig{SessionID: "S2", AgentSessionID: "A2"})
	pre["session_id"] = "A2"
	if _, body := hooktest.Post(t, r2.URL(), pre); len(body) != 0 {
		t.Fatalf("default host = %q", body)
	}
}

func TestHookOrderAndConcurrency(t *testing.T) {
	s := hooktest.StartServer(t)
	var rec hooktest.Recorder
	route, _ := s.Register(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: "A1", Sink: rec.Sink})
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := "A1"
			if i%2 == 1 {
				id = "B"
			}
			hooktest.Post(t, route.URL(), hooktest.Hook("PostToolUse", id))
		}(i)
	}
	wg.Wait()
	if n := len(rec.Names()); n != 20 {
		t.Fatalf("accepted %d, want 20", n)
	}
}
