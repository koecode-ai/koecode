// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// A change of Koe's permission mode is refused with the localized code.
func TestKoePermissionModeFixed(t *testing.T) {
	e := KoePermissionModeFixed()
	if e.Code != koewire.RPCErrorCodeInvalidParams || e.Detail == nil || e.Detail.Code != texts.CodeKoePermissionModeFixed {
		t.Fatalf("refusal = %+v", e)
	}
}
