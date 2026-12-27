// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"fmt"
	"testing"

	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestInvalidAnswerIsInvalidParams: an answer the provider's pending
// request cannot take (OpenCode has no per-option permission answers) is
// invalid_params.
func TestInvalidAnswerIsInvalidParams(t *testing.T) {
	err := fmt.Errorf("opencode: permission answered with option 0: %w", provider.ErrInvalidAnswer)
	if c := rpc.Code(err); c != koewire.RPCErrorCodeInvalidParams {
		t.Errorf("KoeWire code %s, want invalid_params", c)
	}
}

// TestPairingStoreFailureIsUnavailable: a device the engine could not store
// is unavailable (the device may try again), not an unknown internal error.
func TestPairingStoreFailureIsUnavailable(t *testing.T) {
	if c := rpc.Code(pairing.ErrStore); c != koewire.RPCErrorCodeUnavailable {
		t.Errorf("KoeWire code %s, want unavailable", c)
	}
}
