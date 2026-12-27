// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's footprint on the real engine, with fakeclaude as every agent and Koe
// running. Koe delegates a question to a session it creates, which carries
// its footprint; a session the user made asks the same question. The user
// hears of the second at once and it waits for them; the first goes to Koe,
// with no alert and outside «what waits for you», until Koe's turn ends
// without settling it, when it reaches the user. With Koe paused, the
// question of a session with its footprint reaches the user at once. With
// session replies on, another session's turn end alerts and Koe's never does.
func TestServeAlertsFootprintStory(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	dir1, dir2 := filepath.Join(t.TempDir(), "uno"), filepath.Join(t.TempDir(), "dos")
	delegate := func(dir, name, prompt string) []script.Step {
		return []script.Step{
			{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "create_session",
				Arguments: map[string]any{"path": dir, "name": name, "prompt": prompt}}}}},
			script.Say("Delegado"), script.Stop(),
		}
	}
	question := []script.Step{{Tool: &script.ToolCall{Name: "AskUserQuestion", Question: true, Input: map[string]any{"questions": []any{map[string]any{
		"question": "¿Sigo?", "header": "Q", "multiSelect": false,
		"options": []any{map[string]any{"label": "Sí"}, map[string]any{"label": "No"}},
	}}}, After: []script.Step{script.Say("Elegiste {{answer}}")}}}, script.Stop()}
	r := startServeTCP(t, script.Script{Turns: [][]script.Step{{{
		PromptCases: map[string][]script.Step{
			"Delega uno": delegate(dir1, "uno", "pregunta"),
			"Delega dos": delegate(dir2, "dos", "despacio"),
			"pregunta":   question,
			// Time for the test to pause Koe before the question opens.
			"despacio": append([]script.Step{script.Sleep(3000)}, question...),
			// Koe takes its time with what reaches it, and settles nothing.
			provenance.AppMessagePrefix: {script.Sleep(1500), script.Say("Visto"), script.Stop()},
		},
		Default: []script.Step{script.Say("Hecho: {{prompt}}"), script.Stop()},
	}}}}, nil)
	testutil.SetHome(t, t.TempDir())

	var logA frameLog
	a := r.dialDeviceLogged(t, "iPhone", &logA)
	koe := rpctest.Decode[koewire.KoeEnsureResult](t, a.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
	waitState(t, r, koe.ID, "ready")
	n := 0
	send := func(id, text string) {
		t.Helper()
		n++
		if res := a.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: fmt.Sprintf("M%d", n), Text: text}); res.Error != nil {
			t.Fatalf("session.send: %+v", res.Error)
		}
	}
	named := func(name string) koewire.Session {
		t.Helper()
		var s koewire.Session
		waitFor(t, 20*time.Second, "session "+name, func() bool {
			for _, x := range r.engine.mgr.Sessions() {
				if x.Name == name {
					s = x
					return true
				}
			}
			return false
		})
		return s
	}
	answer := func(id string) {
		t.Helper()
		s, _ := r.engine.mgr.Session(id)
		if s.PendingPermission == nil {
			t.Fatalf("no question open in %s: %+v", id, s.PendingPermission)
		}
		if res := a.Call(koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: s.PendingPermission.RequestID,
			QuestionIndex: 0, OptionIndex: 0}); res.Error != nil {
			t.Fatalf("question.answer: %+v", res.Error)
		}
	}
	koeIdle := func(reply string) {
		t.Helper()
		waitFor(t, 20*time.Second, "Koe's turn", func() bool {
			s, _ := r.engine.mgr.Session(koe.ID)
			if s.Activity != koewire.SessionActivityIdle {
				return false
			}
			// Other entries may reach Koe after it.
			for _, it := range r.engine.mgr.RecentChat(koe.ID) {
				if it.Kind == koewire.ChatItemKindAssistant && it.Assistant != nil && it.Assistant.Text == reply {
					return true
				}
			}
			return false
		})
	}
	alerted := func(id string, reason koewire.AlertReason) bool {
		_, ok := alertOf(listAlerts(t, a), id, reason)
		return ok
	}
	waits := func(id string, reason koewire.AlertReason) bool {
		_, ok := alertOf(listWaiting(t, a), id, reason)
		return ok
	}

	// poll asks the engine every 100 ms: the device's connection is the
	// one the sessions' events crowd.
	poll := func(what string, d time.Duration, cond func() bool) {
		t.Helper()
		testutil.EventuallyEvery(t, what, d, 100*time.Millisecond, cond)
	}

	// A session without the footprint asks: the user hears of it at once.
	clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	mine := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "mine")
	if f := r.engine.mgr.KoeFootprint(mine.ID); f != nil && *f == koewire.SessionKoeFootprintKoe {
		t.Fatalf("the user's session carries Koe's footprint")
	}
	send(mine.ID, "pregunta")
	poll("the question without footprint alerted and waiting", alertWithin, func() bool {
		return alerted(mine.ID, koewire.AlertReasonQuestion) && waits(mine.ID, koewire.AlertReasonQuestion)
	})

	// Koe delegates: its session's question goes to Koe, unheard of.
	send(koe.ID, "Delega uno")
	uno := named("uno")
	waitFor(t, 20*time.Second, "uno's footprint", func() bool {
		f := r.engine.mgr.KoeFootprint(uno.ID)
		return f != nil && *f == koewire.SessionKoeFootprintKoe
	})
	waitFor(t, 20*time.Second, "uno's question to go to Koe", func() bool {
		rt, ok := r.engine.mgr.AttentionRoute(uno.ID)
		return ok && rt.Route == koewire.QuestionRouteKoe
	})
	r.engine.alerts.Reconcile()
	if alerted(uno.ID, koewire.AlertReasonQuestion) || waits(uno.ID, koewire.AlertReasonQuestion) {
		t.Fatal("the question Koe holds reached the user")
	}
	// Koe's turn ends without settling it: now the user hears of it.
	poll("the question Koe let go of to reach the user", 20*time.Second, func() bool {
		return alerted(uno.ID, koewire.AlertReasonQuestion) && waits(uno.ID, koewire.AlertReasonQuestion)
	})
	koeIdle("Visto")
	// The Koe session's own turns, ended in silence, never alert.
	for _, al := range listAlerts(t, a) {
		if al.SessionID != nil && *al.SessionID == koe.ID {
			t.Fatalf("Koe's session alerted: %+v", al)
		}
	}
	answer(uno.ID)
	answer(mine.ID)
	waitFor(t, 20*time.Second, "the sessions idle", func() bool {
		x, _ := r.engine.mgr.Session(mine.ID)
		y, _ := r.engine.mgr.Session(uno.ID)
		k, _ := r.engine.mgr.Session(koe.ID)
		return x.Activity == koewire.SessionActivityIdle && y.Activity == koewire.SessionActivityIdle && k.Activity == koewire.SessionActivityIdle
	})

	// Koe paused: the question of a session with its footprint reaches the
	// user at once. (A paused Koe sends nothing, so it delegates first.)
	send(koe.ID, "Delega dos")
	dos := named("dos")
	waitFor(t, 20*time.Second, "dos's footprint", func() bool {
		f := r.engine.mgr.KoeFootprint(dos.ID)
		return f != nil && *f == koewire.SessionKoeFootprintKoe
	})
	// Its first message is out (a paused Koe's would not be) and its
	// question is not open yet.
	waitFor(t, 20*time.Second, "dos working", func() bool {
		x, _ := r.engine.mgr.Session(dos.ID)
		return x.Activity == koewire.SessionActivityWorking
	})
	if res := a.Call(koewire.MethodDecisionPause, &koewire.DecisionPauseParams{Paused: true}); res.Error != nil {
		t.Fatalf("decision.pause: %+v", res.Error)
	}
	poll("the question with Koe paused to reach the user", 20*time.Second, func() bool {
		return alerted(dos.ID, koewire.AlertReasonQuestion) && waits(dos.ID, koewire.AlertReasonQuestion)
	})
	if rt, _ := r.engine.mgr.AttentionRoute(dos.ID); rt.Route != koewire.QuestionRouteUser {
		t.Fatalf("route with Koe paused %+v", rt)
	}
	answer(dos.ID)
	if res := a.Call(koewire.MethodDecisionPause, &koewire.DecisionPauseParams{Paused: false}); res.Error != nil {
		t.Fatalf("decision.pause: %+v", res.Error)
	}

	// session replies on: another session's turn end alerts, Koe's never.
	if res := a.Call(koewire.MethodAlertUpdateSettings, &koewire.AlertUpdateSettingsParams{TurnEnded: ptr(true)}); res.Error != nil {
		t.Fatal(res.Error)
	}
	poll("mine's turn end alerted", 20*time.Second, func() bool {
		return alerted(mine.ID, koewire.AlertReasonTurnEnded)
	})
	send(koe.ID, "Hola")
	koeIdle("Hecho: Hola")
	r.engine.alerts.Reconcile()
	for _, al := range listAlerts(t, a) {
		if al.SessionID != nil && *al.SessionID == koe.ID {
			t.Fatalf("Koe's session alerted: %+v", al)
		}
	}
}
