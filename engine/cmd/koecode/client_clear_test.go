// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// session.clear end to end, against `koecode serve` running fakeclaude:
// the agent gets /clear typed and starts a new conversation in the same
// process, the chat shows context_cleared, and the session is not
// restarted.

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// fakeStarts are the «start …» lines of the fake's log: one per process.
var fakeStarts = regexp.MustCompile(`(?m) start --(session-id|resume) `)

func TestClientClearSession(t *testing.T) {
	r := startServe(t, script.Script{})
	clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	s := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "s1")
	waitState(t, r, s.ID, "ready")
	if turn := clientJSON[client.Turn](t, r, "send", "s1", "antes", "--wait"); turn.Outcome != client.OutcomeFinished {
		t.Fatalf("turn before the clear %+v", turn)
	}
	old := agentID(t, r, s.ID)
	if old == "" {
		t.Fatal("no agent session id before the clear")
	}

	if code, out, errOut := r.clientCLI(t, "clear", "s1"); code != 0 || !strings.Contains(out, "cleared") {
		t.Fatalf("clear: %d\n%s%s", code, out, errOut)
	}
	// The agent's own /clear: a new conversation, adopted by the session.
	var cleared string
	testutil.Eventually(t, "the session on the agent's new conversation", 20*time.Second, func() bool {
		cleared = agentID(t, r, s.ID)
		return cleared != old && cleared != ""
	})
	log := fakeLog(t, r)
	if !strings.Contains(log, "clear "+old+" pid ") || !strings.Contains(log, "cleared "+cleared) {
		t.Fatalf("the fake got no /clear (want %s → %s):\n%s", old, cleared, log)
	}
	// Not a restart: the same process, never signalled, never resumed.
	if n := len(fakeStarts.FindAllString(log, -1)); n != 1 || strings.Contains(log, "signal ") {
		t.Fatalf("the agent was restarted (%d starts):\n%s", n, log)
	}
	if !hasStatus(t, r, s.ID, koewire.ChatStatusCodeContextCleared) {
		t.Fatal("no context_cleared item in the chat")
	}
	// No prompt either: /clear is no turn and no user item.
	for _, it := range clientJSON[koewire.ChatHistoryResult](t, r, "history", s.ID).Items {
		if it.User != nil && strings.Contains(it.User.Text, "/clear") {
			t.Fatalf("/clear shows as a prompt: %+v", it)
		}
	}
	waitState(t, r, s.ID, "ready")

	// The agent goes on in the new conversation.
	if turn := clientJSON[client.Turn](t, r, "send", "s1", "después", "--wait"); turn.Outcome != client.OutcomeFinished || turn.Response != "Received: después" {
		t.Fatalf("turn after the clear %+v", turn)
	}

	// A stopped session is started (resuming its conversation) and then
	// cleared.
	if code, out, errOut := r.clientCLI(t, "close", "s1"); code != 0 {
		t.Fatalf("close: %d\n%s%s", code, out, errOut)
	}
	if code, out, errOut := r.clientCLI(t, "clear", "s1"); code != 0 {
		t.Fatalf("clear of a stopped session: %d\n%s%s", code, out, errOut)
	}
	testutil.Eventually(t, "the stopped session started and cleared", 20*time.Second, func() bool {
		id := agentID(t, r, s.ID)
		return id != cleared && id != "" && strings.Contains(fakeLog(t, r), "clear "+cleared+" pid ")
	})
	if n := len(fakeStarts.FindAllString(fakeLog(t, r), -1)); n != 2 {
		t.Fatalf("%d starts, want 2 (one resume):\n%s", n, fakeLog(t, r))
	}
}

// agentID is the session's agent_session_id in the session list.
func agentID(t *testing.T, r *serveRun, id string) string {
	t.Helper()
	for _, s := range clientJSON[[]koewire.Session](t, r, "sessions") {
		if s.ID == id {
			return client.Deref(s.AgentSessionID)
		}
	}
	t.Fatalf("no session %s", id)
	return ""
}

// hasStatus tells whether the session's chat holds a status item of code.
func hasStatus(t *testing.T, r *serveRun, id string, code koewire.ChatStatusCode) bool {
	t.Helper()
	for _, it := range clientJSON[koewire.ChatHistoryResult](t, r, "history", id).Items {
		if it.Status != nil && it.Status.Code == code {
			return true
		}
	}
	return false
}

func fakeLog(t *testing.T, r *serveRun) string {
	t.Helper()
	b, err := os.ReadFile(r.fake.Log)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
