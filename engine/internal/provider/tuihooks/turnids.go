// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"slices"
	"sync"
)

// An agent's hooks may carry the prompt_id of the main thread's turn they
// belong to: its UserPromptSubmit and its Stop, among others. What a
// UserPromptSubmit's prompt_id then says of its prompt:
//   - the running turn's id: a prompt that turn took (the agent ends the
//     turn with one Stop, of that id);
//   - the id of a turn already ended: the hook of that turn, delivered
//     late; it opens nothing;
//   - a new id: a turn opens, as it would without prompt_id.
//
// The running id is only the one a UserPromptSubmit named. A turn may open
// with no UserPromptSubmit (one the agent opens itself) and end with no
// Stop (a cancel): its Stop, when it comes, ends its id whether a prompt
// named it or not, and a turn ended with no Stop leaves its id running
// until the next prompt's new id ends it, so it can swallow no prompt of
// another turn. A hook with no prompt_id goes the way it would without
// prompt_id. The agent's provider says which of its hooks are read this
// way, from its measurements.
//
// Once the engine cancels the running turn (Cancelling), a UserPromptSubmit
// of its id is a prompt the agent had queued behind the turn: on the
// cancel's Escape, Claude Code flushes its queue into the turn it is
// interrupting, with that turn's id, before its Interrupt hook, then runs
// the queued prompt as a turn of its own, whose hook has a new id
// (measured on 2.1.352, claudecode/testdata/queued). That prompt is only
// queued (Queued): it is not the running turn's, and the hook of its own
// turn reports it. An Escape typed in the agent's terminal is not the
// engine's and is not known here: its flush still reads as a prompt the
// running turn took.

// EndedTurnsMax is how many ended turns' ids a session keeps.
const EndedTurnsMax = 32

// PromptTurn is what a UserPromptSubmit's prompt_id says of its prompt.
type PromptTurn int

const (
	// TurnNew: a turn opens, as without prompt_id.
	TurnNew PromptTurn = iota
	// TurnRunning: the running turn took the prompt.
	TurnRunning
	// TurnEnded: the hook of a turn already ended, delivered late.
	TurnEnded
)

// PromptTurns are a session's main-thread turns by prompt_id.
type PromptTurns struct {
	mu      sync.Mutex
	running string
	// cancelling: the engine cancels the running turn (Cancelling).
	cancelling bool
	ended      []string
}

// Prompt says what a UserPromptSubmit of id is, and records a new id as
// the running turn's.
func (t *PromptTurns) Prompt(id string) PromptTurn {
	if id == "" {
		return TurnNew
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case slices.Contains(t.ended, id):
		return TurnEnded
	case id == t.running:
		return TurnRunning
	}
	if t.running != "" {
		t.endLocked(t.running)
	}
	t.running, t.cancelling = id, false
	return TurnNew
}

// Cancelling records that the engine is about to cancel the running turn,
// before its cancel reaches the agent: until the turn ends, a prompt of
// its id is only queued (Queued). undo puts back what was recorded before,
// for a cancel that was not sent after all.
func (t *PromptTurns) Cancelling() (undo func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	running, was := t.running, t.cancelling
	t.cancelling = running != ""
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.running == running {
			t.cancelling = was
		}
	}
}

// Queued reports whether a UserPromptSubmit of id is a prompt the agent
// only queues for a turn of its own: the running turn's id, once the
// engine cancels that turn.
func (t *PromptTurns) Queued(id string) bool {
	if id == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cancelling && id == t.running
}

// HasEnded reports whether the turn of id ended already.
func (t *PromptTurns) HasEnded(id string) bool {
	if id == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Contains(t.ended, id)
}

// Stopped records that the turn of id ended (its Stop or StopFailure, or
// another end the agent names it in), and the running one with it.
func (t *PromptTurns) Stopped(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if id != "" {
		t.endLocked(id)
	}
	if t.running != "" {
		t.endLocked(t.running)
		t.running = ""
	}
	t.cancelling = false
}

// endLocked adds id to the ended turns; t.mu is held.
func (t *PromptTurns) endLocked(id string) {
	if slices.Contains(t.ended, id) {
		return
	}
	t.ended = append(t.ended, id)
	if len(t.ended) > EndedTurnsMax {
		t.ended = t.ended[1:]
	}
}
