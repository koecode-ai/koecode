// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/hooktest"
)

// The hooks that fill the gaps of a turn: PostToolBatch, Elicitation and
// ElicitationResult, StopFailure and a manual PostCompact. The manual
// /compact is a recording of the real CLI (testdata/interrupt/compact-done,
// 2.1.337). The others could not be made to happen in an unattended run (an
// auto-mode denial with no PermissionDenied, an MCP server that elicits, a
// rate-limit or authentication failure), so their bodies follow the hooks
// reference's shapes.

// hookSession is a session fed hooks by onHook, and upTo the events it
// emitted since the previous call.
func hookSession(t *testing.T) (*session, func() []provider.Event) {
	t.Helper()
	s := newSession(provider.SessionConfig{SessionID: "s"}, Options{Typing: fastTyping()})
	s.Route = bareRoute(t)
	var (
		mu  sync.Mutex
		all []provider.Event
	)
	go func() {
		for ev := range s.Queue.Out() {
			mu.Lock()
			all = append(all, ev)
			mu.Unlock()
		}
	}()
	from, n := 0, 0
	return s, func() []provider.Event {
		t.Helper()
		n++
		mark := "mark-" + string(rune('a'+n))
		s.Queue.Push(provider.Event{Text: mark})
		var out []provider.Event
		testutil.Eventually(t, mark, 5*time.Second, func() bool {
			mu.Lock()
			defer mu.Unlock()
			for i := from; i < len(all); i++ {
				if all[i].Kind == 0 && all[i].Text == mark {
					out = append([]provider.Event(nil), all[from:i]...)
					from = i + 1
					return true
				}
			}
			return false
		})
		return out
	}
}

// A request of a batch's call that no PostToolUse, PostToolUseFailure or
// PermissionDenied closed is closed by the batch's PostToolBatch, with no
// outcome known; one another hook closed already is not reported again.
func TestPostToolBatchClosesUnclosedRequests(t *testing.T) {
	s, upTo := hookSession(t)
	for _, b := range []string{
		`{"session_id":"a","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"rm -rf build"},"tool_use_id":"T1"}`,
		`{"session_id":"a","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`,
		`{"session_id":"a","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"},"tool_use_id":"T2"}`,
		`{"session_id":"a","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"ls"}}`,
	} {
		s.OnHook(hooktest.Parse(t, b))
	}
	if asked := ofKind(upTo(), provider.EvPermissionRequested); len(asked) != 2 {
		t.Fatalf("requests asked = %+v", asked)
	}
	s.OnHook(hooktest.Parse(t, `{"session_id":"a","hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"ls"},"tool_use_id":"T2","tool_response":{}}`))
	if got := ofKind(upTo(), provider.EvPermissionResolved); len(got) != 1 || got[0].ToolUseID != "T2" || got[0].Resolution != provider.PermissionGranted {
		t.Fatalf("PostToolUse closed %+v", got)
	}
	s.OnHook(hooktest.Parse(t, `{"session_id":"a","hook_event_name":"PostToolBatch","tool_calls":[{"tool_name":"Bash","tool_use_id":"T1"},{"tool_name":"Bash","tool_use_id":"T2"}]}`))
	got := ofKind(upTo(), provider.EvPermissionResolved)
	if len(got) != 1 || got[0].ToolUseID != "T1" || got[0].Resolution != provider.PermissionClosed || got[0].HookName != "PostToolBatch" {
		t.Fatalf("PostToolBatch closed %+v, want T1 closed", got)
	}
	if s.Requests.Prompting() {
		t.Fatal("a request is still open")
	}
}

// An MCP server's elicitation is a wait of the hook's, apart from the
// CLI's dialogs: a blocked report while it shows is explained by it, and
// its result, the turn's end or the conversation's closes it.
func TestElicitationWait(t *testing.T) {
	s, upTo := hookSession(t)
	s.dialogs.sessionStarted()
	open := `{"session_id":"a","hook_event_name":"Elicitation","mcp_server_name":"deploy","message":"Which environment?","mode":"form"}`
	s.OnHook(hooktest.Parse(t, open))
	evs := ofKind(upTo(), provider.EvElicitation)
	if len(evs) != 1 || !evs[0].Held || evs[0].Signal != provider.SignalHook || evs[0].Source != "deploy" {
		t.Fatalf("Elicitation gave %+v", evs)
	}
	if d, held := s.blockedBy(term.ProgramStatus{State: term.StatusBlocked}); d != provider.DialogNone || held {
		t.Fatalf("a blocked report during the elicitation reads as dialog %v, held %v", d, held)
	}
	s.OnHook(hooktest.Parse(t, `{"session_id":"a","hook_event_name":"ElicitationResult","mcp_server_name":"deploy","action":"accept"}`))
	evs = ofKind(upTo(), provider.EvElicitation)
	if len(evs) != 1 || evs[0].Held {
		t.Fatalf("ElicitationResult gave %+v", evs)
	}
	if d, _ := s.blockedBy(term.ProgramStatus{State: term.StatusBlocked}); d != provider.DialogOther {
		t.Fatalf("after the result a blocked report reads as %v", d)
	}
	for _, end := range []string{"Stop", "StopFailure", "SessionEnd"} {
		s.OnHook(hooktest.Parse(t, open))
		s.OnHook(hooktest.Parse(t, `{"session_id":"a","hook_event_name":"`+end+`"}`))
		upTo()
		if s.elicitation.Load() {
			t.Errorf("%s left the elicitation open", end)
		}
	}
}

