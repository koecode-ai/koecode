// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/term"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
)

// staying is a command that does what s says and then stays, as an
// agent's terminal or a CLI's child does: fakecli, in a folder of its own,
// on every system.
func staying(t *testing.T, s fakecli.Spec) term.Spec {
	t.Helper()
	s.HoldMS = int(time.Hour / time.Millisecond)
	return term.Spec{Path: fakecli.Write(t, filepath.Join(t.TempDir(), "stay"), s)}
}

// sleeper is a program that stays until it is ended (staying).
func sleeper(t *testing.T) string { return staying(t, fakecli.Spec{}).Path }
