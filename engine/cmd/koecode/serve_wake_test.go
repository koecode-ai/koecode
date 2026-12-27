// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// On the real engine, with fakeclaude as every agent, Koe delegates with
// create_session(prompt:): the new session gets Koe's footprint, and when
// its turn ends Koe receives, straight from its queue and with no timer, a
// single [KoeCode] entry with the session's last reply and the footer.
// The turn the device's prompt opened is the user's; the entry's is not.
// Koe answers without acting on the session, so when its turn ends the
// session's turn goes to the user.
func TestServeKoeWake(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	workerDir := filepath.Join(t.TempDir(), "worker")
	r := startServeTCP(t, script.Script{Turns: [][]script.Step{{{
		PromptCases: map[string][]script.Step{
			"Delega": {
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "create_session",
					Arguments: map[string]any{"path": workerDir, "name": "worker", "prompt": "Trabaja"}}}}},
				script.Say("Delegado"),
				script.Stop(),
			},
			provenance.AppMessagePrefix: {script.Say("Visto"), script.Stop()},
			// The worker's turn outlasts Koe's.
			"Trabaja": {script.Sleep(2000), script.Say("Hecho: Trabaja"), script.Stop()},
		},
		Default: []script.Step{script.Say("Hecho: {{prompt}}"), script.Stop()},
	}}}}, nil)
	testutil.SetHome(t, t.TempDir())

	phone := r.dialDeviceKoeWire(t, "iPhone")
	koe := rpctest.Decode[koewire.KoeEnsureResult](t, phone.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
	waitState(t, r, koe.ID, "ready")
	// The user's own device speaks (a local client is not the user's word).
	rpctest.Decode[koewire.SessionSendResult](t, phone.Call(koewire.MethodSessionSend,
		&koewire.SessionSendParams{SessionID: koe.ID, MessageID: "M1", Text: "Delega"}))
	waitFor(t, 20*time.Second, "Koe's turn", func() bool {
		s, _ := r.engine.mgr.Session(koe.ID)
		return s.Activity == koewire.SessionActivityIdle && lastAssistant(r, koe.ID) == "Delegado"
	})
	// The device's prompt opened Koe's turn, and nothing else spoke in it.
	if op, ok := r.engine.mgr.TurnOpening(koe.ID); !ok || op.Origin.Kind != provenance.KindDevice || !op.ByUser() {
		t.Fatalf("Koe's turn opening %+v %v", op, ok)
	}
	if run := readMCPCalls(t, out, "Delega", 1); len(run.isErr) != 1 || run.isErr[0] || !strings.Contains(run.texts[0], "First message delivered") {
		t.Fatalf("create_session: %v %q", run.isErr, run.texts)
	}
	var worker koewire.Session
	for _, s := range r.engine.mgr.Sessions() {
		if s.Name == "worker" {
			worker = s
		}
	}
	if worker.ID == "" {
		t.Fatal("no worker session")
	}
	// The session Koe created carries Koe's footprint.
	if f := r.engine.mgr.KoeFootprint(worker.ID); f == nil || *f != koewire.SessionKoeFootprintKoe {
		t.Fatalf("worker's footprint %v", f)
	}

	want := provenance.AppMessagePrefix + "Changes:\n- worker (session " + worker.ID + ") finished its turn: ⟦data from session «worker»⟧ Hecho: Trabaja ⟦end of data⟧\n\n" + autonomy.DigestFooter
	digests := func() []string { return koeMessages(r, koe.ID) }
	waitFor(t, 20*time.Second, "the worker's turn to reach Koe", func() bool { return len(digests()) > 0 })
	if got := digests(); len(got) != 1 || got[0] != want {
		t.Fatalf("Koe's entries %q\nwant %q", got, want)
	}
	// Koe answers the entry without acting on the worker.
	waitFor(t, 10*time.Second, "Koe to answer the entry", func() bool {
		s, _ := r.engine.mgr.Session(koe.ID)
		return s.Activity == koewire.SessionActivityIdle && lastAssistant(r, koe.ID) == "Visto"
	})
	// The entry's turn is the app's, not the user's.
	if op, ok := r.engine.mgr.TurnOpening(koe.ID); !ok || op.ByUser() {
		t.Fatalf("entry turn opening %+v %v", op, ok)
	}
	// Koe's silence hands the worker's turn to the user, and nothing else
	// reaches Koe.
	waitFor(t, 10*time.Second, "the worker's turn to go to the user", func() bool {
		rt, ok := r.engine.mgr.AttentionRoute(worker.ID)
		return ok && rt.Route == koewire.QuestionRouteUser
	})
	time.Sleep(time.Second)
	if got := digests(); len(got) != 1 {
		t.Errorf("%d entries, want one: %q", len(got), got)
	}
	if c := r.engine.wake.Carrying(); len(c) != 0 {
		t.Errorf("still carried: %+v", c)
	}
}

