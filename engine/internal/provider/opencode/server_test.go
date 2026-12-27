// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/fakeopencode/recordings"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// TestServerDeathFails: a server that dies ends the session with
// an error, as a `claude` that exits: EvFailed with the exit status, then
// Done. It dies of SIGTERM (providertest.KillOutside; on Windows an exit
// code that is not the engine's kill's): its status is set before its
// connections close, so the engine's kill on the connection's end cannot
// change it. An outside SIGKILL would read as a lost connection whenever
// the connection's end is seen first (agentkit's serverOutcome).
func TestServerDeathFails(t *testing.T) {
	r := newRig(t)
	s, err := r.open("S1", provider.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	providertest.NextEvent(t, s)
	providertest.KillOutside(t, s.srv.Proc.Pid())
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done not closed after the server died")
	}
	ev := providertest.NextEvent(t, s)
	if ev.Kind != provider.EvFailed || ev.Error.Code != "agent_server_exited" || !strings.Contains(ev.Error.Text, "The OpenCode server ended") || ev.AgentSessionID != s.AgentSessionID() {
		t.Fatalf("event of the dead server %+v", ev)
	}
	select {
	case ev := <-s.Events():
		t.Fatalf("an event more: %+v", ev)
	case <-time.After(300 * time.Millisecond):
	}
}

// TestResumeAfterRestart: after the engine restarts (a new
// process host and provider, the same state and data folders), reopening
// the session starts another server with the same config, resumes the
// saved OpenCode session and gives its history.
func TestResumeAfterRestart(t *testing.T) {
	d := drive(t, "text")
	ctx := testutil.Context(t, 20*time.Second)
	before, err := d.s.History(ctx)
	if err != nil || len(before) == 0 {
		t.Fatalf("history before the restart: %v %v", before, err)
	}
	cfg1 := script.ReadConfig(t, d.r.log)
	pid1 := d.s.srv.Proc.Pid()
	if err := d.s.Close(); err != nil {
		t.Fatal(err)
	}

	r := d.r
	r.Procs = host.New(host.Config{Grace: 300 * time.Millisecond})
	r.p = New(r.p.Opts)
	s, err := r.open("S-ctl-text", provider.SessionConfig{AgentSessionID: d.id})
	if err != nil {
		t.Fatal(err)
	}
	if ev := providertest.NextEvent(t, s); ev.Kind != provider.EvStarted || ev.Source != provider.SourceResume || ev.AgentSessionID != d.id {
		t.Fatalf("after the restart: %+v", ev)
	}
	if pid := s.srv.Proc.Pid(); pid == pid1 {
		t.Fatal("the same server after the restart")
	}
	if a, b := string(cfg1), string(script.ReadConfig(t, r.log)); a != b {
		t.Errorf("config after the restart:\n%s\nwas:\n%s", b, a)
	}
	after, err := s.History(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("history after the restart has %d items, before %d", len(after), len(before))
	}
	for i := range before {
		b, a := before[i], after[i]
		if a.Kind != b.Kind || a.SessionID != b.SessionID || a.Ts != b.Ts {
			t.Errorf("item %d: %+v, was %+v", i, a, b)
		}
		// The client's id of a prompt lives as long as the engine's run,
		// as Claude Code's: after it the prompt is named by OpenCode's id.
		if a.User == nil && a.ID != b.ID || a.User != nil && a.User.Text != b.User.Text {
			t.Errorf("item %d: %+v, was %+v", i, a, b)
		}
	}
}

// TestMCPIdentifiesItsSession: the `koecode mcp` a session's
// server starts is known by its ancestry as that session, not another.
func TestMCPIdentifiesItsSession(t *testing.T) {
	r := newRig(t)
	pids := map[string]int{}
	for _, id := range []string{"S-one", "S-two"} {
		pidFile := filepath.Join(t.TempDir(), "mcp.pid")
		_, err := r.open(id, provider.SessionConfig{
			KoeCodeMCP: &provider.MCPServer{Command: fakecli.Write(t, filepath.Join(t.TempDir(), "mcp"), fakecli.Spec{Pid: pidFile, SleepMS: 300_000})},
		})
		if err != nil {
			t.Fatal(err)
		}
		pids[id] = testutil.ReadPid(t, pidFile, 5*time.Second)
	}
	for id, pid := range pids {
		owner, ok := r.Procs.OwnerOf(pid)
		if !ok || owner != host.SessionOwner(id) {
			t.Errorf("mcp of %s (pid %d) is %+v (%v)", id, pid, owner, ok)
		}
	}
	if _, ok := r.Procs.OwnerOf(syscall.Getpid()); ok {
		t.Error("the test itself has an owner")
	}
}

