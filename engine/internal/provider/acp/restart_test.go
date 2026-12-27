// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/testbin"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// testBound is the cancel bound of the restart tests: short, as the agent
// ignores the cancel and the test waits it out.
const testBound = 50 * time.Millisecond

// ignoringAgent is an agent that does not stop when asked: the turn of a
// prompt holding "go" (stuckTurn) never ends; any other prompt is echoed.
var ignoringAgent = script.Script{IgnoreCancel: true, Turns: []script.Turn{{When: "go", Steps: stuckTurn.Steps}}}

// stuckSession opens a session of sc with the cancel bound, prompts "go"
// and waits for its permission request; the cancel is the test's.
func stuckSession(t *testing.T, sc script.Script, bound time.Duration) (*rig, *session) {
	t.Helper()
	r := newRig(t, sc)
	r.p.opts.CancelBound = bound
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvPermissionRequested)
	return r, s
}

// isRestartLine tells whether ev is the status line of a restart.
func isRestartLine(ev provider.Event) bool {
	return ev.Kind == provider.EvNotification && ev.Source == provider.StatusLineSource && ev.Error.Code == RestartedText("Fake").Code
}

// untilRestarted is the events up to the restart's status line; it fails
// the test on an error item before it, or an EvStarted but /clear's.
func untilRestarted(t *testing.T, s *session) []provider.Event {
	t.Helper()
	var out []provider.Event
	for {
		ev := nextEvent(t, s)
		out = append(out, ev)
		switch {
		case isRestartLine(ev):
			return out
		case ev.Kind == provider.EvFailed, ev.Kind == provider.EvStarted && ev.Source != provider.SourceClear:
			t.Fatalf("%v before the restart's status line: %+v", ev.Kind, out)
		}
	}
}

// nextEvent is the session's next event, waiting up to 10 s.
func nextEvent(t *testing.T, s *session) provider.Event {
	t.Helper()
	select {
	case ev, ok := <-s.Events():
		if !ok {
			t.Fatal("events closed")
		}
		return ev
	case <-time.After(10 * time.Second):
		t.Fatal("no event")
	}
	return provider.Event{}
}

// pids is the processes that read a request of method, in order.
func pids(t *testing.T, r *rig, method string) []int {
	t.Helper()
	var out []int
	for _, rec := range script.ReadLog(t, r.log) {
		if rec.Decode().Method == method {
			out = append(out, rec.PID)
		}
	}
	return out
}

// kinds is the kinds of evs, in order.
func kinds(evs []provider.Event) []provider.EventKind {
	var out []provider.EventKind
	for _, ev := range evs {
		out = append(out, ev.Kind)
	}
	return out
}

// TestRestartAfterCancelBound: an agent that ignores the cancel
// has, once the bound passes, its open permission closed, its open reply
// handed and its turn ended as cancelled; then it is stopped and started
// again on the same conversation (session/resume by the new process), a
// status line says so, and the next prompt is answered by the new
// process. Nothing reports a new conversation.
func TestRestartAfterCancelBound(t *testing.T) {
	r, s := stuckSession(t, ignoringAgent, testBound)
	conv := s.AgentSessionID()
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	evs := untilRestarted(t, s)
	want := []provider.EventKind{provider.EvPermissionResolved, provider.EvResponse, provider.EvProcessingFinished, provider.EvNotification}
	if got := kinds(evs); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	if evs[1].Text != "working" {
		t.Errorf("reply handed %q, want the open one", evs[1].Text)
	}
	if end := evs[2]; end.Reason != string(protocol.StopReasonCancelled) || end.AgentSessionID != conv {
		t.Errorf("end %+v, want the cancelled reason on %s", end, conv)
	}
	if s.AgentSessionID() != conv {
		t.Errorf("the session follows %s after the restart, want %s", s.AgentSessionID(), conv)
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range until(t, s, provider.EvProcessingFinished) {
		if ev.Kind == provider.EvResponse && ev.Text != "echo: again" {
			t.Errorf("reply %q, want the echo", ev.Text)
		}
	}
	init := pids(t, r, protocol.MethodInitialize)
	if len(init) != 2 || init[0] == init[1] {
		t.Fatalf("initialize read by %v, want two processes", init)
	}
	resumed := pids(t, r, protocol.MethodSessionResume)
	if len(resumed) != 1 || resumed[0] != init[1] {
		t.Fatalf("session/resume read by %v, want the new process %d", resumed, init[1])
	}
	if got := r.params(protocol.MethodSessionResume, 0)["sessionId"]; got != conv {
		t.Errorf("resumed %v, want %s", got, conv)
	}
	prompts := pids(t, r, protocol.MethodSessionPrompt)
	if len(prompts) != 2 || prompts[0] != init[0] || prompts[1] != init[1] {
		t.Errorf("session/prompt read by %v, want the first process, then the new one", prompts)
	}
	if n := len(script.Requests(t, r.log, protocol.MethodSessionNew)); n != 1 {
		t.Errorf("%d session/new, want 1: the conversation is reopened", n)
	}
}

// TestNoRestartWhenAnsweredInBound: an agent that ends the
// cancelled turn within the bound is not restarted: no status line, and
// the next prompt is answered by the same process.
func TestNoRestartWhenAnsweredInBound(t *testing.T) {
	r, s := stuckSession(t, script.Script{Turns: []script.Turn{{When: "go", Steps: stuckTurn.Steps}}}, 0)
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvTurnInterrupted)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	evs = append(evs, until(t, s, provider.EvProcessingFinished)...)
	for _, ev := range evs {
		if isRestartLine(ev) {
			t.Errorf("a restart's status line: %+v", ev)
		}
	}
	if init := pids(t, r, protocol.MethodInitialize); len(init) != 1 {
		t.Errorf("initialize read by %v, want one process", init)
	}
}

