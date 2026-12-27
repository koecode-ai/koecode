// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// `koecode client` with OpenCode sessions:
// `koecode serve` runs the real OpenCode provider over fakeopencode, the
// double of `opencode serve` that replays a recorded SSE scenario. Each
// scenario has its own engine, since the recording is the fake server's.

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	ocscript "koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// startServeOpenCode is `koecode serve` with fakeclaude and the OpenCode
// provider over fakeopencode replaying recording ("" for none).
func startServeOpenCode(t *testing.T, recording string, env ...string) *serveRun {
	t.Helper()
	oc, _ := fakeprovider.New(t, recording, env...)
	return startServeWith(t, script.Script{}, oc)
}

// newOpenCodeSession creates an OpenCode session with --provider and
// --model, and checks what the client is told of it.
func newOpenCodeSession(t *testing.T, r *serveRun, name string) koewire.Session {
	t.Helper()
	clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	s := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", name, "--provider", "opencode", "--model", fakeprovider.Model)
	if s.Provider == nil || *s.Provider != koewire.AgentProviderOpencode {
		t.Fatalf("session created with provider %v", s.Provider)
	}
	if !client.Ready(&s) || s.Model == nil || *s.Model != fakeprovider.Model {
		t.Errorf("created session not ready with the model: %+v", s)
	}
	return s
}

// showSession is `session show --json`.
func showSession(t *testing.T, r *serveRun, id string) koewire.Session {
	t.Helper()
	return clientJSON[koewire.Session](t, r, "session", "show", id)
}

// waitShow polls `session show` until cond holds.
func waitShow(t *testing.T, r *serveRun, id, what string, cond func(koewire.Session) bool) koewire.Session {
	t.Helper()
	var s koewire.Session
	testutil.Eventually(t, what, 20*time.Second, func() bool {
		code, out, _ := r.clientCLI(t, "session", "show", id, "--json")
		if code != 0 || json.Unmarshal([]byte(out), &s) != nil {
			return false
		}
		return cond(s)
	})
	return s
}

// historyHas reports whether the session's chat has an item matching f.
func historyHas(t *testing.T, r *serveRun, id string, f func(koewire.ChatItem) bool) bool {
	t.Helper()
	return slices.ContainsFunc(clientJSON[koewire.ChatHistoryResult](t, r, "history", id).Items, f)
}

func isTool(name string, state koewire.ChatToolState) func(koewire.ChatItem) bool {
	return func(it koewire.ChatItem) bool {
		return it.Tool != nil && it.Tool.Name == name && it.Tool.State == state
	}
}

