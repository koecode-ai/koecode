// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"

	"koecode.ai/engine/internal/provider"
)

// The two steps of SendInTurn, for the tests of the in-turn messages,
// which post hooks with hooktest from the package's external tests.

func (s *Session) ParkInTurn(p provider.Prompt, admit func() error) (*InTurnWait, error) {
	return s.parkInTurn(p, admit)
}

func (s *Session) AwaitInTurn(ctx context.Context, w *InTurnWait) error {
	return s.awaitInTurn(ctx, w)
}
