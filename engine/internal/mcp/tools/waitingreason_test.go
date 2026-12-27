// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"testing"

	"koecode.ai/engine/internal/session"
)

// A message held for the user's use of its target says which use holds it
// now, so Koe does not say the user speaks to a session they only typed a
// key into, nor the other way round.
func TestUserUseReason(t *testing.T) {
	for _, c := range []struct {
		h    session.InputHolds
		want string
	}{
		{session.HoldVoice, "the user is in a voice exchange with it"},
		{session.HoldTyping, "a key was typed into its terminal less than 10 seconds ago"},
		{session.HoldInputBox | session.HoldTyping, "its input box holds text not sent yet, and a key was typed into its terminal less than 10 seconds ago"},
		{session.HoldTurn, ""},
		{0, ""},
	} {
		if got := userUseReason(c.h); got != c.want {
			t.Errorf("userUseReason(%s) = %q, want %q", c.h, got, c.want)
		}
	}
}