// TestRestartIsNotAnExit: the restart is not the agent ending by
// itself: no agent_server_exited item, Done stays open, and what the old
// process sends from its retirement on reaches nothing.
func TestRestartIsNotAnExit(t *testing.T) {
	_, s := stuckSession(t, ignoringAgent, testBound)
	s.mu.Lock()
	oldRetired := s.retired
	s.mu.Unlock()
	old := serverHandler{s: s, retired: oldRetired}
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	untilRestarted(t, s)
	// What the old process would write now: a reply chunk of the
	// conversation the session follows.
	late, err := json.Marshal(map[string]any{"sessionId": s.AgentSessionID(), "update": map[string]any{
		"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "late"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	old.Notification(context.Background(), protocol.MethodSessionUpdate, late)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range until(t, s, provider.EvProcessingFinished) {
		if ev.Kind == provider.EvResponse && ev.Text != "echo: again" {
			t.Errorf("reply %q after the restart, want the echo only", ev.Text)
		}
		if ev.Kind == provider.EvFailed {
			t.Errorf("an error item: %+v", ev)
		}
	}
	select {
	case <-s.Done():
		t.Fatal("Done closed by the restart")
	default:
	}
}

// TestExitDuringBoundNotRestarted: an agent that exits by itself
// while the bound runs is reported as an agent that ended (its watcher:
// agent_server_exited, then Done), and is not restarted.
func TestExitDuringBoundNotRestarted(t *testing.T) {
	// The cancel answers the permission cancelled, which this agent goes
	// past (IgnoreCancel) to exit.
	steps := []script.Step{stuckTurn.Steps[0], stuckTurn.Steps[1], {Exit: script.Int(3)}}
	r, s := stuckSession(t, script.Script{IgnoreCancel: true, Turns: []script.Turn{{When: "go", Steps: steps}}}, 10*time.Second)
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvFailed)
	if code := evs[len(evs)-1].Error.Code; code != texts.AgentServerExited("Fake", 3).Code {
		t.Errorf("error %q, want the agent's exit", code)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done not closed")
	}
	for _, ev := range evs {
		if isRestartLine(ev) {
			t.Errorf("a restart's status line: %+v", ev)
		}
	}
	if init := pids(t, r, protocol.MethodInitialize); len(init) != 1 {
		t.Errorf("initialize read by %v, want one process", init)
	}
}

// TestRestartFails: a restart whose new process cannot start, or
// cannot reopen the conversation, fails the session with that start
// error, once (one error item, then Done), and is not retried.
func TestRestartFails(t *testing.T) {
	t.Run("start", func(t *testing.T) {
		// The agent's command is a copy of the fake, gone from its path
		// once the first process started: moved away, as Windows lets a
		// running program be moved but not removed.
		r := newRig(t, ignoringAgent)
		r.p.opts.CancelBound = testBound
		fake, err := os.ReadFile(script.Build(t))
		if err != nil {
			t.Fatal(err)
		}
		agent := filepath.Join(r.Base, testbin.ExeName("agent"))
		if err := os.WriteFile(agent, fake, 0o700); err != nil {
			t.Fatal(err)
		}
		r.command = agent
		s := r.mustOpen(provider.SessionConfig{})
		until(t, s, provider.EvStarted)
		if err := os.Rename(agent, filepath.Join(r.Base, "moved")); err != nil {
			t.Fatal(err)
		}
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
			t.Fatal(err)
		}
		until(t, s, provider.EvPermissionRequested)
		if err := s.Cancel(context.Background()); err != nil {
			t.Fatal(err)
		}
		checkRestartFailed(t, s, texts.AgentStartFailed("Fake", "").Code)
		if init := pids(t, r, protocol.MethodInitialize); len(init) != 1 {
			t.Errorf("initialize read by %v, want the first process only", init)
		}
	})
	t.Run("reopen", func(t *testing.T) {
		r, s := stuckSession(t, ignoringAgent, testBound)
		// The new process reads this script: it refuses to resume.
		broken := ignoringAgent
		broken.Answers = map[string]script.Answer{protocol.MethodSessionResume: {Error: &script.Error{Code: -32603, Message: "broken"}}}
		script.Write(t, r.Base, broken)
		if err := s.Cancel(context.Background()); err != nil {
			t.Fatal(err)
		}
		checkRestartFailed(t, s, texts.AgentStartFailed("Fake", "").Code)
		if init := pids(t, r, protocol.MethodInitialize); len(init) != 2 {
			t.Errorf("initialize read by %v, want two processes, no third", init)
		}
	})
}

