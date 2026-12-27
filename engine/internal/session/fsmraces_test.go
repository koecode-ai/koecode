// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"testing"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/wire/koewire"
)

// A request may close outside an active state (a background subagent's, open
// when the engine typed /clear with no turn open). It is only taken out of
// the queue; the session keeps its state, and takes no input while the CLI is
// clearing.
func TestARequestClosingWhileRestartingKeepsTheRestart(t *testing.T) {
	restarting := func(t *testing.T, c Context) {
		if !c.ClearTyped || len(c.Pending) != 0 {
			t.Errorf("context %+v, want the clear typed and no request open", c)
		}
	}
	toClear := seq(toReady, []step{
		ok(prompt(), StateProcessing),
		ok(SubagentStarted("sa"), StateProcessing),
		ok(SubagentPermissionRequested("sa", "Bash", "rs", permText("Run?")), StateAwaitingPermission),
		ok(ProcessingFinished(), StateAwaitingPermission),
		ok(ClearSent(), StateRestarting),
	})
	for _, close := range []Input{
		PermissionResolved("rs", koewire.ChatPermissionOutcomeClosed),
		PermissionResponded("rs", false, false),
	} {
		run(t, seq(toClear, []step{
			okCheck(close, StateRestarting, restarting),
			ignored(prompt(), StateRestarting),
			ok(SessionRestarting(), StateRestarting),
			ok(SessionConnected("new", "clear"), StateReady),
		}))
	}
	// A question answered in part while restarting stays open, and the
	// session restarting.
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		ok(Requested(Pending{Tool: "AskUserQuestion", ToolUseID: "q1", SubagentID: "sa"}), StateAwaitingPermission),
		ok(ProcessingFinished(), StateAwaitingPermission),
		ok(ClearSent(), StateRestarting),
		ok(QuestionAnswered("q1", &koewire.Question{}), StateRestarting),
	}))
}

// A /clear queued behind a compaction with no turn open is dropped when the
// user cancels the compaction: the CLI may never start the new conversation
// the session would wait for. The cancel decides when no turn ended.
func TestACancelledCompactionDropsTheQueuedClear(t *testing.T) {
	idle := func(t *testing.T, c Context) {
		if c.ClearQueued || c.ClearTyped {
			t.Errorf("context %+v, want no clear recorded", c)
		}
	}
	for _, end := range []Input{CompactingFinished(), TurnDropped(), TurnInterrupted()} {
		run(t, seq(toReady, []step{
			ok(CompactingStarted(), StateCompacting),
			ok(ClearSent(), StateCompacting),
			ok(UserCancelled(), StateCancelling),
			okCheck(end, StateReady, idle),
			// A /clear the CLI still runs restarts the session with its own
			// end.
			ok(SessionRestarting(), StateRestarting),
			ok(SessionConnected("new", "clear"), StateReady),
		}))
	}
	// The cancel drops the record itself: a subagent's request that opens
	// while the cancel takes effect, closed once the compaction ended, or
	// before it, leaves the session idle, not restarting.
	for _, tail := range [][]step{
		{
			ok(CompactingFinished(), StateAwaitingPermission),
			okCheck(PermissionResolved("rs", koewire.ChatPermissionOutcomeDenied), StateReady, idle),
		},
		{
			okCheck(PermissionResolved("rs", koewire.ChatPermissionOutcomeDenied), StateReady, idle),
		},
	} {
		run(t, seq(toReady, append([]step{
			ok(CompactingStarted(), StateCompacting),
			ok(ClearSent(), StateCompacting),
			okCheck(UserCancelled(), StateCancelling, idle),
			ok(SubagentPermissionRequested("sa", "Bash", "rs", permText("Run?")), StateAwaitingPermission),
		}, tail...)))
	}
	// A /clear sent while the cancel takes effect waits for no work either.
	run(t, seq(toReady, []step{
		ok(CompactingStarted(), StateCompacting),
		ok(UserCancelled(), StateCancelling),
		okCheck(ClearSent(), StateCancelling, idle),
		okCheck(CompactingFinished(), StateReady, idle),
	}))
	// A compaction that ends with no cancel, a subagent's request open
	// after it: its close, with no turn open, still runs the /clear.
	run(t, seq(toReady, []step{
		ok(CompactingStarted(), StateCompacting),
		ok(ClearSent(), StateCompacting),
		ok(SubagentPermissionRequested("sa", "Bash", "rs", permText("Run?")), StateAwaitingPermission),
		ok(CompactingFinished(), StateAwaitingPermission),
		okCheck(PermissionResolved("rs", koewire.ChatPermissionOutcomeDenied), StateRestarting, func(t *testing.T, c Context) {
			if !c.ClearTyped {
				t.Errorf("context %+v, want the clear typed", c)
			}
		}),
	}))
}

// A turn with an id is matched to its late hook by its id only. By its text,
// a prompt typed in the terminal with the text of an app prompt that never
// reached the agent would be taken as that prompt's late hook, and the
// session would stay ready while the agent worked.
func TestALateHookOfATurnWithAnIDNeedsTheID(t *testing.T) {
	run(t, seq(toReady, []step{
		ok(UserPromptSubmitted("", "C1", "yes"), StateProcessing),
		okCheck(PromptNotSent("C1", "yes"), StateReady, turnEnded(TurnEndNotSent)),
		okCheck(AgentStarted("", "yes"), StateProcessing, func(t *testing.T, c Context) {
			if !c.Turn.Open || c.Turn.PromptID != "" {
				t.Errorf("turn %+v, want a new turn of the terminal's prompt", c.Turn)
			}
		}),
	}))
	// Its own late hook, with its id, is still the dropped turn's.
	run(t, seq(toReady, []step{
		ok(UserPromptSubmitted("", "C1", "yes"), StateProcessing),
		ok(UserCancelled(), StateCancelling),
		ok(TurnDropped(), StateReady),
		ok(AgentStarted("C1", "yes"), StateReady),
		ok(PromptAccepted("C1", "yes", provenance.Origin{}), StateReady),
	}))
	// A turn with no id (typed with none) is still matched by its text.
	run(t, seq(toReady, []step{
		ok(UserPromptSubmitted("", "", "yes"), StateProcessing),
		ok(UserCancelled(), StateCancelling),
		ok(TurnDropped(), StateReady),
		ok(AgentStarted("", "yes"), StateReady),
	}))
}

// A typing the provider refused closes the turn it opened as refused: no
// turn ran (Turn.Ran), and the session is idle again.
func TestARefusedTypingClosesTheTurnAsRefused(t *testing.T) {
	run(t, seq(toReady, []step{
		ok(prompt(), StateProcessing),
		okCheck(PromptRefused("C1", "hola"), StateReady, func(t *testing.T, c Context) {
			if c.Turn.Open || c.Turn.End != TurnEndRefused || c.Turn.Ran() {
				t.Errorf("turn %+v, want closed refused, no turn run", c.Turn)
			}
		}),
	}))
}
