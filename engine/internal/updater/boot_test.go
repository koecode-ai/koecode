// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/denied"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
)

func TestDecideBoot(t *testing.T) {
	const exe = "/home/u/.local/bin/koecode"
	pending := func(attempts int) *Marker {
		return &Marker{From: "0.4.0", To: "0.5.0", Exe: exe, Previous: exe + ".previous", Attempts: attempts}
	}
	cases := []struct {
		name     string
		marker   *Marker
		running  string
		exe      string
		action   BootAction
		attempts int
	}{
		{"no marker", nil, "0.5.0", exe, BootClean, 0},
		{"first start of the new version", pending(0), "0.5.0", exe, BootArm, 1},
		{"second start", pending(1), "0.5.0", exe, BootArm, 2},
		{"third start", pending(2), "0.5.0", exe, BootArm, 3},
		{"fourth start: crash loop", pending(3), "0.5.0", exe, BootRollback, 4},
		{"long past the budget", pending(9), "0.5.0", exe, BootRollback, 10},
		{"the swap never happened", pending(0), "0.4.0", exe, BootClearNoRevert, 0},
		{"an unrelated version", pending(2), "0.6.0", exe, BootClearNoRevert, 2},
		{"a dev build", pending(0), "dev", exe, BootClearNoRevert, 0},
		{"another binary's marker", pending(0), "0.5.0", "/Applications/KoeCode.app/Contents/MacOS/koecode", BootForeign, 0},
		{"a marker without exe", &Marker{From: "0.4.0", To: "0.5.0"}, "0.5.0", exe, BootArm, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var before Marker
			if c.marker != nil {
				before = *c.marker
			}
			d := DecideBoot(c.marker, c.running, c.exe)
			if d.Action != c.action {
				t.Fatalf("action = %v, want %v (%s)", d.Action, c.action, d.Detail)
			}
			if d.Detail == "" {
				t.Error("no detail for the log")
			}
			if c.marker != nil {
				if *c.marker != before {
					t.Errorf("the marker read was changed: %+v", c.marker)
				}
				if d.Marker == nil || d.Marker.Attempts != c.attempts {
					t.Errorf("marker = %+v, want %d attempts", d.Marker, c.attempts)
				}
			} else if d.Marker != nil {
				t.Errorf("marker = %+v without one on disk", d.Marker)
			}
		})
	}
}

// trial installs B over A as Install does, and returns the binary, the
// state directory and the marker.
func trial(t *testing.T) (exe, state string, m *Marker) {
	t.Helper()
	exe, state = install(t, "0.4.0")
	exe, _ = ResolveExe(exe)
	if err := copyBinary(exe, PreviousPath(exe, state)); err != nil {
		t.Fatal(err)
	}
	m = &Marker{From: "0.4.0", To: "0.5.0", Exe: exe, Previous: PreviousPath(exe, state), Started: time.Now().UTC()}
	if err := WriteMarker(state, m); err != nil {
		t.Fatal(err)
	}
	b := filepath.Join(filepath.Dir(exe), "."+exeName+".update-1")
	if err := os.WriteFile(b, fakecli.Engine(t, "0.5.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(b, exe); err != nil {
		t.Fatal(err)
	}
	return exe, state, m
}

func binaryIs(t *testing.T, exe, version string) {
	t.Helper()
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, fakecli.Engine(t, version)) {
		t.Errorf("%s = %q, want version %s", exe, got, version)
	}
}

