// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// `koecode client` with Codex sessions: `koecode serve` runs the real
// Codex provider over fakecodex, the double of `codex app-server`, here
// with its own echo turns (threads kept in its CODEX_HOME, so a restarted
// session resumes and reads them).

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	cxscript "koecode.ai/engine/internal/testutil/fakecodex/script"
	cxsm "koecode.ai/engine/internal/testutil/fakecodex/scriptedmodel"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestClientCodexSession: create a session with --provider codex, see its
// provider and capabilities (resume only), send a prompt and get its
// answer, read the chat's history (prompt and answer) live and once the
// session is stopped, and restart it on the same thread; the fake server
// got the prompt byte for byte as turn/start, and thread/resume (never a
// second thread/start) on the restart.
func TestClientCodexSession(t *testing.T) {
	cx, log := fakeprovider.New(t, "")
	r := startServeWith(t, script.Script{}, cx)

	clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	s := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "cx1", "--provider", "codex")
	if s.Provider == nil || *s.Provider != koewire.AgentProviderCodex || !client.Ready(&s) {
		t.Fatalf("session created: %+v", s)
	}

	// Listed with its provider and its capabilities.
	list := clientJSON[[]koewire.Session](t, r, "sessions")
	if i := slices.IndexFunc(list, func(x koewire.Session) bool { return x.ID == s.ID }); i < 0 || list[i].Provider == nil || *list[i].Provider != koewire.AgentProviderCodex {
		t.Fatalf("sessions %+v", list)
	}
	shown := showSession(t, r, s.ID)
	if !slices.Equal(shown.ProviderCapabilities, []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging,
		koewire.ProviderCapabilityResume, koewire.ProviderCapabilityInternalMessages, koewire.ProviderCapabilityAskUserQuestion,
		koewire.ProviderCapabilityAgentTerminal, koewire.ProviderCapabilityPermissionModeSwitch}) {
		t.Errorf("provider_capabilities %v", shown.ProviderCapabilities)
	}
	code, out, errOut := r.clientCLI(t, "session", "show", s.ID)
	if code != 0 || !strings.Contains(out, "Provider: codex") || !strings.Contains(out, "Supports: cross_session_messaging, resume, internal_messages, ask_user_question, agent_terminal, permission_mode_switch\n") {
		t.Fatalf("session show: %d\n%s%s", code, out, errOut)
	}
	for _, lacks := range []string{"pty_terminal", "hooks", "tool_deny", "background_turns"} {
		if !strings.Contains(out, lacks) {
			t.Errorf("session show does not list %s as lacking:\n%s", lacks, out)
		}
	}
	thread := client.Deref(shown.AgentSessionID)
	if thread == "" {
		t.Fatal("no thread id as the agent session")
	}

	// A prompt and its answer.
	prompt := "Hola, «Codex»: responde\n\"eco\"."
	turn := waitTurn(t, sendAsync(t, r, s.ID, prompt))
	if turn.Outcome != client.OutcomeFinished || turn.Response != "echo: "+prompt {
		t.Fatalf("turn %+v", turn)
	}
	waitShow(t, r, s.ID, "idle", func(x koewire.Session) bool { return client.Ready(&x) })
	starts := cxscript.Requests(t, log, "turn/start")
	if len(starts) != 1 {
		t.Fatalf("turn/start sent %d times", len(starts))
	}
	var params struct {
		ThreadID string `json:"threadId"`
		Input    []struct {
			Text string `json:"text"`
		} `json:"input"`
	}
	if err := json.Unmarshal(starts[0].Params, &params); err != nil || params.ThreadID != thread || len(params.Input) != 1 || params.Input[0].Text != prompt {
		t.Errorf("turn/start %s (%v)", starts[0].Params, err)
	}

	// The chat's history: the prompt and the answer, live and once the
	// session is stopped (read by a server opened only for it).
	isPrompt := func(it koewire.ChatItem) bool { return it.User != nil && it.User.Text == prompt }
	isAnswer := func(it koewire.ChatItem) bool { return it.Assistant != nil && it.Assistant.Text == "echo: "+prompt }
	if !historyHas(t, r, s.ID, isPrompt) || !historyHas(t, r, s.ID, isAnswer) {
		t.Errorf("history %+v", clientJSON[koewire.ChatHistoryResult](t, r, "history", s.ID).Items)
	}
	if code, _, errOut := r.clientCLI(t, "close", s.ID); code != 0 {
		t.Fatalf("close: %s", errOut)
	}
	if !historyHas(t, r, s.ID, isPrompt) || !historyHas(t, r, s.ID, isAnswer) {
		t.Errorf("stopped session's history %+v", clientJSON[koewire.ChatHistoryResult](t, r, "history", s.ID).Items)
	}

	// Restarted, it resumes its thread and the next prompt goes there.
	if code, _, errOut := r.clientCLI(t, "restart", s.ID); code != 0 {
		t.Fatalf("restart: %s", errOut)
	}
	if x := waitShow(t, r, s.ID, "running again", func(x koewire.Session) bool { return client.Ready(&x) }); client.Deref(x.AgentSessionID) != thread {
		t.Errorf("restarted on thread %v, want %s", x.AgentSessionID, thread)
	}
	if got := waitTurn(t, sendAsync(t, r, s.ID, "Otra vez")); got.Response != "echo: Otra vez" {
		t.Errorf("turn after the restart %+v", got)
	}
	if n := len(cxscript.Requests(t, log, "thread/start")); n != 1 {
		t.Errorf("thread/start sent %d times, want only the first open", n)
	}
	resumes := cxscript.Requests(t, log, "thread/resume")
	if len(resumes) == 0 || !strings.Contains(string(resumes[len(resumes)-1].Params), thread) {
		t.Errorf("thread/resume %v", resumes)
	}
	if !historyHas(t, r, s.ID, func(it koewire.ChatItem) bool { return it.User != nil && it.User.Text == "Otra vez" }) || !historyHas(t, r, s.ID, isPrompt) {
		t.Error("the history after the restart lacks a prompt")
	}
}