// TestClientOpenCodeSession: create with --provider opencode
// --model, list it (with its provider), show its capabilities, send a
// prompt whose shell command asks, answer the permission (an answer it cannot take
// is refused, not lost), and see the turn end.
func TestClientOpenCodeSession(t *testing.T) {
	r := startServeOpenCode(t, "permission")
	s := newOpenCodeSession(t, r, "oc1")

	// Listed with its provider and model.
	list := clientJSON[[]koewire.Session](t, r, "sessions")
	if i := slices.IndexFunc(list, func(x koewire.Session) bool { return x.ID == s.ID }); i < 0 || list[i].Provider == nil || *list[i].Provider != koewire.AgentProviderOpencode {
		t.Fatalf("sessions %+v", list)
	}
	if code, out, errOut := r.clientCLI(t, "sessions"); code != 0 || !strings.Contains(out, "PROVIDER") || !strings.Contains(out, "opencode ("+fakeprovider.Model+")") {
		t.Fatalf("sessions: %d\n%s%s", code, out, errOut)
	}

	// Its capabilities: the ones of the OpenCode provider, so a client
	// hides the rest.
	shown := showSession(t, r, s.ID)
	want := []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging, koewire.ProviderCapabilityAskUserQuestion,
		koewire.ProviderCapabilityResume, koewire.ProviderCapabilityInternalMessages, koewire.ProviderCapabilityAgentTerminal}
	if !slices.Equal(shown.ProviderCapabilities, want) {
		t.Errorf("provider_capabilities %v, want %v", shown.ProviderCapabilities, want)
	}
	code, out, errOut := r.clientCLI(t, "session", "show", s.ID)
	if code != 0 || !strings.Contains(out, "Supports: cross_session_messaging, ask_user_question, resume, internal_messages, agent_terminal") ||
		!strings.Contains(out, "Lacks: pty_terminal, hooks, tool_deny, background_turns") {
		t.Fatalf("session show: %d\n%s%s", code, out, errOut)
	}

	// A prompt whose shell command asks; the permission is answered by the client.
	turn := sendAsync(t, r, s.ID, "[bash] Run echo hi.")
	pending := waitShow(t, r, s.ID, "asking for the shell", func(x koewire.Session) bool {
		return x.Activity == koewire.SessionActivityWaitingPermission && x.PendingPermission != nil
	})
	if pp := pending.PendingPermission; pp.Tool != "shell" || !pp.AllowAlways || pp.Question != nil {
		t.Errorf("pending permission %+v", pp)
	}
	// A question's answer is refused with the engine's error, and the
	// permission stays pending.
	if code, _, errOut := r.clientCLI(t, "answer", s.ID, "0"); code == 0 || !strings.Contains(errOut, "error:") {
		t.Errorf("answering a permission as a question: %d %s", code, errOut)
	}
	if x := showSession(t, r, s.ID); x.PendingPermission == nil {
		t.Fatal("the permission was lost after a wrong answer")
	}
	if code, out, errOut := r.clientCLI(t, "permission", s.ID, "allow"); code != 0 || !strings.Contains(out, "Permission granted.") {
		t.Fatalf("permission allow: %d\n%s%s", code, out, errOut)
	}
	got := waitTurn(t, turn)
	if got.Outcome != client.OutcomeFinished || got.Response == "" {
		t.Errorf("turn %+v", got)
	}
	waitShow(t, r, s.ID, "idle", func(x koewire.Session) bool { return client.Ready(&x) })
	if !historyHas(t, r, s.ID, isTool("shell", koewire.ChatToolStateSucceeded)) {
		t.Error("no shell tool in the history")
	}
	if !historyHas(t, r, s.ID, func(it koewire.ChatItem) bool { return it.User != nil && it.User.Text == "[bash] Run echo hi." }) {
		t.Error("no prompt in the history")
	}

	// Closed and restarted, it resumes its OpenCode session.
	agentID := client.Deref(shown.AgentSessionID)
	if code, _, errOut := r.clientCLI(t, "close", s.ID); code != 0 {
		t.Fatalf("close: %s", errOut)
	}
	// Stopped, its history is still OpenCode's record of it: the engine
	// starts a server just to read it (with a spawner of its own).
	if !historyHas(t, r, s.ID, func(it koewire.ChatItem) bool { return it.User != nil && it.User.Text == "[bash] Run echo hi." }) {
		t.Error("no prompt in the stopped session's history")
	}
	if code, _, errOut := r.clientCLI(t, "restart", s.ID); code != 0 {
		t.Fatalf("restart: %s", errOut)
	}
	if x := waitShow(t, r, s.ID, "running again", func(x koewire.Session) bool { return client.Ready(&x) }); client.Deref(x.AgentSessionID) != agentID {
		t.Errorf("restarted on agent session %v, want %s", x.AgentSessionID, agentID)
	}

	// A provider the engine does not know is refused by the client.
	if code, _, errOut := r.clientCLI(t, "session", "create", "Proyecto", "--provider", "nope"); code != 2 || !strings.Contains(errOut, "unknown provider") {
		t.Errorf("unknown provider: %d %s", code, errOut)
	}
}

