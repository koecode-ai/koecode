// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The sleep between two readings is the wall time beyond the awake time.
func TestAsleep(t *testing.T) {
	w := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	if got := Asleep(time.Minute, 3*time.Minute, w, w.Add(42*time.Minute)); got != 40*time.Minute {
		t.Fatalf("asleep %v", got)
	}
	if got := Asleep(0, 5*time.Minute, w, w.Add(time.Minute)); got != 0 {
		t.Fatalf("wall clock back: %v", got)
	}
	a0, w0 := AwakeClock.Awake(), AwakeClock.Wall()
	time.Sleep(20 * time.Millisecond)
	if d := AwakeClock.Awake() - a0; d < 20*time.Millisecond {
		t.Fatalf("awake clock advanced %v", d)
	}
	if s := Asleep(a0, AwakeClock.Awake(), w0, AwakeClock.Wall()); s > 50*time.Millisecond {
		t.Fatalf("slept %v while awake", s)
	}
}

func TestProcessCommand(t *testing.T) {
	exe, args, err := ProcessCommand(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	self, _ := os.Executable()
	if filepath.Base(exe) != filepath.Base(self) || len(args) == 0 || filepath.Base(args[0]) != filepath.Base(os.Args[0]) {
		t.Fatalf("exe %q args %q, want %q", exe, args, self)
	}
	if _, _, err := ProcessCommand(0); err == nil {
		t.Fatal("pid 0")
	}
}