// newCodexSession creates a Codex session with --provider codex and
// --model, and checks what the client is told of it.
func newCodexSession(t *testing.T, r *serveRun, name string) koewire.Session {
	t.Helper()
	clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	s := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", name, "--provider", "codex", "--model", cxsm.Name)
	if s.Provider == nil || *s.Provider != koewire.AgentProviderCodex {
		t.Fatalf("session created with provider %v", s.Provider)
	}
	if !client.Ready(&s) || s.Model == nil || *s.Model != cxsm.Name {
		t.Errorf("created session not ready with the model: %+v", s)
	}
	return s
}

// TestClientCodexPermission: over the recorded turn of the real codex whose
// koecode-test MCP server, command and file change ask,
// the client sees each permission pending with
// allow, always and deny (allow_always), a question's answer is refused and
// the permission stays, allow and --always answer them (accept,
// acceptForSession), and the turn ends with its answer and the tools
// finished in the chat.
func TestClientCodexPermission(t *testing.T) {
	cx, log := fakeprovider.New(t, "command_edit")
	r := startServeWith(t, script.Script{}, cx)
	s := newCodexSession(t, r, "cx-p")

	turn := sendAsync(t, r, s.ID, "Do the three steps.")
	// First the recording's koecode-test MCP server (not the engine's, as
	// the user's are) asks for its echo tool: a permission card, allowed.
	other := waitShow(t, r, s.ID, "asking for the other server's tool", func(x koewire.Session) bool {
		return x.Activity == koewire.SessionActivityWaitingPermission && x.PendingPermission != nil
	})
	if pp := other.PendingPermission; pp.Tool != "mcp__koecode-test__echo" || !pp.AllowAlways {
		t.Fatalf("pending permission %+v", pp)
	}
	if code, out, errOut := r.clientCLI(t, "permission", s.ID, "allow"); code != 0 {
		t.Fatalf("permission allow: %d\n%s%s", code, out, errOut)
	}
	pending := waitShow(t, r, s.ID, "asking for the command", func(x koewire.Session) bool {
		return x.Activity == koewire.SessionActivityWaitingPermission && x.PendingPermission != nil && x.PendingPermission.Tool == "commandExecution"
	})
	if pp := pending.PendingPermission; pp.Tool != "commandExecution" || !pp.AllowAlways || pp.Question != nil {
		t.Errorf("pending permission %+v", pp)
	}
	if code, _, errOut := r.clientCLI(t, "answer", s.ID, "0"); code == 0 || !strings.Contains(errOut, "error:") {
		t.Errorf("answering a permission as a question: %d %s", code, errOut)
	}
	if x := showSession(t, r, s.ID); x.PendingPermission == nil {
		t.Fatal("the permission was lost after a wrong answer")
	}
	if code, out, errOut := r.clientCLI(t, "permission", s.ID, "allow"); code != 0 || !strings.Contains(out, "Permission granted.") {
		t.Fatalf("permission allow: %d\n%s%s", code, out, errOut)
	}
	file := waitShow(t, r, s.ID, "asking for the file change", func(x koewire.Session) bool {
		return x.PendingPermission != nil && x.PendingPermission.Tool == "fileChange"
	})
	if !file.PendingPermission.AllowAlways {
		t.Errorf("file permission without always: %+v", file.PendingPermission)
	}
	if code, out, errOut := r.clientCLI(t, "permission", "--always", s.ID, "allow"); code != 0 || !strings.Contains(out, "Permission granted (always).") {
		t.Fatalf("permission allow --always: %d\n%s%s", code, out, errOut)
	}
	got := waitTurn(t, turn)
	if got.Outcome != client.OutcomeFinished || got.Response != "Done." {
		t.Errorf("turn %+v", got)
	}
	waitShow(t, r, s.ID, "idle", func(x koewire.Session) bool { return client.Ready(&x) })
	if !historyHas(t, r, s.ID, isTool("commandExecution", koewire.ChatToolStateSucceeded)) {
		t.Errorf("no finished command in the history: %+v", clientJSON[koewire.ChatHistoryResult](t, r, "history", s.ID).Items)
	}
	var decisions []string
	for _, rec := range cxscript.ReadLog(t, log) {
		if m := rec.Decode(); m.IsResponse() && strings.Contains(string(m.Result), "decision") {
			decisions = append(decisions, strings.ReplaceAll(string(m.Result), " ", ""))
		}
	}
	if !slices.Equal(decisions, []string{`{"decision":"accept"}`, `{"decision":"acceptForSession"}`}) {
		t.Errorf("decisions sent to codex: %v", decisions)
	}
}

