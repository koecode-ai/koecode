// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import "koecode.ai/engine/internal/provider/tuihooks"

// The CLI ends an interrupted turn with no Stop. It says so with its
// Interrupt hook (MinVersion), the one end of such a turn the session
// reads: the transcript's interruption and refusal records end nothing. Measured on 2.1.337 (testdata/interrupt): it comes about 20 ms
// after the Escape, with the turn's prompt_id, who stopped it (source:
// user, session or system), what did (reason: stop, permission_denied for
// a permission refused in the CLI's dialog, rewind, other) and how the stop
// arrived (via: terminal or client, when known). It comes once the model
// has the prompt, whether it answered or not:
//
//   - a tool running (tool), a reply streaming after a tool (reply), the
//     first text streaming (streaming): the CLI keeps the turn and writes
//     its interruption record to the transcript later;
//   - nothing answered yet (dropped): the CLI drops the turn and puts its
//     prompt back in its input box, which the session reads after the
//     turn ended (dropwatch.go);
//   - a permission refused with Escape (refused): reason
//     permission_denied, and the CLI writes the refusal to the transcript
//     later.
//
// It does not come for an Escape while the hooks still check the prompt
// (no-output), nor for a cancelled /compact (compact): the prompt never
// reached the model, and the prompt back in the box ends the turn
// (dropwatch.go). Nor when the CLI exits. With a subagent working in the
// background (subagent) it comes for the main thread's turn as for any
// other: the subagent's own turn is never interrupted, and goes on to its
// SubagentStop. Its output is ignored; source, reason and via go to the
// engine's log (HookLog), and only reason changes what the session does
// (a refused permission is denied).

// interruptRefused is the Interrupt hook's reason when the user refused a
// permission in the CLI's dialog.
const interruptRefused = "permission_denied"

// The CLI's hooks carry the prompt_id of the main thread's turn they
// belong to: its UserPromptSubmit and its Stop. Measured with the real
// CLI (2.1.332, recorded again on 2.1.337: testdata/interrupt/mid-turn and
// after-stop):
//   - A prompt typed in the terminal while a turn runs sends its own
//     UserPromptSubmit with the running turn's prompt_id; the turn takes
//     it and ends with one Stop, of that id.
//   - A prompt typed the moment a turn's Stop came has a new prompt_id and
//     opens the next turn.
//   - A turn ended by an Escape sends no Stop; the next prompt has a new
//     prompt_id. From 2.1.335 its Interrupt hook names it (interrupt.go):
//     it ended like a stopped one.
// So a UserPromptSubmit of the running turn's id is a prompt that turn
// took, and one of a turn already ended (a hook delivered late) opens
// nothing. A new id opens a turn, as it did before prompt_id was read: a
// turn ended with no Stop leaves no running id that could swallow it. A
// hook with no prompt_id (an older CLI) goes the way it always went
// (tuihooks.PromptTurns, read by the core's session).

// interruptEnds reports whether an Interrupt hook ends the main thread's
// turn: not a subagent's (the CLI interrupts none), nor one of a turn
// that ended already (a late or repeated hook, tuihooks.PromptTurns).
func (s *session) interruptEnds(ev tuihooks.HookEvent) bool {
	return ev.AgentID == "" && !s.Turns.HasEnded(ev.PromptID)
}

// interrupted acts on the Interrupt hook that ends the main thread's turn
// (interruptEnds), before its event (translate) does: the turn is over as
// after a Stop, and the requests it showed close, denied when the user
// refused it (tuihooks.Session.TurnInterrupted); the box is watched for a
// prompt the CLI dropped when the model answered nothing yet.
func (s *session) interrupted(ev tuihooks.HookEvent) {
	s.TurnInterrupted(ev.PromptID, ev.Reason == interruptRefused, &ev)
	s.watchBox(s.drop.interrupted())
}

// TurnEnding is what every end of a turn (Stop, StopFailure, Interrupt)
// does first, before the core takes the main thread's prompt_id for ended
// (EndTurn; tuihooks.Extension): no elicitation is open any more, and the
// transcript is read up to date.
func (s *session) TurnEnding() {
	s.elicitation.Store(false)
	s.flushTranscript()
}
