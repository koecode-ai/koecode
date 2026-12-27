// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && codex_real && !windows

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	model "koecode.ai/engine/internal/testutil/fakecodex/scriptedmodel"
	"koecode.ai/engine/internal/testutil/realtests"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestE2ECodexPlan(t *testing.T) {
	_, err := exec.LookPath("codex")
	if err != nil {
		t.Skip(err)
	}
	script := workerScript(t, model.Exec, sm.Call{Namespace: "mcp__koecode", Name: "finish_step"})
	runWorkerPlan(t, "codex", model.Name, func(e *engine) {
		configureCodex(t, e, script)
	}, nil)
}

func configureCodex(t *testing.T, e *engine, script sm.Script) {
	t.Helper()
	_, url := sm.New(t, sm.Responses, script)
	if err := os.WriteFile(filepath.Join(e.home, "config.toml"), []byte(model.ConfigTOML(url)), 0600); err != nil {
		t.Fatal(err)
	}
	e.extraEnv = append(e.extraEnv, "CODEX_HOME="+e.home)
	e.extraEnv = append(e.extraEnv, sm.NewOffline(t).Env()...)
}

// In the automatic mode Codex's own reviewer allows a KoeCode tool, and the
// engine still asks the user before it runs: one card, a refusal keeps the
// session and a yes deletes it.
func TestE2ECodexAlwaysAsks(t *testing.T) {
	budget := realtests.Start(t)
	if _, err := exec.LookPath("codex"); err != nil {
		t.Skip(err)
	}
	e := newEngine(t, script.Script{})
	configureCodex(t, e, sm.Script{Default: "Scripted answer.", Markers: []sm.Marker{
		sm.Fixed(model.GuardianRequest, sm.Text(`{"risk_level":"low","user_authorization":"high","outcome":"allow","rationale":"Asked."}`)),
		sm.Fixed("[delete]", sm.Calls(sm.Call{Namespace: "mcp__koecode", Name: "delete_session", Args: map[string]any{"session": "other"}})),
	}})
	e.start(t)
	clientJSON[koewire.Project](t, e, "project", "create", "Proyecto", e.cwd)
	create := func(name string) koewire.Session {
		s := clientJSON[koewire.Session](t, e, "session", "create", "Proyecto", "--name", name,
			"--provider", "codex", "--model", model.Name, "--permission-mode", "autoMode")
		e.waitState(t, s.ID, "ready")
		return s
	}
	s, other := create("asks"), create("other")
	c4, err := client.Dial(koewirectx(t), client.Options{Socket: e.sock, DeviceName: "e2e", AppVersion: "e2e"})
	if err != nil {
		t.Fatal(err)
	}
	defer c4.Close()
	wait := func(what string, cond func(koewire.Session) bool) (got koewire.Session) {
		t.Helper()
		testutil.Eventually(t, what, time.Minute, func() bool {
			got = clientJSON[koewire.Session](t, e, "session", "show", s.ID)
			return cond(got)
		})
		return got
	}
	for _, decision := range []koewire.PermissionAnswerParamsDecision{koewire.PermissionAnswerParamsDecisionDeny, koewire.PermissionAnswerParamsDecisionAllow} {
		budget.Prompt(t)
		if _, err := client.Call(koewirectx(t), c4, koewire.RPCSessionSend,
			&koewire.SessionSendParams{SessionID: s.ID, MessageID: ids.UUID(), Text: "[delete]"}); err != nil {
			t.Fatal(err)
		}
		pp := wait("the card", func(s koewire.Session) bool { return s.PendingPermission != nil }).PendingPermission
		if pp.Tool != "mcp__koecode__delete_session" || pp.Message.Text != `{"session":"other"}` || pp.AllowAlways {
			t.Fatalf("the card %+v", pp)
		}
		if code, _, _ := e.client(t, "session", "show", other.ID); code != 0 {
			t.Fatal("deleted before the answer")
		}
		if _, err := client.Call(koewirectx(t), c4, koewire.RPCPermissionAnswer,
			&koewire.PermissionAnswerParams{SessionID: s.ID, RequestID: pp.RequestID, Decision: decision}); err != nil {
			t.Fatal(err)
		}
		// Any second card would keep the session from its rest.
		wait("the end of the turn", func(s koewire.Session) bool {
			return s.PendingPermission == nil && s.Activity == koewire.SessionActivityIdle
		})
		code, _, _ := e.client(t, "session", "show", other.ID)
		if gone := code != 0; gone != (decision == koewire.PermissionAnswerParamsDecisionAllow) {
			t.Fatalf("after %s: deleted %v", decision, gone)
		}
	}
}

// The terminal joins the existing thread even before its first turn.
func TestE2ECodexTerminal(t *testing.T) {
	realtests.Start(t)
	if _, err := exec.LookPath("codex"); err != nil {
		t.Skip(err)
	}
	e := newEngine(t, script.Script{})
	configureCodex(t, e, sm.Script{})
	e.start(t)
	clientJSON[koewire.Project](t, e, "project", "create", "Proyecto", e.cwd)
	s := clientJSON[koewire.Session](t, e, "session", "create", "Proyecto", "--name", "terminal",
		"--provider", "codex", "--model", model.Name, "--permission-mode", "default")
	e.waitState(t, s.ID, "ready")
	before := clientJSON[koewire.Session](t, e, "session", "show", s.ID)
	if client.Deref(before.AgentSessionID) == "" {
		t.Fatal("no thread before the first turn")
	}
	c4, err := client.Dial(koewirectx(t), client.Options{Socket: e.sock, DeviceName: "e2e", AppVersion: "e2e"})
	if err != nil {
		t.Fatal(err)
	}
	defer c4.Close()
	for _, drive := range []bool{false, true} {
		_, err := client.Call(koewirectx(t), c4, koewire.RPCTerminalSubscribe,
			&koewire.TerminalSubscribeParams{SessionID: s.ID, Slot: "agent", Cols: ptr(int64(100)), Rows: ptr(int64(30)), Drive: ptr(drive)})
		if err != nil {
			t.Fatalf("terminal.subscribe agent (drive %v): %v", drive, err)
		}
	}
	after := clientJSON[koewire.Session](t, e, "session", "show", s.ID)
	if after.Status != koewire.SessionStatusRunning || after.Activity != koewire.SessionActivityIdle {
		t.Errorf("session after asking for the terminal: %+v", after)
	}
	if client.Deref(after.AgentSessionID) != client.Deref(before.AgentSessionID) || client.Deref(after.Model) != client.Deref(before.Model) {
		t.Errorf("the thread or the model changed: %+v, before %+v", after, before)
	}
	// The shell terminal works.
	if _, err := client.Call(koewirectx(t), c4, koewire.RPCTerminalSubscribe,
		&koewire.TerminalSubscribeParams{SessionID: s.ID, Slot: "shell", Cols: ptr(int64(100)), Rows: ptr(int64(30))}); err != nil {
		t.Errorf("terminal.subscribe shell: %v", err)
	}
}
