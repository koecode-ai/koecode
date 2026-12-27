// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package termtest helps the tests of agent terminals (an agent's TUI the
// engine starts while somebody watches it). It is apart from testutil,
// which term's own tests import.
package termtest

import (
	"context"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/term"
)

// UnwatchedGrace is the session.Config.UnwatchedGrace of the tests' rigs:
// how long an agent terminal outlives its last viewer.
const UnwatchedGrace = 200 * time.Millisecond

// outputWait bounds ViewerOutput's wait.
const outputWait = 15 * time.Second

// ViewerOutput reads v's output, after dump (what it showed when it
// joined), until it holds want, and returns it; the test fails when the
// terminal ends first or want does not come.
func ViewerOutput(t testing.TB, v *term.Viewer, dump []byte, want string) string {
	t.Helper()
	got := string(dump)
	ctx, cancel := context.WithTimeout(context.Background(), outputWait)
	defer cancel()
	for !strings.Contains(got, want) {
		ev, err := v.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for %q in the terminal: %v; it shows %q", want, err, got)
		}
		switch ev.Kind {
		case term.EventOutput:
			got += string(ev.Data)
		case term.EventExit:
			t.Fatalf("the terminal ended (%+v) before %q; it shows %q", ev, want, got)
		}
	}
	return got
}
