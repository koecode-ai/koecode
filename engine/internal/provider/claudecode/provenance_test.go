// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil/hooktest"
)

// TestPromptHookConsultsProvenance is the voice context end to end through
// the hook server: a spoken prompt recorded by the engine gets it when the
// CLI accepts it, even wrapped in <pasted_content>; a prompt the engine did
// not type gets none.
func TestPromptHookConsultsProvenance(t *testing.T) {
	s := hooktest.StartServer(t)
	reg := provenance.New(0)
	host := &provenance.Host{Registry: reg}
	route, err := s.Register(claudeRoute(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: "A1", Host: host}))
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("Una línea de dictado bastante larga.\n", 80)
	reg.Record("S1", long, provenance.Entry{Origin: provenance.Device("iphone", "iPhone"), Voice: true, Language: "es"})
	wrapped := "<pasted_content id=\"9f3c\">\n" + strings.TrimSuffix(long, "\n") + "\n</pasted_content id=\"9f3c\">"
	_, body := hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", wrapped))
	if !strings.Contains(string(body), "respond in spoken Spanish") {
		t.Fatalf("answer = %s", body)
	}
	if reg.Len("S1") != 0 {
		t.Fatal("entry not consumed")
	}
	_, body = hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", long))
	if len(body) != 0 {
		t.Fatalf("second answer = %s", body)
	}
}

// TestPromptHookDigestNote is Koe's wake digest through the hook server:
// the digest the engine typed into Koe gets the app's note as additional
// context; a device's prompt gets nothing.
func TestPromptHookDigestNote(t *testing.T) {
	s := hooktest.StartServer(t)
	reg := provenance.New(0)
	route, err := s.Register(claudeRoute(tuihooks.HookRouteConfig{SessionID: "K", AgentSessionID: "A1", Host: &provenance.Host{Registry: reg}}))
	if err != nil {
		t.Fatal(err)
	}
	digest := "[KoeCode] Wake digest\n\nProject API:\n- «API» finished its turn."
	reg.Record("K", digest, provenance.Entry{Origin: provenance.Digest()})
	_, body := hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", digest))
	if !strings.Contains(string(body), "additionalContext") || !strings.Contains(string(body), "not the user") {
		t.Fatalf("digest answer = %s", body)
	}
	reg.Record("K", "hola Koe", provenance.Entry{Origin: provenance.Device("iphone", "iPhone")})
	if _, body = hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", "hola Koe")); len(body) != 0 {
		t.Fatalf("device answer = %s", body)
	}
}

// TestDelegationHooks is the delegation through the hook server: the
// engine's prompt hook answers a prompt with its own context (the
// delegation's «Verified by KoeCode», or the imitation warning for one the
// engine did not type), and the PostToolUse of an AskUserQuestion gets the
// question hook's answer for its answers; any other tool's gets nothing.
func TestDelegationHooks(t *testing.T) {
	s := hooktest.StartServer(t)
	reg := provenance.New(0)
	host := &provenance.Host{Registry: reg}
	route, err := s.Register(claudeRoute(tuihooks.HookRouteConfig{SessionID: "W", AgentSessionID: "A1", Host: host}))
	if err != nil {
		t.Fatal(err)
	}
	host.SetPromptHook(func(_, text string, e provenance.Entry, ok bool) string {
		if ok && e.Origin.Kind == provenance.KindKoe {
			return "Recorded by KoeCode: " + e.Origin.LogID
		}
		if text == "Sigue" {
			return "Unknown to KoeCode"
		}
		return ""
	})
	var asked map[string]string
	host.SetQuestionHook(func(sessionID string, answers map[string]string) string {
		asked = answers
		if sessionID != "W" {
			t.Errorf("question hook for %s", sessionID)
		}
		return "Verified by KoeCode: chosen on the user's behalf"
	})
	prompt := "Sigue"
	reg.Record("W", prompt, provenance.Entry{Origin: provenance.Koe("L1")})
	if _, body := hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", prompt)); !strings.Contains(string(body), "Recorded by KoeCode: L1") {
		t.Fatalf("recorded answer = %s", body)
	}
	if _, body := hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", prompt)); !strings.Contains(string(body), "Unknown to KoeCode") {
		t.Fatalf("repeated answer = %s", body)
	}

	ask := hooktest.Hook("PostToolUse", "A1", "tool_name", "AskUserQuestion", "tool_use_id", "T1")
	ask["tool_response"] = map[string]any{"answers": map[string]any{"¿Qué base de datos?": "SQLite"}}
	_, body := hooktest.Post(t, route.URL(), ask)
	if !strings.Contains(string(body), `"hookEventName":"PostToolUse"`) || !strings.Contains(string(body), "on the user's behalf") ||
		asked["¿Qué base de datos?"] != "SQLite" {
		t.Fatalf("question answer = %s (asked %v)", body, asked)
	}
	other := hooktest.Hook("PostToolUse", "A1", "tool_name", "Bash", "tool_use_id", "T2")
	other["tool_response"] = map[string]any{"answers": map[string]any{"q": "a"}}
	if _, body := hooktest.Post(t, route.URL(), other); len(body) != 0 {
		t.Fatalf("other tool's answer = %s", body)
	}
}
