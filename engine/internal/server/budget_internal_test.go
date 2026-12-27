// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"testing"

	"koecode.ai/engine/internal/rpc"
)

// A connection bounds its results by its frame (rpc.Budgeter).
var _ rpc.Budgeter = (*koewireSide)(nil)

func TestResultBudgets(t *testing.T) {
	if b := (&koewireSide{}).ResultBudget(); b != KoeWireMaxFrameBytes-koewireEnvelope || b <= 0 {
		t.Errorf("KoeWire budget %d", b)
	}
}
