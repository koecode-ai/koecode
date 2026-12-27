// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"testing"
	"time"
)

func TestWaitStartedClosed(t *testing.T) {
	ch := make(chan struct{})
	close(ch)
	for range 64 {
		if err := WaitStarted(t.Context(), ch, ch, time.Minute, "test", "idle"); err != nil {
			t.Fatal(err)
		}
	}
}
