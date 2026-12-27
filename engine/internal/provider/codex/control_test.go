// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// /clear starts a new thread on the same server
// (thread/start with sessionStartSource clear), ends the old conversation
// and starts the new one (reason and source clear); the next prompt goes
// to the new thread and the history is the new thread's.
func TestClear(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{Model: "m"})
	old := providertest.NextEvent(t, s).AgentSessionID
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "one", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	pid := s.srv.Proc.Pid()

	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "  /clear  "}); err != nil {
		t.Fatal(err)
	}
	ended, started := providertest.NextEvent(t, s), providertest.NextEvent(t, s)
	if ended.Kind != provider.EvEnded || ended.Reason != "clear" || ended.AgentSessionID != old {
		t.Fatalf("ended %+v", ended)
	}
	if started.Kind != provider.EvStarted || started.Source != "clear" || started.AgentSessionID == "" || started.AgentSessionID == old || started.Model != "m" {
		t.Fatalf("started %+v", started)
	}
	if s.AgentSessionID() != started.AgentSessionID || s.srv.Proc.Pid() != pid {
		t.Fatalf("thread %s on server %d", s.AgentSessionID(), s.srv.Proc.Pid())
	}
	if p := r.params("thread/start", 1); p["sessionStartSource"] != "clear" || p["cwd"] != r.Cwd || p["model"] != "m" {
		t.Fatalf("thread/start %v", p)
	}
	if n := len(script.Requests(t, r.log, "turn/start")); n != 1 {
		t.Fatalf("/clear sent as a prompt (%d turn/start)", n)
	}
	if n := len(script.Requests(t, r.log, "turn/interrupt")); n != 0 {
		t.Fatalf("%d turn/interrupt without a turn", n)
	}
	items, err := s.History(context.Background())
	if err != nil || len(items) != 0 {
		t.Fatalf("history after /clear %+v %v", items, err)
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "two", MessageID: "m-2"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	if p := r.params("turn/start", 1); p["threadId"] != started.AgentSessionID {
		t.Fatalf("turn/start %v", p)
	}
	items, err = s.History(context.Background())
	if err != nil || len(items) != 2 || items[0].ID != "m-2" || items[0].User.Text != "two" {
		t.Fatalf("history %+v %v", items, err)
	}
	// Text after /clear is a prompt.
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "/clear the cache"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	if n := len(script.Requests(t, r.log, "thread/start")); n != 2 {
		t.Fatalf("%d thread/start", n)
	}
}

// The conversation /clear starts gets the engine's blocks as they are then,
// not as they were when the server started: Koe's memory reaches Codex only
// in them.
func TestClearReadsThePromptBlocksAgain(t *testing.T) {
	r := newRig(t, "")
	memory := "memory at the start"
	s := r.mustOpen("s1", provider.SessionConfig{
		PromptBlocks:        []string{memory},
		CurrentPromptBlocks: func() []string { return []string{memory} },
	})
	providertest.NextEvent(t, s)
	memory = "memory written since"
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: provider.ClearCommand}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"memory at the start", "memory written since"} {
		got, _ := r.params("thread/start", i)["developerInstructions"].(string)
		if !strings.Contains(got, want) || strings.Count(got, "memory ") != 1 {
			t.Errorf("thread/start #%d: instructions %q, want %q", i, got, want)
		}
	}
}

// Edge case: /clear during a turn with an approval open closes the
// approval (declined and reported resolved, a later answer sends
// nothing), interrupts the turn,
// ends it for the session and starts the new thread.
func TestClearDuringTurn(t *testing.T) {
	rec := writeRecording(t,
		`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
		`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"item/commandExecution/requestApproval","id":5,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"c1","startedAtMs":1,"command":"ls"}}}`,
		`{"kind":"client","message":{"id":10,"method":"turn/interrupt","params":{"threadId":"{{thread}}","turnId":"t1"}}}`,
		`{"kind":"server","message":{"id":10,"result":{}}}`,
	)
	r := newRig(t, rec)
	s := r.mustOpen("s1", provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault})
	old := providertest.NextEvent(t, s).AgentSessionID
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvPermissionRequested)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "/clear"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvStarted)
	if got := kinds(evs); !slices.Equal(got, []provider.EventKind{provider.EvPermissionResolved, provider.EvProcessingFinished, provider.EvEnded, provider.EvStarted}) {
		t.Fatalf("events %v", got)
	}
	if evs[0].ToolUseID != "c1/n:5" || evs[0].Resolution != provider.PermissionDenied {
		t.Fatalf("closed approval %+v", evs[0])
	}
	if evs[2].AgentSessionID != old || evs[3].AgentSessionID == old || evs[3].Source != "clear" {
		t.Fatalf("ended %+v started %+v", evs[2], evs[3])
	}
	if got := result(t, answer(t, r.log, "5")); got != `{"decision":"decline"}` {
		t.Fatalf("open approval answered %s", got)
	}
	if p := r.params("turn/interrupt", 0); p["turnId"] != "t1" || p["threadId"] != old {
		t.Fatalf("turn/interrupt %v", p)
	}
	methods := script.Methods(t, r.log)
	last := -1
	for k, m := range methods {
		if m == "thread/start" {
			last = k
		}
	}
	if i := slices.Index(methods, "turn/interrupt"); i < 0 || last < i {
		t.Fatalf("methods %v", methods)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: "c1"}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("late answer: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(answers(t, r.log, "5")); n != 1 {
		t.Fatalf("approval answered %d times", n)
	}
}

// /compact (text, recorded) is thread/compact/start of the
// session's thread, the text after it is dropped, and the compaction's
// item gives compacting_started then compacting_finished.
func TestCompact(t *testing.T) {
	r := newRig(t, "text")
	s := r.mustOpen("s1", provider.SessionConfig{})
	thread := providertest.NextEvent(t, s).AgentSessionID
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "ping", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "/compact keep the code word", MessageID: "m-2"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	iStart, iEnd := slices.Index(kinds(evs), provider.EvCompactingStarted), slices.Index(kinds(evs), provider.EvCompactingFinished)
	if iStart < 0 || iEnd < iStart {
		t.Fatalf("events %v", kinds(evs))
	}
	if n := len(ofKind(evs, provider.EvPromptSubmitted)); n != 0 {
		t.Fatalf("/compact reported as a prompt")
	}
	p := r.params("thread/compact/start", 0)
	if p["threadId"] != thread || len(p) != 1 {
		t.Fatalf("thread/compact/start %v", p)
	}
	if n := len(script.Requests(t, r.log, "turn/start")); n != 1 {
		t.Fatalf("/compact sent as a prompt (%d turn/start)", n)
	}
}

// Edge case: /compact while an approval is open closes it first.
func TestCompactClosesApprovals(t *testing.T) {
	rec := writeRecording(t,
		`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
		`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"item/fileChange/requestApproval","id":6,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"f1","startedAtMs":2}}}`,
	)
	r := newRig(t, rec)
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvPermissionRequested)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "/compact"}); err != nil {
		t.Fatal(err)
	}
	if got := result(t, answer(t, r.log, "6")); got != `{"decision":"decline"}` {
		t.Fatalf("open approval answered %s", got)
	}
	testutil.Eventually(t, "thread/compact/start", 5*time.Second, func() bool {
		return len(script.Requests(t, r.log, "thread/compact/start")) == 1
	})
}