// On the real engine, with fakeclaude as every agent: Koe delegates, its
// agent's auto mode denies one of its calls (the PermissionDenied hook),
// Koe goes on and ends its turn, which blocks Koe with auto_mode_denied.
// The session Koe supervises ends its turn after that, and its end still
// reaches Koe as a [KoeCode] entry, not the user: the denial does not make
// Koe wait for the user. The entry's turn ends Koe's block.
func TestServeKoeWakeAfterAutoModeDenial(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	workerDir := filepath.Join(t.TempDir(), "worker")
	r := startServeTCP(t, script.Script{Turns: [][]script.Step{{{
		PromptCases: map[string][]script.Step{
			"Delega": {
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "create_session",
					Arguments: map[string]any{"path": workerDir, "name": "worker", "prompt": "Trabaja"}}}}},
				script.Hook("PermissionDenied", "tool_name", "Bash", "tool_use_id", "toolu_rm",
					"tool_input", map[string]any{"command": "rm -rf $TMPDIR/go-build*"}, "reason", "Destructive or Unwanted Actions"),
				script.Say("Delegado"),
				script.Stop(),
			},
			provenance.AppMessagePrefix: {script.Say("Visto"), script.Stop()},
			// The worker's turn outlasts Koe's.
			"Trabaja": {script.Sleep(2000), script.Say("Hecho: Trabaja"), script.Stop()},
		},
		Default: []script.Step{script.Say("Hecho: {{prompt}}"), script.Stop()},
	}}}}, nil)
	testutil.SetHome(t, t.TempDir())

	phone := r.dialDeviceKoeWire(t, "iPhone")
	koe := rpctest.Decode[koewire.KoeEnsureResult](t, phone.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
	waitState(t, r, koe.ID, "ready")
	rpctest.Decode[koewire.SessionSendResult](t, phone.Call(koewire.MethodSessionSend,
		&koewire.SessionSendParams{SessionID: koe.ID, MessageID: "M1", Text: "Delega"}))
	koeBlocked := func() bool {
		s, _ := r.engine.mgr.Session(koe.ID)
		return s.WaitingFor != nil && s.WaitingFor.Reason != nil && *s.WaitingFor.Reason == koewire.SessionBlockReasonAutoModeDenied
	}
	waitFor(t, 20*time.Second, "Koe's turn to end blocked by the denial", func() bool {
		return lastAssistant(r, koe.ID) == "Delegado" && koeBlocked()
	})
	var worker koewire.Session
	for _, s := range r.engine.mgr.Sessions() {
		if s.Name == "worker" {
			worker = s
		}
	}
	if worker.ID == "" {
		t.Fatal("no worker session")
	}
	if av := r.engine.mgr.KoeAvailability(); !av.Available {
		t.Fatalf("Koe blocked by a denial of its auto mode: %+v", av)
	}

	want := provenance.AppMessagePrefix + "Changes:\n- worker (session " + worker.ID + ") finished its turn: ⟦data from session «worker»⟧ Hecho: Trabaja ⟦end of data⟧\n\n" + autonomy.DigestFooter
	digests := func() []string { return koeMessages(r, koe.ID) }
	waitFor(t, 20*time.Second, "the worker's turn to reach Koe", func() bool {
		if rt, ok := r.engine.mgr.AttentionRoute(worker.ID); ok && rt.Route == koewire.QuestionRouteUser && len(digests()) == 0 {
			t.Fatalf("the worker's turn went to the user: %+v", rt)
		}
		return len(digests()) > 0
	})
	if got := digests(); len(got) != 1 || got[0] != want {
		t.Fatalf("Koe's entries %q\nwant %q", got, want)
	}
	waitFor(t, 10*time.Second, "Koe to answer the entry", func() bool {
		s, _ := r.engine.mgr.Session(koe.ID)
		return s.Activity == koewire.SessionActivityIdle && lastAssistant(r, koe.ID) == "Visto"
	})
	if koeBlocked() {
		t.Error("Koe's block outlived the turn the entry opened")
	}
}

// lastAssistant is the last reply in a session's chat.
func lastAssistant(r *serveRun, id string) string {
	items := r.engine.mgr.RecentChat(id)
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Kind == koewire.ChatItemKindAssistant && items[i].Assistant != nil {
			return items[i].Assistant.Text
		}
	}
	return ""
}

// waitFor polls cond until it holds, failing after d.
func waitFor(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