// TestBootCrashLoopRollsBack: three failed starts, the fourth restores A.
func TestBootCrashLoopRollsBack(t *testing.T) {
	exe, state, _ := trial(t)
	for i := 1; i <= MaxAttempts; i++ {
		res := Boot(state, "0.5.0", exe, time.Now())
		if res.Action != BootArm || res.Err != nil {
			t.Fatalf("start %d: %+v", i, res)
		}
		m, err := ReadMarker(state)
		if err != nil || m == nil || m.Attempts != i {
			t.Fatalf("start %d: marker %+v, %v", i, m, err)
		}
		binaryIs(t, exe, "0.5.0")
		// The process dies before confirming.
	}
	at := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	res := Boot(state, "0.5.0", exe, at)
	if res.Action != BootRollback || res.Err != nil || res.Rollback == nil {
		t.Fatalf("fourth start: %+v", res)
	}
	binaryIs(t, exe, "0.4.0")
	if names := dirNames(t, filepath.Dir(exe)); !slices.Equal(names, []string{exeName}) {
		t.Errorf("binary directory holds %v", names)
	}
	if m, err := ReadMarker(state); m != nil || err != nil {
		t.Errorf("marker after rollback = %+v, %v", m, err)
	}
	r, err := ReadRollback(state)
	if err != nil || r == nil {
		t.Fatalf("rollback record = %v, %v", r, err)
	}
	want := Rollback{Version: "0.5.0", RestoredTo: "0.4.0", Reason: ReasonCrashLoop, Attempts: 4, At: at, Times: 1}
	if *r != want {
		t.Errorf("rollback record = %+v, want %+v", *r, want)
	}
	// Windows has no POSIX modes: the file takes its folder's access list.
	fi, err := os.Stat(filepath.Join(state, RollbackFile))
	if err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("rollback record mode %v, %v", fi.Mode(), err)
	}

	// The service manager starts A: a clean start that keeps the record.
	res = Boot(state, "0.4.0", exe, time.Now())
	if res.Action != BootClean {
		t.Fatalf("start of A: %+v", res)
	}
	if r2, _ := ReadRollback(state); r2 == nil || *r2 != want {
		t.Errorf("rollback record after A's start = %+v", r2)
	}
}

// TestBootSwapNeverHappened: a cut between the download and the swap.
func TestBootSwapNeverHappened(t *testing.T) {
	exe, state := install(t, "0.4.0")
	exe, _ = ResolveExe(exe)
	if err := copyBinary(exe, PreviousPath(exe, state)); err != nil {
		t.Fatal(err)
	}
	if err := WriteMarker(state, &Marker{From: "0.4.0", To: "0.5.0", Exe: exe, Previous: PreviousPath(exe, state)}); err != nil {
		t.Fatal(err)
	}
	left := filepath.Join(filepath.Dir(exe), "."+exeName+".update-123")
	if err := os.WriteFile(left, fakecli.Engine(t, "0.5.0")[:10], 0o600); err != nil {
		t.Fatal(err)
	}
	res := Boot(state, "0.4.0", exe, time.Now())
	if res.Action != BootClearNoRevert || res.Err != nil {
		t.Fatalf("boot = %+v", res)
	}
	unchanged(t, exe, state, "0.4.0")
	if r, _ := ReadRollback(state); r != nil {
		t.Errorf("rollback recorded without reverting: %+v", r)
	}
}

func TestBootCleanDeletesLeftovers(t *testing.T) {
	exe, state := install(t, "0.4.0")
	exe, _ = ResolveExe(exe)
	// A copy without a marker (a crash between confirming's two steps) and
	// a cut download.
	if err := copyBinary(exe, PreviousPath(exe, state)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(exe), "."+exeName+".update-9"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := Boot(state, "0.4.0", exe, time.Now())
	if res.Action != BootClean || res.Err != nil {
		t.Fatalf("boot = %+v", res)
	}
	unchanged(t, exe, state, "0.4.0")
}

func TestBootUnreadableMarker(t *testing.T) {
	exe, state := install(t, "0.4.0")
	exe, _ = ResolveExe(exe)
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, MarkerFile), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := Boot(state, "0.4.0", exe, time.Now())
	if res.Action != BootClean || res.Err == nil {
		t.Fatalf("boot = %+v", res)
	}
	unchanged(t, exe, state, "0.4.0")
}

func TestBootForeignMarkerLeftAlone(t *testing.T) {
	exe, state, m := trial(t)
	other, _ := install(t, "0.5.0")
	other, _ = ResolveExe(other)
	res := Boot(state, "0.5.0", other, time.Now())
	if res.Action != BootForeign {
		t.Fatalf("boot = %+v", res)
	}
	got, err := ReadMarker(state)
	if err != nil || got == nil || got.Attempts != m.Attempts {
		t.Errorf("marker = %+v, %v; want it untouched", got, err)
	}
	if _, err := os.Stat(m.Previous); err != nil {
		t.Errorf("the other binary's copy went: %v", err)
	}
	binaryIs(t, exe, "0.5.0")
}

