// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"os"
	"slices"
	"testing"
)

// openStream opens session s's dual output as the CLI does: the pipe its
// launch names (--json-file), write only.
func openStream(t *testing.T, s *session) *os.File {
	t.Helper()
	i := slices.Index(s.Spec.Args, "--json-file")
	if i < 0 || i+1 == len(s.Spec.Args) {
		t.Fatalf("no --json-file in %q", s.Spec.Args)
	}
	f, err := os.OpenFile(s.Spec.Args[i+1], os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// launchHas reports whether session s's launch gives the CLI words, one
// after the other: its own arguments, which the engine starts with no
// shell.
func launchHas(s *session, words ...string) bool {
	for i := range s.Spec.Args {
		if len(s.Spec.Args)-i >= len(words) && slices.Equal(s.Spec.Args[i:i+len(words)], words) {
			return true
		}
	}
	return false
}
