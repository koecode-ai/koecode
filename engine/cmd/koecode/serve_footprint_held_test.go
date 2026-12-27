// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's input held (the user in a voice exchange with Koe) does not make
// Koe unavailable. The question of a session with Koe's footprint goes to
// Koe, not to the user: it waits in Koe's queue while the exchange lasts,
// with no alert and outside «what waits for you», and reaches Koe when the
// exchange ends. Koe's turn ends without settling it, and then it reaches
// the user.
func TestServeFootprintEventWaitsForKoeInput(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	dir := filepath.Join(t.TempDir(), "uno")
	question := []script.Step{{Tool: &script.ToolCall{Name: "AskUserQuestion", Question: true, Input: map[string]any{"questions": []any{map[string]any{
		"question": "¿Sigo?", "header": "Q", "multiSelect": false,
		"options": []any{map[string]any{"label": "Sí"}, map[string]any{"label": "No"}},
	}}}, After: []script.Step{script.Say("Elegiste {{answer}}")}}}, script.Stop()}
	r := startServeTCP(t, script.Script{Turns: [][]script.Step{{{
		PromptCases: map[string][]script.Step{
			"Delega uno": {
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "create_session",
					Arguments: map[string]any{"path": dir, "name": "uno", "prompt": "pregunta"}}}}},
				script.Say("Delegado"), script.Stop(),
			},
			"pregunta": question,
			// Koe looks at what reaches it and settles nothing.
			provenance.AppMessagePrefix: {script.Say("Visto"), script.Stop()},
		},
		Default: []script.Step{script.Say("Hecho: {{prompt}}"), script.Stop()},
	}}}}, nil)
	testutil.SetHome(t, t.TempDir())

	var logA frameLog
	a := r.dialDeviceLogged(t, "iPhone", &logA)
	koe := rpctest.Decode[koewire.KoeEnsureResult](t, a.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
	waitState(t, r, koe.ID, "ready")
	voice := func(active bool) {
		t.Helper()
		if res := a.Call(koewire.MethodSessionVoiceExchange, &koewire.SessionVoiceExchangeParams{SessionID: koe.ID, Active: active}); res.Error != nil {
			t.Fatalf("session.voice_exchange: %+v", res.Error)
		}
	}
	koeSaid := func(reply string) bool {
		for _, it := range r.engine.mgr.RecentChat(koe.ID) {
			if it.Kind == koewire.ChatItemKindAssistant && it.Assistant != nil && it.Assistant.Text == reply {
				return true
			}
		}
		return false
	}
	alerted := func(id string) bool {
		_, ok := alertOf(listAlerts(t, a), id, koewire.AlertReasonQuestion)
		return ok
	}
	waits := func(id string) bool {
		_, ok := alertOf(listWaiting(t, a), id, koewire.AlertReasonQuestion)
		return ok
	}

	// The user talks with Koe, and asks it to delegate.
	voice(true)
	if res := a.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: koe.ID, MessageID: "M1", Text: "Delega uno"}); res.Error != nil {
		t.Fatalf("session.send: %+v", res.Error)
	}
	var uno koewire.Session
	waitFor(t, 20*time.Second, "session uno", func() bool {
		for _, x := range r.engine.mgr.Sessions() {
			if x.Name == "uno" {
				uno = x
				return true
			}
		}
		return false
	})
	waitFor(t, 20*time.Second, "uno's question", func() bool {
		_, ok := r.engine.mgr.AttentionRoute(uno.ID)
		s, _ := r.engine.mgr.Session(uno.ID)
		return ok && s.PendingPermission != nil
	})
	if f := r.engine.mgr.KoeFootprint(uno.ID); f == nil || *f != koewire.SessionKoeFootprintKoe {
		t.Fatalf("uno without Koe's footprint: %v", f)
	}
	if rt, _ := r.engine.mgr.AttentionRoute(uno.ID); rt.Route != koewire.QuestionRouteKoe {
		t.Fatalf("the question went to the user while Koe's input was held: %+v", rt)
	}

	// Koe's turn ends and the exchange goes on: the event waits in Koe's
	// queue for the exchange, still Koe's, unheard of.
	waitFor(t, 20*time.Second, "Koe's turn", func() bool {
		s, _ := r.engine.mgr.Session(koe.ID)
		return s.Activity == koewire.SessionActivityIdle && koeSaid("Delegado")
	})
	waitFor(t, 20*time.Second, "the event waiting for the exchange", func() bool {
		for _, e := range r.engine.messages.View(koe.ID) {
			if e.Waiting == koewire.QueueWaitingUserTyping && strings.Contains(e.Excerpt, "asks a question") {
				return true
			}
		}
		return false
	})
	r.engine.alerts.Reconcile()
	if alerted(uno.ID) || waits(uno.ID) {
		t.Fatal("the question Koe's queue holds reached the user")
	}
	if rt, _ := r.engine.mgr.AttentionRoute(uno.ID); rt.Route != koewire.QuestionRouteKoe {
		t.Fatalf("the question left Koe during the exchange: %+v", rt)
	}
	if koeSaid("Visto") {
		t.Fatal("the event reached Koe during the exchange")
	}

	// The exchange ends: the event reaches Koe, whose turn ends without
	// settling it, and the user hears of it.
	voice(false)
	waitFor(t, 20*time.Second, "the event to reach Koe", func() bool { return koeSaid("Visto") })
	testutil.EventuallyEvery(t, "the question Koe let go of to reach the user", 20*time.Second, 100*time.Millisecond, func() bool {
		return alerted(uno.ID) && waits(uno.ID)
	})
	if rt, _ := r.engine.mgr.AttentionRoute(uno.ID); rt.Route != koewire.QuestionRouteUser {
		t.Fatalf("route after Koe's turn %+v", rt)
	}
}
