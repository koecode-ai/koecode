// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
)

// The handoff tells the new agent whether Koe is paused, and no mode.
func TestKoeHandoffPaused(t *testing.T) {
	s, err := autonomy.OpenStore(autonomy.StoreConfig{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	if st := koeAutonomyState(s, now); st.Paused {
		t.Fatalf("a new store is paused: %+v", st)
	}
	if _, err := s.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	if st := koeAutonomyState(s, now); !st.Paused {
		t.Fatalf("paused not handed: %+v", st)
	}
}