// TestClientOpenCodeQuestion: OpenCode's question tool reaches the
// client as a question, and its option goes back as the answer.
func TestClientOpenCodeQuestion(t *testing.T) {
	r := startServeOpenCode(t, "question")
	s := newOpenCodeSession(t, r, "oc-q")
	turn := sendAsync(t, r, s.ID, "[question] Ask me for a color.")
	x := waitShow(t, r, s.ID, "asking a question", func(x koewire.Session) bool {
		return x.PendingPermission != nil && x.PendingPermission.Question != nil
	})
	q := x.PendingPermission.Question
	red := slices.IndexFunc(q.Questions[0].Options, func(o koewire.QuestionOption) bool { return o.Label == "Red" })
	if red < 0 {
		t.Fatalf("no Red option in %+v", q.Questions[0].Options)
	}
	// A permission answer to a question is refused, and the question stays.
	if code, _, _ := r.clientCLI(t, "permission", s.ID, "allow"); code == 0 {
		t.Error("a permission answer to a question was accepted")
	}
	if code, out, errOut := r.clientCLI(t, "answer", s.ID, strconv.Itoa(red)); code != 0 || !strings.Contains(out, "Answered option") {
		t.Fatalf("answer: %d\n%s%s", code, out, errOut)
	}
	if got := waitTurn(t, turn); got.Outcome != client.OutcomeFinished {
		t.Errorf("turn %+v", got)
	}
	if !historyHas(t, r, s.ID, isTool("question", koewire.ChatToolStateSucceeded)) {
		t.Error("no question tool in the history")
	}
}

// TestClientOpenCodeCancel: `cancel` interrupts a long answer and
// the session goes back to idle. The turn ends with what came before the
// abort (no cancelled status item: the engine writes none for Claude Code
// either; the client's "interrupted" comes from history items).
func TestClientOpenCodeCancel(t *testing.T) {
	r := startServeOpenCode(t, "abort")
	s := newOpenCodeSession(t, r, "oc-c")
	turn := sendAsync(t, r, s.ID, "[slow] Write a long story.")
	waitShow(t, r, s.ID, "working", func(x koewire.Session) bool { return x.Activity == koewire.SessionActivityWorking })
	if code, out, errOut := r.clientCLI(t, "cancel", s.ID); code != 0 || !strings.Contains(out, "Cancelled.") {
		t.Fatalf("cancel: %d\n%s%s", code, out, errOut)
	}
	if got := waitTurn(t, turn); got.Response != "Line 1 of a long answer.\n" {
		t.Errorf("turn %+v, want only the answer's first line", got)
	}
	waitShow(t, r, s.ID, "idle after cancel", func(x koewire.Session) bool { return client.Ready(&x) })
}

// TestClientOpenCodeTerminal: `attach --terminal` opens the agent
// terminal of an OpenCode session (OpenCode's TUI, here the fake one),
// what is typed there reaches the session as a prompt, and leaving stops
// the TUI while the session goes on.
func TestClientOpenCodeTerminal(t *testing.T) {
	r := startServeOpenCode(t, "", ocscript.EnvEchoPrompts+"=1")
	s := newOpenCodeSession(t, r, "oc-t")
	a := r.attach(t, s.ID, "--terminal")
	a.waitOut(t, "fakeopencode: session ses_")
	// The fake TUI posts the line as a prompt of the session; the server
	// accepts it (200, with its user message) and the session takes the turn and goes back to
	// idle. (The fake keeps no message list without a recording, so the
	// prompt is not in the history, as Claude's typed prompt would come
	// from its transcript.)
	a.keys(t, "desde la TUI\r")
	a.waitOut(t, "sent (200 <nil>)")
	waitShow(t, r, s.ID, "idle after the TUI's prompt", func(x koewire.Session) bool { return client.Ready(&x) })
	a.leave(t, "\x1d\x04")
	if x := showSession(t, r, s.ID); x.Status != koewire.SessionStatusRunning {
		t.Errorf("session after leaving the terminal: %+v", x)
	}
}
