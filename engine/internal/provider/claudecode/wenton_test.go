// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// testdata/programstatus/auto-approved and question-no-request are built
// from the bodies and reports of the 2.1.332 recordings above, in the
// order the CLI was seen to send them; they were not recorded:
//
//   - auto-approved: a Bash call in the auto permission mode that the CLI
//     asks about (PermissionRequest) and its auto mode allows with nobody
//     answering: the CLI reports working, and the call's PostToolUse comes
//     30 s later, when it ends;
//   - question-no-request: an AskUserQuestion in bypassPermissions, which
//     sends no PermissionRequest: the CLI reports blocked, kind question,
//     after its PreToolUse, and working once it is answered in the
//     terminal.

// indexOf is the position of the first event f accepts, -1 when none.
func (r *statusReplay) indexOf(f func(provider.Event) bool) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.IndexFunc(r.events, f)
}

// A permission the auto mode allows closes, granted, on the CLI's working
// report that follows its blocked one, not 30 s later with the call's end.
// Without the reports the call's PostToolUse closes it.
func TestRecordedAutoModeAllowedPermissionCloses(t *testing.T) {
	const call = "toolu_01AutoModeAllowsBash00001"
	for _, withReports := range []bool{true, false} {
		r := replayStatus(t, "auto-approved", withReports)
		asked := r.of(provider.EvPermissionRequested)
		if len(asked) != 1 || asked[0].ToolUseID != call || asked[0].Signal != provider.SignalHook {
			t.Fatalf("with reports %v: requests %+v, want the Bash call's, from its hook", withReports, asked)
		}
		closed := r.of(provider.EvPermissionResolved)
		if len(closed) != 1 || closed[0].ToolUseID != call || closed[0].Resolution != provider.PermissionGranted {
			t.Fatalf("with reports %v: closed %+v, want the call's, granted, once", withReports, closed)
		}
		// Who closed it: the report (no hook) before the call ended, or
		// the call's PostToolUse.
		byHook := closed[0].HookName
		finished := r.indexOf(func(ev provider.Event) bool { return ev.Kind == provider.EvToolFinished && ev.ToolUseID == call })
		resolved := r.indexOf(func(ev provider.Event) bool { return ev.Kind == provider.EvPermissionResolved })
		switch {
		case withReports && (byHook != "" || finished >= 0 && resolved > finished):
			t.Errorf("closed by %q at %d (call ended at %d), want by the working report, before the call ended", byHook, resolved, finished)
		case !withReports && byHook != "PostToolUse":
			t.Errorf("without reports closed by %q, want PostToolUse", byHook)
		}
	}
}

// An AskUserQuestion with no PermissionRequest is a question from the
// CLI's blocked report of kind question: one request, the call's, with the
// question read from its PreToolUse and signal protocol; the working
// report after it is answered closes it. A CLI that does not report says
// nothing of it.
func TestRecordedQuestionWithoutRequest(t *testing.T) {
	const call = "toolu_01AskWithoutPermission0001"
	r := replayStatus(t, "question-no-request", true)
	asked := r.of(provider.EvPermissionRequested)
	if len(asked) != 1 {
		t.Fatalf("%d requests, want the question", len(asked))
	}
	q := asked[0]
	if q.ToolUseID != call || q.ToolCallID != call || q.Tool != provider.QuestionTool || q.Signal != provider.SignalProtocol {
		t.Fatalf("request %+v, want the AskUserQuestion call's, signal protocol", q)
	}
	if q.Question == nil || len(q.Question.Questions) != 1 || q.Question.Questions[0].Question != "Which fruit do you prefer, apple or pear?" {
		t.Fatalf("question %+v, want the call's", q.Question)
	}
	closed := r.of(provider.EvPermissionResolved)
	if len(closed) != 1 || closed[0].ToolUseID != call || closed[0].Resolution != provider.PermissionGranted {
		t.Fatalf("closed %+v, want the question, once", closed)
	}
	if got := replayStatus(t, "question-no-request", false).of(provider.EvPermissionRequested); len(got) != 0 {
		t.Fatalf("a question seen with no report: %+v", got)
	}
}

// In the default mode the CLI reports the question before its
// PermissionRequest (testdata/programstatus/permission-question): the
// report opens it and the hook opens nothing more. The Bash permission
// answered in the terminal closes on the working report.
func TestRecordedQuestionWithRequestOpensOnce(t *testing.T) {
	r := replayStatus(t, "permission-question", true)
	var questions []provider.Event
	for _, ev := range r.of(provider.EvPermissionRequested) {
		if ev.Tool == provider.QuestionTool {
			questions = append(questions, ev)
		}
	}
	if len(questions) != 1 || questions[0].ToolUseID != "toolu_010000000000000000000018" || questions[0].Question == nil {
		t.Fatalf("questions %+v, want the call's, once", questions)
	}
	bash := r.indexOf(func(ev provider.Event) bool {
		return ev.Kind == provider.EvPermissionResolved && ev.ToolUseID == "toolu_010000000000000000000017"
	})
	ran := r.indexOf(func(ev provider.Event) bool {
		return ev.Kind == provider.EvToolFinished && ev.ToolUseID == "toolu_010000000000000000000017"
	})
	if bash < 0 || ran >= 0 && bash > ran {
		t.Fatalf("the Bash request closed at %d, its call ended at %d: want it closed by the report, first", bash, ran)
	}
}
