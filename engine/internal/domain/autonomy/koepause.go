// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"errors"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// KoeActor is who asks to pause or resume Koe.
type KoeActor int

const (
	// ByKoe: Koe, in a turn the user did not open.
	ByKoe KoeActor = iota
	// ByUserTurn: Koe, in a turn the user opened (voice or typed).
	ByUserTurn
	// ByClient: one of the user's clients over KoeWire.
	ByClient
)

// user reports whether the change is the user's.
func (a KoeActor) user() bool { return a == ByUserTurn || a == ByClient }

// KoeAgent is Koe's agent as the agent catalogue describes it.
type KoeAgent = provider.AgentInfo

// ErrResumeNeedsUser refuses Koe resuming itself outside a turn the user
// opened.
var ErrResumeNeedsUser = errors.New("only the user can resume Koe: accepted only in a turn they opened (voice or typed), or from their app")

// DiscardedSend is a message of Koe's that waited in the queue of a
// session and was dropped because Koe paused.
type DiscardedSend struct {
	// SessionID is the session's id, To its name.
	SessionID string
	To        string
	Text      string
}

// OutcomeDiscarded: a message Koe queued was dropped because Koe paused.
const OutcomeDiscarded LogOutcome = "discarded"

// SetPaused is the one change of «Pause Koe», whoever asks (decision.pause
// from a client, pause_koe from Koe): pausing from anyone, resuming only
// from the user. A change is saved, logged and told to the clients
// (decision.paused); pausing drops what Koe queued for other sessions. It
// reports whether it changed.
func (s *DecisionService) SetPaused(paused bool, by KoeActor) (bool, error) {
	if !paused && !by.user() {
		return false, ErrResumeNeedsUser
	}
	s.policyMu.Lock()
	defer s.policyMu.Unlock()
	changed, err := s.deps.Store.SetPaused(paused)
	if err != nil || !changed {
		return false, err
	}
	at := s.deps.Now()
	s.appendLog(PauseEntry(at, paused))
	s.publish(&koewire.DecisionPaused{KoePaused: paused})
	if paused && s.deps.DiscardKoeSends != nil {
		for _, d := range s.deps.DiscardKoeSends() {
			s.appendLog(LogEntry{At: at, Kind: LogDelegation, Delegation: &LogDelegationStep{
				ID: ids.UUID(), SessionName: d.To, Message: koeSendText(d.Text), Outcome: OutcomeDiscarded, Refusal: "Koe paused",
			}})
		}
	}
	if s.deps.PauseChanged != nil {
		s.deps.PauseChanged(paused)
	}
	return true, nil
}
