// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"encoding/json"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// waitState waits until the session is in state with a wait of kind (""
// = no wait) and returns it.
func (f *blockFixture) waitState(t *testing.T, state koewire.SessionState, kind koewire.SessionWaitKind) koewire.Session {
	t.Helper()
	var s koewire.Session
	testutil.Eventually(t, string(state)+" "+string(kind), 10*time.Second, func() bool {
		s, _ = f.m.Session(f.id)
		if s.State == nil || *s.State != state {
			return false
		}
		if kind == "" {
			return s.WaitingFor == nil
		}
		return s.WaitingFor != nil && s.WaitingFor.Kind == kind
	})
	return s
}

// A permission the agent's auto mode allows: Claude Code's provider closes
// the request (EvPermissionResolved, granted) when the CLI reports it goes
// on, before the call ends (claudecode testdata/programstatus/auto-approved).
// The session leaves permission for working then, with nothing pending.
func TestAutoModeAllowedPermissionLeavesPermission(t *testing.T) {
	f := newBlockFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "toolu_auto"})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Signal: provider.SignalHook, Tool: "Bash",
		ToolUseID: "toolu_auto", ToolCallID: "toolu_auto", Permission: texts.PermissionRun("sleep 30 && touch made-by-test-4.txt")})
	s := f.waitState(t, koewire.SessionStateWaitingForUser, koewire.SessionWaitKindPermission)
	if s.WaitingFor.Signal != koewire.WaitSignalHook {
		t.Errorf("signal %q, want hook", s.WaitingFor.Signal)
	}
	// The CLI's working report: the call runs, its PostToolUse comes later.
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "toolu_auto", Resolution: provider.PermissionGranted})
	s = f.waitState(t, koewire.SessionStateWorking, "")
	if s.PendingPermission != nil {
		t.Errorf("pending permission %+v after the auto mode allowed it", s.PendingPermission)
	}
}

// An AskUserQuestion the CLI asks with no PermissionRequest (a mode that
// skips its permission prompts): the provider opens it from the CLI's
// blocked report of kind question, with the question of the call's
// PreToolUse and signal protocol (claudecode
// testdata/programstatus/question-no-request). The session waits for the
// user on a question, not working, until it is answered.
func TestQuestionWithoutRequestIsAQuestion(t *testing.T) {
	f := newBlockFixture(t)
	input := json.RawMessage(`[{"question":"Which fruit do you prefer, apple or pear?","header":"Fruit","options":[{"label":"Apple","description":"Crisp and sweet or tart"},{"label":"Pear","description":"Soft, juicy and mellow"}],"multiSelect":false}]`)
	q := provider.ParseQuestions(input)
	if q == nil {
		t.Fatal("the recorded question does not parse")
	}
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: provider.QuestionTool, ToolUseID: "toolu_ask"})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Signal: provider.SignalProtocol, Tool: provider.QuestionTool,
		ToolUseID: "toolu_ask", ToolCallID: "toolu_ask", Question: q})
	s := f.waitState(t, koewire.SessionStateWaitingForUser, koewire.SessionWaitKindQuestion)
	if s.WaitingFor.Signal != koewire.WaitSignalProtocol {
		t.Errorf("signal %q, want protocol", s.WaitingFor.Signal)
	}
	if s.PendingPermission == nil || s.PendingPermission.Question == nil {
		t.Fatalf("pending %+v, want the question", s.PendingPermission)
	}
	// Answered in the terminal: the CLI goes on.
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "toolu_ask", Resolution: provider.PermissionGranted})
	f.waitState(t, koewire.SessionStateWorking, "")
}
