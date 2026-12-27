// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"koecode.ai/engine/internal/testutil/fakeclaude/script"
)

// The engine serve starts answers every method of the engine or names it
// pending: an area registered in the server's tests but not wired in serve
// fails here.
func TestServeRegistryCoverage(t *testing.T) {
	r := startServe(t, script.Script{})
	if u := r.engine.srv.Registry().Unhandled(); len(u) > 0 {
		t.Errorf("methods of the engine without a handler: %q", u)
	}
}
