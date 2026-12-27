// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
)

// The CLI tells its terminal its state with the OSC 7501 Program Status
// Protocol (term/programstatus.go) once the terminal answered its probe,
// which the session's terminal does (Launch sets Spec.ProgramStatus). What
// the CLI reports, measured on 2.1.332 (testdata/programstatus):
//
//   - working when it takes a prompt (with its UserPromptSubmit) or a
//     /compact, and when an answered prompt lets it go on;
//   - done right after the Stop of a turn that ended normally;
//   - idle once it is at rest without a Stop: after an Escape, with output
//     or without (the turn dropped); after a /compact that ended (after its
//     PostCompact) or was cancelled; after a dialog of its own closed,
//     answered or expired. After an Escape the report and the Interrupt
//     hook (interrupt.go) come within a few milliseconds, in either order
//     (2.1.337); the prompt of a dropped turn is back in the input box
//     about 30 ms after both (dropwatch.go);
//   - nothing after an Escape while a subagent runs in the background: it
//     stays working;
//   - blocked, kind permission or question, for a tool's permission or an
//     AskUserQuestion: after the call's PreToolUse and before its
//     PermissionRequest, which the hooks report;
//   - blocked, kind permission, «trust this folder», for the folder-trust
//     dialog, before any hook (clear, then idle, once accepted, before
//     SessionStart);
//   - blocked, kind permission, «permission prompt», for a message of
//     another session held for the user's approval (the CLI runs in a
//     permission mode other than the sender's), while it was at rest with
//     no call starting; idle once it is delivered, denied, or dropped by
//     the CLI five minutes later.
//
// The text of a report is never read (tuihooks.ProgramStatus). A blocked
// report of kind permission after SessionStart that no call since the CLI
// was last at rest explains is taken for a held message, the only such
// dialog measured.
//
// Two rules of the requests (tuihooks.Requests) read the reports too:
//
//   - working after blocked: the call the CLI asked about goes ahead, so
//     the request it showed closes, granted, unless the engine typed its
//     answer (Requests.WentOn; the core's, as the profile's WentOnGrants
//     says). This is how a permission its auto mode allows closes, with no
//     hook until the call ends (PostToolUse, which closes it without the
//     reports);
//   - blocked of kind question with an AskUserQuestion call that asked
//     nothing: the CLI shows the question with no PermissionRequest, as in
//     the modes that skip its permission prompts, so the report opens the
//     request (Requests.QuestionShown). Without the reports such a
//     question is not seen.
//
// Both sequences (testdata/programstatus/auto-approved and
// question-no-request) were built from the recorded ones, not recorded.
//
// The first-use dialogs (onboarding, approving an API key of the
// environment) report nothing: their footer on the screen is the only sign
// of them (dialogs.go). Neither does the CLI report anything to a terminal
// that did not answer the probe: the CLI before 2.1.295,
// CLAUDE_CODE_DISABLE_TERMINAL_TITLE (which the engine never passes on,
// inheritedEnv) or tmux in between. Then the screen and transcript readers
// of before stay: the folder-trust dialog's phrases (dialogs.go) and the
// input box after a cancel (dropwatch.go); a held message is not seen.

// claudeApp is the CLI's identifier in its reports.
const claudeApp = "claude-code"

// claudeAtRest are the states in which the CLI is at rest: idle, and done
// right after a Stop.
var claudeAtRest = []string{term.StatusIdle, term.StatusDone}

// StatusReported acts on one of the CLI's reports (term.Spec.ProgramStatus),
// once the adapter (tuihooks.ProgramStatus) took it for the CLI's own
// (tuihooks.Extension): a
// dialog of the CLI's opens or closes, a held message waits or no longer
// does, and a turn that ended without a Stop ends. A CLI that asked but
// reports nothing (one of its first-use dialogs is open) is read by its
// screen and hooks alone.
func (s *session) StatusReported(r tuihooks.StatusReport) {
	var dialog provider.Dialog
	held := false
	if r.State == term.StatusBlocked {
		dialog, held = s.blockedBy(r.ProgramStatus)
	}
	wasHeld := s.heldMessage.Swap(held)

	if r.AtRest {
		// No elicitation is shown at rest (an Escape closed it, with no
		// hook to say so).
		s.elicitation.Store(false)
	}

	s.dialogs.reported(dialog)
	if held != wasHeld {
		s.peerHeld(held)
	}
	if r.State == term.StatusBlocked && r.Kind == "question" && dialog == provider.DialogNone && !held {
		s.questionShown()
	}
	if r.State == term.StatusIdle && (r.Prev == term.StatusWorking || r.Prev == term.StatusBlocked) {
		s.atRest()
	}
}

// blockedBy is what a blocked report waits for: a dialog of the CLI's, a
// held message, or neither (a tool's permission or question, which its
// hooks report).
func (s *session) blockedBy(r term.ProgramStatus) (provider.Dialog, bool) {
	switch {
	case !s.dialogs.hasStarted():
		// Before SessionStart: the folder-trust dialog, which SessionStart
		// ends (dialogs.go).
		return provider.DialogFolderTrust, false
	case s.Requests.Prompting(), s.elicitation.Load():
		// A tool's prompt, or an MCP server's elicitation: their hooks
		// report them.
		return provider.DialogNone, false
	case r.Kind == "permission":
		return provider.DialogNone, true
	default:
		return provider.DialogOther, false
	}
}

// questionShown reports the AskUserQuestion the CLI shows, from its
// blocked report of kind question, when no PermissionRequest opened it
// (Requests.QuestionShown): the same request a PermissionRequest opens,
// its question read from the call's PreToolUse input.
func (s *session) questionShown() {
	a, input, ok := s.Requests.QuestionShown()
	if !ok {
		return
	}
	e := provider.Event{
		Kind:           provider.EvPermissionRequested,
		Time:           time.Now(),
		AgentSessionID: s.AgentSessionID(),
		Signal:         provider.SignalProtocol,
		Tool:           provider.QuestionTool,
		ToolUseID:      a.ID,
		ToolCallID:     a.Call,
		SubagentID:     a.AgentID,
		Permission:     permissionMessage(provider.QuestionTool, input, ""),
		Question:       parseQuestion(input),
	}
	s.Queue.Push(e)
}

// atRest acts on the CLI's word that the turn it ran ended without a Stop:
// interrupted, or dropped. Which, the CLI says with or after the report:
// its Interrupt hook ends the turn (interrupt.go; the interruption record
// in the transcript for a CLI without it), and its prompt back in the
// input box says it dropped the turn (dropwatch.go), the box watched from
// now on when nothing armed the watch already (an Escape typed in the
// terminal).
func (s *session) atRest() {
	s.watchBox(s.drop.armAtRest())
}
