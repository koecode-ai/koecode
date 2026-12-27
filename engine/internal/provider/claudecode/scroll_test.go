// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import "testing"

type stuckScroll struct{ *fakePTY }

func (stuckScroll) ScreenText() []string {
	return []string{"─── ↑ 16 more ───", "tail", "────"}
}

func TestDirtyScrolledBoxMustClear(t *testing.T) {
	p := &stuckScroll{&fakePTY{}}
	k := newKeyboard(fastTyping())
	k.Attach(p)
	k.Left()
	if err := k.Clear(t.Context(), p); err == nil || !k.dirty {
		t.Fatalf("clear = %v, dirty = %v", err, k.dirty)
	}
}