// TestClientCodexCancel: over the recorded long answer of the real codex, a
// prompt sent during it is steered into the turn, `cancel` interrupts it
// (turn/interrupt), the session goes back to idle and a new prompt is
// answered. The turn is followed by the session's state: `send --wait` of a
// prompt steered into a turn already running would wait for the next one.
func TestClientCodexCancel(t *testing.T) {
	cx, log := fakeprovider.New(t, "steer_interrupt")
	r := startServeWith(t, script.Script{}, cx)
	s := newCodexSession(t, r, "cx-c")
	if code, _, errOut := r.clientCLI(t, "send", s.ID, "Count slowly."); code != 0 {
		t.Fatalf("send: %s", errOut)
	}
	waitShow(t, r, s.ID, "working", func(x koewire.Session) bool { return x.Activity == koewire.SessionActivityWorking })
	// The recorded turn steps through a steer before its interrupt.
	if code, _, errOut := r.clientCLI(t, "send", s.ID, "Also say KOE."); code != 0 {
		t.Fatalf("send during the turn: %s", errOut)
	}
	testutil.Eventually(t, "the prompt steered", 10*time.Second, func() bool { return len(cxscript.Requests(t, log, "turn/steer")) > 0 })
	if code, out, errOut := r.clientCLI(t, "cancel", s.ID); code != 0 || !strings.Contains(out, "Cancelled.") {
		t.Fatalf("cancel: %d\n%s%s", code, out, errOut)
	}
	waitShow(t, r, s.ID, "idle after cancel", func(x koewire.Session) bool { return client.Ready(&x) })
	if n := len(cxscript.Requests(t, log, "turn/interrupt")); n != 1 {
		t.Errorf("turn/interrupt sent %d times", n)
	}
	if n := len(cxscript.Requests(t, log, "turn/start")); n != 1 {
		t.Errorf("turn/start sent %d times before the next prompt", n)
	}
	// The engine is idle as soon as it cancels, while the text the fake
	// streamed before the interrupt may still be reaching the chat: a late
	// update of the cancelled answer would count in the next `send --wait`.
	// Wait for the whole recorded answer first.
	answers := recordedAnswers(t, "steer_interrupt")
	testutil.Eventually(t, "the cancelled answer in the chat", 10*time.Second, func() bool {
		for _, text := range answers {
			if !historyHas(t, r, s.ID, func(it koewire.ChatItem) bool { return it.Assistant != nil && it.Assistant.Text == text }) {
				return false
			}
		}
		return true
	})
	if got := waitTurn(t, sendAsync(t, r, s.ID, "pong")); got.Outcome != client.OutcomeFinished || got.Response != "echo: pong" {
		t.Errorf("turn after the cancel %+v", got)
	}
}

// recordedAnswers is the text of each answer of the session's thread the
// recording streams (its item/agentMessage/delta notifications, item by
// item).
func recordedAnswers(t *testing.T, name string) []string {
	t.Helper()
	rec, err := recordings.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	texts := map[string]string{}
	for _, m := range rec.Notifications("item/agentMessage/delta") {
		var p struct {
			ThreadID string `json:"threadId"`
			ItemID   string `json:"itemId"`
			Delta    string `json:"delta"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.ThreadID != recordings.Thread {
			continue
		}
		if _, ok := texts[p.ItemID]; !ok {
			order = append(order, p.ItemID)
		}
		texts[p.ItemID] += p.Delta
	}
	if len(order) == 0 {
		t.Fatalf("recording %s streams no answer", name)
	}
	out := make([]string, len(order))
	for i, id := range order {
		out[i] = texts[id]
	}
	return out
}

// TestClientCodexUnavailable: an engine without a usable codex (not
// installed, or older than the minimum: the provider is not offered)
// refuses a Codex session with an error that says so, and creates nothing.
func TestClientCodexUnavailable(t *testing.T) {
	r := startServeWith(t, script.Script{})
	clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	code, out, errOut := r.clientCLI(t, "session", "create", "Proyecto", "--name", "cx-none", "--provider", "codex")
	if code == 0 || !strings.Contains(errOut, "codex") {
		t.Fatalf("session create codex without it: %d\n%s%s", code, out, errOut)
	}
	if list := clientJSON[[]koewire.Session](t, r, "sessions"); slices.ContainsFunc(list, func(x koewire.Session) bool { return x.Name == "cx-none" }) {
		t.Errorf("a session was created: %+v", list)
	}
}