// checkRestartFailed waits for the end of the failed restart: the turn's
// cancelled end, then one error item of code, then Done, and nothing
// else.
func checkRestartFailed(t *testing.T, s *session, code string) {
	t.Helper()
	until(t, s, provider.EvProcessingFinished)
	evs := until(t, s, provider.EvFailed)
	if got := evs[len(evs)-1].Error.Code; got != code {
		t.Errorf("error %q (%s), want %q", got, evs[len(evs)-1].Error.Text, code)
	}
	for _, ev := range evs {
		if isRestartLine(ev) || ev.Kind == provider.EvStarted {
			t.Errorf("%v of a restart that failed: %+v", ev.Kind, ev)
		}
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done not closed")
	}
	select {
	case ev, ok := <-s.Events():
		if ok {
			t.Errorf("an event after the failure: %+v", ev)
		}
	case <-time.After(200 * time.Millisecond):
	}
}

// TestPromptDuringRestartBusy: while the agent restarts, a
// prompt is refused busy (the engine keeps it) and reaches no process,
// and a cancel finds no turn; once the restart's status line came, the
// prompt goes to the new process. The test holds the restart after the
// turn's end by holding the conversation lock it takes next.
func TestPromptDuringRestartBusy(t *testing.T) {
	r, s := stuckSession(t, ignoringAgent, testBound)
	s.convMu.Lock()
	held := true
	defer func() {
		if held {
			s.convMu.Unlock()
		}
	}()
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	for _, text := range []string{"again", provider.ClearCommand} {
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: text}); !errors.Is(err, provider.ErrBusy) {
			t.Errorf("%q during the restart: %v, want busy", text, err)
		}
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "again", NewTurn: true}); !errors.Is(err, provider.ErrBusy) {
		t.Errorf("a new turn during the restart: %v, want busy", err)
	}
	if err := s.Cancel(context.Background()); !errors.Is(err, provider.ErrNoTurn) {
		t.Errorf("cancel during the restart: %v, want no turn", err)
	}
	s.convMu.Unlock()
	held = false
	untilRestarted(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	init := pids(t, r, protocol.MethodInitialize)
	if prompts := pids(t, r, protocol.MethodSessionPrompt); len(init) != 2 || len(prompts) != 2 || prompts[0] != init[0] || prompts[1] != init[1] {
		t.Errorf("session/prompt read by %v (processes %v), want the first process's turn, then the new one once", prompts, init)
	}
	if n := len(script.Requests(t, r.log, protocol.MethodSessionNew)); n != 1 {
		t.Errorf("%d session/new, want 1: the refused /clear went nowhere", n)
	}
}

// TestClearDuringBoundReopensNew: a /clear while the bound runs starts a
// new conversation in the old process; the restart then reopens that one,
// the conversation the session follows.
func TestClearDuringBoundReopensNew(t *testing.T) {
	r, s := stuckSession(t, ignoringAgent, 2*time.Second)
	old := s.AgentSessionID()
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: provider.ClearCommand}); err != nil {
		t.Fatal(err)
	}
	conv := s.AgentSessionID()
	if conv == old || conv == "" {
		t.Fatalf("the session follows %q after /clear, want a new conversation", conv)
	}
	untilRestarted(t, s)
	if s.AgentSessionID() != conv {
		t.Errorf("the session follows %s after the restart, want %s", s.AgentSessionID(), conv)
	}
	if got := r.params(protocol.MethodSessionResume, 0)["sessionId"]; got != conv {
		t.Errorf("resumed %v, want the new conversation %s", got, conv)
	}
}