// StopFailure ends the turn as failed, with the CLI's error.
func TestStopFailureEndsTheTurnFailed(t *testing.T) {
	s, upTo := hookSession(t)
	s.OnHook(hooktest.Parse(t, `{"session_id":"a","hook_event_name":"StopFailure","error":"rate_limit","last_assistant_message":"API Error: Rate limit reached"}`))
	evs := upTo()
	ends := ofKind(evs, provider.EvProcessingFinished)
	if len(ends) != 1 || ends[0].Failure != "rate_limit" {
		t.Fatalf("StopFailure ended with %+v", ends)
	}
	if r := ofKind(evs, provider.EvResponse); len(r) != 1 {
		t.Fatalf("its message = %+v", r)
	}
	s.OnHook(hooktest.Parse(t, `{"session_id":"a","hook_event_name":"StopFailure"}`))
	if ends := ofKind(upTo(), provider.EvProcessingFinished); len(ends) != 1 || ends[0].Failure != "unknown" {
		t.Fatalf("StopFailure with no error ended with %+v", ends)
	}
	s.OnHook(hooktest.Parse(t, `{"session_id":"a","hook_event_name":"Stop"}`))
	if ends := ofKind(upTo(), provider.EvProcessingFinished); len(ends) != 1 || ends[0].Failure != "" {
		t.Fatalf("Stop ended with %+v", ends)
	}
}

// A /compact run to its end on the real CLI (2.1.337): PreCompact and
// PostCompact, both trigger manual, and no Stop. The compaction ends with
// the PostCompact, and no turn is left open or dropped.
func TestRecordedManualCompactEnds(t *testing.T) {
	r := replayInterrupt(t, "compact-done")
	var manual int
	for _, e := range r.entries {
		var ev tuihooks.HookEvent
		if e.Hook == "PreCompact" || e.Hook == "PostCompact" {
			if err := json.Unmarshal(e.Body, &ev); err != nil {
				t.Fatal(err)
			}
			if ev.Trigger == "manual" {
				manual++
			}
		}
	}
	if manual != 2 {
		t.Fatalf("manual PreCompact and PostCompact = %d, want 2", manual)
	}
	evs := r.all()
	var started, finished int
	for _, ev := range evs {
		switch ev.Kind {
		case provider.EvCompactingStarted:
			started++
		case provider.EvCompactingFinished:
			if started == 0 {
				t.Fatal("the compaction finished before it started")
			}
			finished++
		case provider.EvTurnInterrupted:
			t.Fatalf("the /compact was taken as interrupted: %+v", ev)
		}
	}
	if started != 1 || finished == 0 {
		t.Fatalf("compactions started %d, finished %d", started, finished)
	}
	if n := len(ofKind(evs, provider.EvProcessingFinished)); n != 1 {
		t.Fatalf("turn ends = %d, want 1 (the first prompt's)", n)
	}
}

// The same /compact sent by a client: the engine types it for a prompt,
// which opens a turn in the session, and the CLI sends neither a
// UserPromptSubmit nor a Stop for it. Its manual PreCompact reports it
// taken and its manual PostCompact ends its turn, after the compaction's
// end, so the session does not stay working (seen with a real 2.1.333).
func TestRecordedManualCompactTypedByEngineEndsItsTurn(t *testing.T) {
	r := replayRecording(t, "compact-done", func(recordedEntry) bool { return true }, engineTypes)
	evs := r.all()
	taken, compactStart, compactEnd, lastEnd := -1, -1, -1, -1
	ends := 0
	for i, ev := range evs {
		switch ev.Kind {
		case provider.EvPromptSubmitted:
			if ev.Text == "/compact" {
				taken = i
			}
		case provider.EvCompactingStarted:
			if compactStart < 0 {
				compactStart = i
			}
		case provider.EvCompactingFinished:
			compactEnd = i
		case provider.EvProcessingFinished:
			ends++
			lastEnd = i
		case provider.EvTurnInterrupted, provider.EvPromptFailed:
			t.Fatalf("the /compact did not end as finished: %+v", ev)
		}
	}
	if taken < 0 || compactStart < 0 || taken > compactStart {
		t.Fatalf("/compact taken at %d, compaction started at %d", taken, compactStart)
	}
	if ends != 2 || lastEnd < compactEnd {
		t.Fatalf("turn ends = %d (last at %d, compaction's end at %d), want the prompt's and the /compact's after it", ends, lastEnd, compactEnd)
	}
}

// The terminal's blocked report can arrive after the engine answered the
// hook. Until the CLI returns to rest the call still explains that report.
func TestBlockedAfterPermissionAnswer(t *testing.T) {
	s, _ := hookSession(t)
	defer s.Queue.Close()
	s.dialogs.sessionStarted()
	s.OnHook(hooktest.Parse(t, `{"session_id":"a","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"},"tool_use_id":"T1"}`))
	s.OnHook(hooktest.Parse(t, `{"session_id":"a","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"ls"}}`))
	s.Requests.Typing("T1")
	s.Requests.Answered("T1")
	report := term.ProgramStatus{State: term.StatusBlocked, Kind: "permission"}
	s.Requests.Shown()
	if d, held := s.blockedBy(report); d != provider.DialogNone || held {
		t.Fatalf("answered permission reported as dialog %v, held %v", d, held)
	}
	s.Requests.Settle()
	if _, held := s.blockedBy(report); !held {
		t.Fatal("a previous call masked a held message at rest")
	}
}