// TestChildSessionIsASubagent: a session created as a child of ours is a
// subagent, named by its agent, and its execution's end stops it; a child
// of a session not ours is not followed.
func TestChildSessionIsASubagent(t *testing.T) {
	m := newMapper(testRoot, "", nil)
	evs := m.Handle(event(t, evSessionCreated, map[string]any{"sessionID": "ses_sub", "parentID": testRoot, "agent": "general"}))
	if len(evs) != 1 || evs[0].Kind != provider.EvSubagentStarted || evs[0].SubagentID != "ses_sub" || evs[0].Source != "general" {
		t.Fatalf("child created: %+v", evs)
	}
	if evs := m.Handle(event(t, evSessionCreated, map[string]any{"sessionID": "ses_other", "parentID": "ses_unknown", "agent": "general"})); len(evs) != 0 {
		t.Fatalf("a child of another session: %+v", evs)
	}
	m.Handle(event(t, evExecutionStarted, map[string]any{"sessionID": "ses_sub"}))
	evs = m.Handle(event(t, evExecutionSucceeded, map[string]any{"sessionID": "ses_sub"}))
	if len(evs) != 1 || evs[0].Kind != provider.EvSubagentStopped || evs[0].SubagentID != "ses_sub" {
		t.Fatalf("the subagent's end: %+v", evs)
	}
}

// TestEventStreamCut: the event stream ending while the server runs is a
// lost connection. With a reply open, the reply is handed with what came,
// then agent_server_disconnected naming OpenCode, then the turn's end; the
// server is stopped, Done is closed, and no new stream is opened. A new
// session with the saved id then resumes the conversation.
func TestEventStreamCut(t *testing.T) {
	const user, reply = "msg_000000000001CutUser", "msg_000000000002CutReply"
	root := recordings.Session
	ev := func(typ string, data map[string]any) string { return string(event(t, typ, data)) }
	b := recordings.Script("A turn whose event stream is cut with a reply open.", user,
		ev(evInboxEnqueued, map[string]any{"sessionID": root, "inboxID": user, "item": map[string]any{"type": "user", "payload": map[string]any{"text": "Write."}}}),
		ev(evExecutionStarted, map[string]any{"sessionID": root}),
		ev(evInboxDelivered, map[string]any{"sessionID": root, "inboxID": user}),
		ev(evStepStarted, map[string]any{"sessionID": root, "assistantMessageID": reply, "agent": "build", "model": map[string]any{"id": "model", "providerID": "scripted"}}),
		ev(evTextStarted, map[string]any{"sessionID": root, "assistantMessageID": reply, "ordinal": 0}),
		ev(evTextDelta, map[string]any{"sessionID": root, "assistantMessageID": reply, "ordinal": 0, "delta": "Half"}),
	)
	recording := filepath.Join(t.TempDir(), "cut"+recordings.Ext)
	if err := os.WriteFile(recording, b, 0o600); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, script.EnvRecording+"="+recording)
	s, err := r.open("S-cut", provider.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if ev := providertest.NextEvent(t, s); ev.Kind != provider.EvStarted {
		t.Fatalf("first event %+v", ev)
	}
	id := s.AgentSessionID()
	ctx := testutil.Context(t, 20*time.Second)
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "Write.", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the reply's delta", 5*time.Second, func() bool {
		s.mapper.mu.Lock()
		defer s.mapper.mu.Unlock()
		return s.mapper.turn.Replies.Text(replyKey(reply, 0)) == "Half"
	})
	if err := s.srv.client.do(ctx, http.MethodPost, script.CutEventsPath, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	providertest.CheckLostEnd(t, s, "OpenCode", "Half")
	select {
	case <-s.srv.Proc.Done():
	default:
		t.Fatal("the server still runs once Done is closed")
	}
	opened := 0
	for _, req := range script.ReadLog(t, r.log) {
		if req.Method == http.MethodGet && req.Path == "/api/event" {
			opened++
		}
	}
	if opened != 1 {
		t.Fatalf("/api/event opened %d times, want 1", opened)
	}

	s2, err := r.open("S-cut-again", provider.SessionConfig{AgentSessionID: id})
	if err != nil {
		t.Fatal(err)
	}
	if ev := providertest.NextEvent(t, s2); ev.Kind != provider.EvStarted || ev.Source != provider.SourceResume || ev.AgentSessionID != id {
		t.Fatalf("reopened: %+v, want resume of %s", ev, id)
	}
}
