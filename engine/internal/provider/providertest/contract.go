// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"context"
	"errors"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// Contract puts a provider's sessions in the states the contract of
// provider.Session speaks about, for CheckContract.
type Contract struct {
	// Idle is a session that runs no turn and shows no request.
	Idle func(t *testing.T) provider.Session
	// Asking is a session with two open permission requests, about tool
	// calls older and newer (neither empty), in the order the agent
	// asked them.
	Asking func(t *testing.T) (s provider.Session, older, newer string)
	// OldestOnly: the agent can answer only its oldest open request
	// (Claude Code's terminal shows one at a time, oldest first, and keys
	// answer it). An answer naming none is for it, and one naming another
	// open request is provider.ErrNotPending, with nothing sent: the rig
	// checks that nothing reached the agent. Otherwise each open request
	// is answered by its id, and an answer naming none cannot tell which
	// request it is for.
	OldestOnly bool
	// ResolveNewer resolves the newer request at the terminal when keys
	// cannot safely answer either of two simultaneous requests.
	ResolveNewer func()
	// NoTurnUnknown: the session keeps no turn of its own, so it cannot
	// tell an idle agent from a working one (Claude Code's: only the
	// engine's state machine knows the turn, from the agent's hooks and
	// transcript). The engine cancels only a turn it shows, and such a
	// session's Cancel interrupts whatever runs, or reports
	// provider.ErrPromptStopped when it only stopped a prompt before it was
	// sent. Its idle Cancel is not checked.
	NoTurnUnknown bool
}

// otherToolUseID names a tool call no session has open.
const otherToolUseID = "tool-use-not-open"

// CheckContract checks what every provider's session must answer the same
// way, since the engine acts on it (session.Manager): a Cancel with no
// turn sends nothing and is provider.ErrNoTurn (unless NoTurnUnknown); an
// answer to a request that is not open (none is, or the answer names
// another one, or names none of several) sends nothing and is
// provider.ErrNotPending; an answer to an open request is sent, the newer
// one's before the older's unless the agent answers only its oldest
// (OldestOnly), which refuses it until the older is answered.
func CheckContract(t *testing.T, c Contract) {
	ctx := context.Background()
	notPending := func(t *testing.T, what string, err error) {
		t.Helper()
		if !errors.Is(err, provider.ErrNotPending) {
			t.Errorf("%s: %v, want provider.ErrNotPending", what, err)
		}
	}
	t.Run("idle", func(t *testing.T) {
		s := c.Idle(t)
		if err := s.Cancel(ctx); !c.NoTurnUnknown && !errors.Is(err, provider.ErrNoTurn) {
			t.Errorf("Cancel: %v, want provider.ErrNoTurn", err)
		}
		notPending(t, "permission answer", s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true}))
		notPending(t, "permission answer naming a tool call", s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true, ToolUseID: otherToolUseID}))
		notPending(t, "question answer", s.AnswerQuestion(ctx, provider.QuestionAnswer{}))
	})
	t.Run("asking", func(t *testing.T) {
		s, older, newer := c.Asking(t)
		answer := func(id string) error {
			return s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true, ToolUseID: id})
		}
		notPending(t, "permission answer naming another tool call", answer(otherToolUseID))
		notPending(t, "question answer naming another tool call", s.AnswerQuestion(ctx, provider.QuestionAnswer{ToolUseID: otherToolUseID}))
		if c.ResolveNewer != nil {
			notPending(t, "ambiguous request", answer(""))
			notPending(t, "older request while ambiguous", answer(older))
			notPending(t, "newer request while ambiguous", answer(newer))
			c.ResolveNewer()
			if err := answer(older); err != nil {
				t.Errorf("only remaining request: %v", err)
			}
			return
		}
		if !c.OldestOnly {
			notPending(t, "permission answer naming none", answer(""))
			if err := answer(newer); err != nil {
				t.Errorf("answer to the newer request, the older still open: %v", err)
			}
			if err := answer(older); err != nil {
				t.Errorf("answer to the older request: %v", err)
			}
			return
		}
		notPending(t, "answer to the newer request, the older still open", answer(newer))
		if err := answer(older); err != nil {
			t.Errorf("answer to the oldest request: %v", err)
		}
		if err := answer(newer); err != nil {
			t.Errorf("answer to the newer request, now the oldest: %v", err)
		}
	})
}
