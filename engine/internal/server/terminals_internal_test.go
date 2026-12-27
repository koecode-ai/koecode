// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"testing"

	"koecode.ai/engine/internal/term"
)

// A client's size is cut to what a terminal may be, so the answer says the
// size the terminal takes; a size that is not positive is unknown.
func TestTermSize(t *testing.T) {
	for _, c := range []struct {
		cols, rows int64
		wc, wr     uint16
	}{
		{80, 24, 80, 24},
		{0, 24, 0, 0},
		{-1, 24, 0, 0},
		{65535, 65535, term.MaxCols, term.MaxRows},
		{1 << 40, 30, term.MaxCols, 30},
		{100, 1 << 20, 100, term.MaxRows},
	} {
		if cols, rows := termSize(c.cols, c.rows); cols != c.wc || rows != c.wr {
			t.Errorf("termSize(%d, %d) = %d×%d, want %d×%d", c.cols, c.rows, cols, rows, c.wc, c.wr)
		}
	}
}

// A dump of dumpLimit bytes, with the reset of a KoeWire repaint before it and
// in base64, fits in the call's budget, which is never more than a frame
// of the connection takes.
func TestDumpLimitFitsTheBudget(t *testing.T) {
	for _, budget := range []int{(&koewireSide{}).ResultBudget() - 2*40, 16 << 20, 4096} {
		n := dumpLimit(budget)
		if b64 := (n + len(koewireTerminalReset) + 2) / 3 * 4; b64+dumpOverhead > budget || n < budget/2 {
			t.Errorf("budget %d: a dump of %d bytes takes %d in base64", budget, n, b64)
		}
	}
	if dumpLimit(0) != 0 {
		t.Error("no budget must be no limit")
	}
	if dumpLimit(10) <= 0 {
		t.Error("a tiny budget must still be a limit")
	}
}
