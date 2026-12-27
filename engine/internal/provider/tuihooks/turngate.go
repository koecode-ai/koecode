// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"fmt"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
)

// The core reaches some agents itself, with no extension deciding when:
// a prompt written to the input file (ChannelInputFile) and the cancel key
// (TerminalKeys.Cancel). Both depend on whether the agent's main thread
// runs a turn, which TurnGate follows from the agent's structured signals
// alone: a turn opens at the UserPromptSubmit that opens it (or another
// signal of the agent's, which its extension reports with Opened) and ends
// at every end of the main thread's turn (EndTurn: Stop, StopFailure,
// TurnInterrupted) and at the conversation's end (SessionEnd). A prompt the
// session sent counts as a turn from the moment it is sent until the turn
// it opens starts or ends: the agent runs it as a new turn once idle, so a
// second one would queue behind it.

// CancelRepeat is how long after the cancel key a cancel presses nothing
// more: a repeated cancel within it is the same one. A second press of an
// agent's cancel key that soon may do more than cancel (exit the CLI).
const CancelRepeat = time.Second

// TurnGate is whether the agent's main thread runs a turn, for the
// channels the core drives itself. Its zero value is idle.
type TurnGate struct {
	mu sync.Mutex
	// open: the main thread runs a turn.
	open bool
	// asked: the session sent a prompt that opens a turn, which has not
	// started yet.
	asked bool
	// cancelled: the engine pressed the cancel key in the running turn.
	cancelled bool
	// pressed is when the cancel key was last pressed, in any turn.
	pressed time.Time
}

// Opened records that the main thread's turn started.
func (g *TurnGate) Opened() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.open, g.asked = true, false
}

// Ended records that the main thread's turn ended, or the conversation:
// nothing runs.
func (g *TurnGate) Ended() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.open, g.asked, g.cancelled = false, false, false
}

// Running reports whether the main thread runs a turn, or was sent a
// prompt that opens one.
func (g *TurnGate) Running() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.open || g.asked
}

// InTurn reports whether the main thread runs a turn that started (not
// one only asked for): a signal of the agent's that it is at rest ends
// that turn, while a prompt sent and not started yet is still to come.
func (g *TurnGate) InTurn() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.open
}

// CancelSent reports whether the engine pressed the cancel key in the
// running turn: what the agent signals next may be that cancel's end.
func (g *TurnGate) CancelSent() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.open && g.cancelled
}

// ask takes the gate for a prompt about to be sent: provider.ErrBusy, and
// nothing taken, while a turn runs or was asked for. opens: the prompt
// opens a turn (a command may open none, and then nothing waits for one).
func (g *TurnGate) ask(opens bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open || g.asked {
		return fmt.Errorf("tuihooks: a turn runs: %w", provider.ErrBusy)
	}
	g.asked = opens
	return nil
}

// unask gives the gate back when the prompt could not be sent.
func (g *TurnGate) unask() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked = false
}

// cancel decides a press of the cancel key at now: provider.ErrNoTurn with
// no turn running (nothing pressed); within CancelRepeat of the last
// press, nothing when that press cancelled this turn (the same cancel),
// else wait, the rest of CancelRepeat, before asking again; otherwise
// press, taken as pressed.
func (g *TurnGate) cancel(now time.Time) (press bool, wait time.Duration, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.open {
		return false, 0, fmt.Errorf("tuihooks: no turn to cancel: %w", provider.ErrNoTurn)
	}
	if since := now.Sub(g.pressed); !g.pressed.IsZero() && since < CancelRepeat {
		if g.cancelled {
			return false, 0, nil
		}
		return false, CancelRepeat - since, nil
	}
	g.pressed, g.cancelled = now, true
	return true, 0, nil
}

// uncancel forgets a press that did not reach the terminal.
func (g *TurnGate) uncancel(at time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.pressed.Equal(at) {
		g.pressed, g.cancelled = time.Time{}, false
	}
}
