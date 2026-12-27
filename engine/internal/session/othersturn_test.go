// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"errors"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
)

// The user submits a line in the terminal just before the engine types a
// message: the agent runs the line's turn, and its end, finished or
// interrupted, says nothing of the message, which the agent takes next. It
// is delivered.
func TestDeliverMessageOutlivesAnotherPromptsTurn(t *testing.T) {
	for name, end := range map[string]provider.Event{
		"finished":    {Kind: provider.EvProcessingFinished},
		"interrupted": {Kind: provider.EvTurnInterrupted},
	} {
		t.Run(name, func(t *testing.T) {
			f := newGateFixture(t, false, true)
			f.p.silent = true
			res := f.deliverAsync(plainDelivery("M1"))
			f.typedCount(t, 1)
			takes := func(id, text string) {
				f.emit(provider.Event{Kind: provider.EvProcessingStarted, MessageID: id, Text: text})
				f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: id, Text: text})
			}
			takes("", "zz")
			f.emit(end)
			f.wait(t, 0)
			pendingResult(t, res)
			takes("M1", "[KoeCode] plan done")
			if r := result(t, res); r.err != nil || r.notNow != "" {
				t.Fatalf("deliver = %q, %v", r.notNow, r.err)
			}
		})
	}
}

// The session ends after the turn of the user's own line and before the agent
// takes the message: its sender hears at once that the session stopped.
func TestDeliverMessageSessionEndsAfterAnotherPromptsTurn(t *testing.T) {
	f := newGateFixture(t, false, true)
	f.p.silent = true
	res := f.deliverAsync(plainDelivery("M1"))
	f.typedCount(t, 1)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted, Text: "zz"})
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: "zz"})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	f.wait(t, 0)
	pendingResult(t, res)
	f.emit(provider.Event{Kind: provider.EvEnded, Reason: "exit"})
	if r := result(t, res); !errors.Is(r.err, session.ErrSessionStopped) {
		t.Fatalf("deliver = %q, %v; want the session stopped", r.notNow, r.err)
	}
}