// TestBootOfAnotherDataFolder: an engine of another data folder starts, and
// updates, with the binary on trial: the trial's copy stays, and its engine
// can still go back.
func TestBootOfAnotherDataFolder(t *testing.T) {
	exe, state, m := trial(t)
	other := t.TempDir()
	if res := Boot(other, "0.5.0", exe, time.Now()); res.Action != BootClean || res.Err != nil {
		t.Fatalf("boot = %+v", res)
	}
	st := &Staged{Path: filepath.Join(filepath.Dir(exe), "."+exeName+".update-2"), Version: "0.6.0"}
	if err := os.WriteFile(st.Path, fakecli.Engine(t, "0.6.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := &Updater{exe: exe, cfg: Config{StateDir: other, Version: "0.5.0", Now: time.Now}}
	m2, err := u.Install(st)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(other, m2, ReasonCrashLoop, time.Now()); err != nil {
		t.Fatal(err)
	}
	binaryIs(t, exe, "0.5.0")
	if _, err := Restore(state, m, ReasonCrashLoop, time.Now()); err != nil {
		t.Fatal(err)
	}
	binaryIs(t, exe, "0.4.0")
}

func TestBootRollbackWithoutCopy(t *testing.T) {
	exe, state, m := trial(t)
	m.Attempts = MaxAttempts
	if err := WriteMarker(state, m); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(m.Previous); err != nil {
		t.Fatal(err)
	}
	res := Boot(state, "0.5.0", exe, time.Now())
	if res.Action != BootRollback || res.Rollback != nil || res.Err == nil {
		t.Fatalf("boot = %+v", res)
	}
	// Nothing to go back to: B stays and the marker goes, so it does not
	// try again on every start.
	binaryIs(t, exe, "0.5.0")
	if got, _ := ReadMarker(state); got != nil {
		t.Errorf("marker = %+v", got)
	}
}

func TestConfirmRemovesMarkerAndCopy(t *testing.T) {
	exe, state, _ := trial(t)
	res := Boot(state, "0.5.0", exe, time.Now())
	if res.Action != BootArm {
		t.Fatalf("boot = %+v", res)
	}
	w := Arm(WatchdogConfig{StateDir: state, Marker: res.Marker, Started: time.Now(), Deadline: time.Hour})
	ok, err := w.Confirm()
	if !ok || err != nil {
		t.Fatalf("confirm = %v, %v", ok, err)
	}
	binaryIs(t, exe, "0.5.0")
	if names := dirNames(t, filepath.Dir(exe)); !slices.Equal(names, []string{exeName}) {
		t.Errorf("binary directory holds %v", names)
	}
	if m, _ := ReadMarker(state); m != nil {
		t.Errorf("marker after confirming = %+v", m)
	}
	// Confirming twice is harmless and says it was already done.
	if ok, err := w.Confirm(); ok || err != nil {
		t.Errorf("second confirm = %v, %v", ok, err)
	}
	// The next start is a clean one.
	if res := Boot(state, "0.5.0", exe, time.Now()); res.Action != BootClean {
		t.Errorf("next start = %+v", res)
	}
}

func TestWatchdogDeadlineRestores(t *testing.T) {
	exe, state, _ := trial(t)
	res := Boot(state, "0.5.0", exe, time.Now())
	if res.Action != BootArm {
		t.Fatalf("boot = %+v", res)
	}
	type expiry struct {
		r   *Rollback
		err error
	}
	expired := make(chan expiry, 1)
	// Started 150 ms ago with a 300 ms deadline: it fires about 150 ms from
	// now, counting from the process's start.
	started := time.Now().Add(-150 * time.Millisecond)
	w := Arm(WatchdogConfig{StateDir: state, Marker: res.Marker, Started: started, Deadline: 300 * time.Millisecond,
		Expired: func(r *Rollback, err error) { expired <- expiry{r, err} }})
	var got expiry
	select {
	case got = <-expired:
	case <-time.After(5 * time.Second):
		t.Fatal("the watchdog did not fire")
	}
	if elapsed := time.Since(started); elapsed < 300*time.Millisecond {
		t.Errorf("fired %v after the start, before the deadline", elapsed)
	}
	if got.err != nil || got.r == nil || got.r.Reason != ReasonDeadline || got.r.Version != "0.5.0" || got.r.RestoredTo != "0.4.0" || got.r.Attempts != 1 {
		t.Fatalf("expired with %+v, %v", got.r, got.err)
	}
	binaryIs(t, exe, "0.4.0")
	if m, _ := ReadMarker(state); m != nil {
		t.Errorf("marker after the deadline = %+v", m)
	}
	if r, _ := ReadRollback(state); r == nil || r.Reason != ReasonDeadline {
		t.Errorf("rollback record = %+v", r)
	}
	// A confirmation after the deadline changes nothing.
	if ok, err := w.Confirm(); ok || err != nil {
		t.Errorf("late confirm = %v, %v", ok, err)
	}
	binaryIs(t, exe, "0.4.0")
}

func TestWatchdogConfirmBeforeDeadline(t *testing.T) {
	exe, state, _ := trial(t)
	res := Boot(state, "0.5.0", exe, time.Now())
	fired := make(chan struct{}, 1)
	w := Arm(WatchdogConfig{StateDir: state, Marker: res.Marker, Started: time.Now(), Deadline: 200 * time.Millisecond,
		Expired: func(*Rollback, error) { fired <- struct{}{} }})
	if ok, err := w.Confirm(); !ok || err != nil {
		t.Fatalf("confirm = %v, %v", ok, err)
	}
	select {
	case <-fired:
		t.Fatal("the watchdog fired after confirming")
	case <-time.After(400 * time.Millisecond):
	}
	binaryIs(t, exe, "0.5.0")
}

func TestWatchdogStopKeepsMarker(t *testing.T) {
	exe, state, _ := trial(t)
	res := Boot(state, "0.5.0", exe, time.Now())
	fired := make(chan struct{}, 1)
	w := Arm(WatchdogConfig{StateDir: state, Marker: res.Marker, Started: time.Now(), Deadline: 100 * time.Millisecond,
		Expired: func(*Rollback, error) { fired <- struct{}{} }})
	w.Stop()
	select {
	case <-fired:
		t.Fatal("the watchdog fired after Stop")
	case <-time.After(300 * time.Millisecond):
	}
	if m, _ := ReadMarker(state); m == nil || m.Attempts != 1 {
		t.Errorf("marker = %+v, want it kept for the next start", m)
	}
	binaryIs(t, exe, "0.5.0")
}

func TestDeadlineDefault(t *testing.T) {
	if testKeyBuild() {
		t.Skip("a test build may stamp a shorter deadline")
	}
	if Deadline() != 60*time.Second {
		t.Errorf("Deadline() = %v", Deadline())
	}
}

func TestAutoUpdateHoldsRevertedVersion(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{})
	exe, state := install(t, "0.4.0")
	if err := WriteRollback(state, &Rollback{Version: "0.5.0", RestoredTo: "0.4.0", Reason: ReasonDeadline, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	u := s.updater(t, exe, state, "0.4.0")

	// The periodic check leaves it alone.
	res, err := u.Apply(context.Background(), ApplyOptions{Automatic: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Held == nil || res.Held.Version != "0.5.0" || res.Marker != nil || res.UpToDate || !res.Check.Newer {
		t.Fatalf("auto update = %+v", res)
	}
	if s.downloadedBinary() {
		t.Error("the reverted version was downloaded")
	}
	unchanged(t, exe, state, "0.4.0")

	// A newer version is not held back.
	s.publish("stable", "0.5.1", publishOpts{})
	res, err = u.Apply(context.Background(), ApplyOptions{Automatic: true})
	if err != nil || res.Held != nil || res.Marker == nil || res.Marker.To != "0.5.1" {
		t.Fatalf("auto update to 0.5.1 = %+v, %v", res, err)
	}
}

// TestExplicitUpdateAppliesRevertedVersion: a reverted version is applied
// only when asked.
func TestExplicitUpdateAppliesRevertedVersion(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{})
	exe, state := install(t, "0.4.0")
	if err := WriteRollback(state, &Rollback{Version: "0.5.0", RestoredTo: "0.4.0", Reason: ReasonCrashLoop, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	u := s.updater(t, exe, state, "0.4.0")
	res, err := u.Apply(context.Background(), ApplyOptions{})
	if err != nil || res.Held != nil || res.Marker == nil || res.Marker.To != "0.5.0" {
		t.Fatalf("explicit update = %+v, %v", res, err)
	}
	binaryIs(t, exe, "0.5.0")
}

// TestSkipReverted: a reverted version is held for a cooldown that
// doubles, up to a week.
func TestSkipReverted(t *testing.T) {
	at := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	r := &Rollback{Version: "0.5.0", At: at, Times: 1}
	third := &Rollback{Version: "0.5.0", At: at, Times: 3}
	many := &Rollback{Version: "0.5.0", At: at, Times: 10}
	cases := []struct {
		r    *Rollback
		v    string
		now  time.Time
		skip bool
	}{
		{nil, "0.5.0", at, false},
		{&Rollback{}, "0.5.0", at, false},
		{r, "0.5.0", at.Add(time.Hour), true},
		{r, "0.5.0", at.Add(23 * time.Hour), true},
		{r, "0.5.0", at.Add(24 * time.Hour), false},
		{r, "0.5.1", at, false},
		{r, "0.5.0-beta.1", at, false},
		{third, "0.5.0", at.Add(95 * time.Hour), true},
		{third, "0.5.0", at.Add(96 * time.Hour), false},
		{many, "0.5.0", at.Add(6 * 24 * time.Hour), true},
		{many, "0.5.0", at.Add(7 * 24 * time.Hour), false},
	}
	for _, c := range cases {
		if got := SkipReverted(c.r, c.v, c.now); got != c.skip {
			t.Errorf("SkipReverted(%+v, %q, +%v) = %v", c.r, c.v, c.now.Sub(at), got)
		}
	}
}

// A second rollback of the same version counts as the second in a row.
func TestRestoreCountsRepeatedRollbacks(t *testing.T) {
	exe, state, m := trial(t)
	if r, err := Restore(state, m, ReasonDeadline, time.Now()); err != nil || r.Times != 1 {
		t.Fatalf("first rollback = %+v, %v", r, err)
	}
	if err := copyBinary(exe, PreviousPath(exe, state)); err != nil {
		t.Fatal(err)
	}
	if r, err := Restore(state, m, ReasonDeadline, time.Now()); err != nil || r.Times != 2 {
		t.Fatalf("second rollback = %+v, %v", r, err)
	}
}

// On a disk where the record cannot be written, the previous binary is
// still put back (the rename needs no space), and the result says so.
func TestRestoreWithoutTheRecord(t *testing.T) {
	exe, state, m := trial(t)
	// The record's path is a directory: writing it fails as on a full disk.
	if err := os.Mkdir(filepath.Join(state, RollbackFile), 0o700); err != nil {
		t.Fatal(err)
	}
	r, err := Restore(state, m, ReasonDeadline, time.Now())
	if r == nil || err == nil {
		t.Fatalf("restore = %+v, %v; want the rollback and the record's error", r, err)
	}
	binaryIs(t, exe, "0.4.0")
	if mk, _ := ReadMarker(state); mk != nil {
		t.Errorf("marker after the rollback = %+v", mk)
	}
}

// A start whose attempt cannot be saved rolls back at once instead of
// starting with a count that never grows.
func TestBootUnsavedAttemptRollsBack(t *testing.T) {
	exe, state, _ := trial(t)
	saveAttempt = func(string, *Marker) error { return syscall.ENOSPC }
	t.Cleanup(func() { saveAttempt = WriteMarker })
	res := Boot(state, "0.5.0", exe, time.Now())
	if res.Action != BootRollback || res.Rollback == nil || res.Err == nil {
		t.Fatalf("boot = %+v", res)
	}
	binaryIs(t, exe, "0.4.0")
}

// While another process holds the update lock, a start reads, counts and
// deletes nothing.
func TestBootWaitsForTheUpdateLock(t *testing.T) {
	exe, state, _ := trial(t)
	leftover := filepath.Join(filepath.Dir(exe), "."+exeName+".update-2")
	if err := os.WriteFile(leftover, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Lock(state)
	if err != nil {
		t.Fatal(err)
	}
	res := boot(state, "0.5.0", exe, time.Now(), 100*time.Millisecond)
	if res.Action != BootBusy {
		t.Fatalf("boot while locked = %+v", res)
	}
	if m, _ := ReadMarker(state); m == nil || m.Attempts != 0 {
		t.Errorf("marker while locked = %+v", m)
	}
	if _, err := os.Stat(leftover); err != nil {
		t.Errorf("download deleted while locked: %v", err)
	}
	if _, err := os.Stat(PreviousPath(exe, state)); err != nil {
		t.Errorf("copy deleted while locked: %v", err)
	}
	_ = l.Unlock()
	if res := boot(state, "0.5.0", exe, time.Now(), time.Second); res.Action != BootArm {
		t.Fatalf("boot after unlock = %+v", res)
	}
}

// Progress moves the deadline on, up to MaxStartup from the start.
func TestWatchdogProgressMovesTheDeadline(t *testing.T) {
	_, state, _ := trial(t)
	m, _ := ReadMarker(state)
	fired := make(chan time.Time, 1)
	started := time.Now()
	w := Arm(WatchdogConfig{StateDir: state, Marker: m, Started: started, Deadline: 300 * time.Millisecond, MaxStartup: 5 * time.Second,
		Expired: func(*Rollback, error) { fired <- time.Now() }})
	// Progress every 100 ms for 900 ms: three deadlines' worth.
	for range 9 {
		time.Sleep(100 * time.Millisecond)
		w.Progress()
	}
	select {
	case <-fired:
		t.Fatal("fired while the start made progress")
	default:
	}
	last := time.Now()
	select {
	case at := <-fired:
		if at.Sub(last) < 250*time.Millisecond {
			t.Errorf("fired %v after the last progress", at.Sub(last))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not fire once the progress stopped")
	}

	// With progress that never stops, MaxStartup ends it.
	exe2, state2, _ := trial(t)
	_ = exe2
	m2, _ := ReadMarker(state2)
	fired2 := make(chan time.Time, 1)
	started = time.Now()
	w2 := Arm(WatchdogConfig{StateDir: state2, Marker: m2, Started: started, Deadline: 300 * time.Millisecond, MaxStartup: 700 * time.Millisecond,
		Expired: func(*Rollback, error) { fired2 <- time.Now() }})
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case at := <-fired2:
			if d := at.Sub(started); d < 700*time.Millisecond {
				t.Errorf("fired %v after the start, before MaxStartup", d)
			}
			return
		case <-tick.C:
			w2.Progress()
		case <-time.After(5 * time.Second):
			t.Fatal("MaxStartup did not end the start")
		}
	}
}

// A marker that cannot be read (not a damaged one) stays with the copy of
// the previous binary: a later start may read it and roll back.
func TestBootUnreadableMarkerStays(t *testing.T) {
	state, bin := t.TempDir(), t.TempDir()
	exe := filepath.Join(bin, "koecode")
	for _, p := range []string{exe, PreviousPath(exe, state)} {
		if err := os.WriteFile(p, []byte("binary"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteMarker(state, &Marker{From: "1.0.0", To: "1.1.0", Exe: exe, Previous: PreviousPath(exe, state)}); err != nil {
		t.Fatal(err)
	}
	undo := denied.Reads(t, filepath.Join(state, MarkerFile))
	if res := Boot(state, "1.1.0", exe, time.Now()); res.Err == nil {
		t.Error("the failure was not told")
	}
	undo()
	if m, err := ReadMarker(state); err != nil || m == nil {
		t.Errorf("marker %+v, %v", m, err)
	}
	if _, err := os.Stat(PreviousPath(exe, state)); err != nil {
		t.Errorf("the previous binary: %v", err)
	}
}
