// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/updater"
)

// updateTrial lays out an update from 0.4.0 to 0.5.0 already swapped in, as
// updater.Install leaves it: the binary (B), its copy of A and the marker
// with attempts, in the state directory of the data folder data.
func updateTrial(t *testing.T, data string, attempts int) (exe string, m *updater.Marker) {
	t.Helper()
	dir := t.TempDir()
	exe = filepath.Join(dir, "koecode")
	if err := os.WriteFile(exe, []byte("binary 0.5.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	exe, err := updater.ResolveExe(exe)
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := platform.DefaultDirs(data)
	if err != nil {
		t.Fatal(err)
	}
	prev := updater.PreviousPath(exe, dirs.State)
	if err := os.WriteFile(prev, []byte("binary 0.4.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	m = &updater.Marker{From: "0.4.0", To: "0.5.0", Exe: exe, Previous: prev, Attempts: attempts, Started: time.Now().UTC()}
	if err := updater.WriteMarker(dirs.State, m); err != nil {
		t.Fatal(err)
	}
	return exe, m
}

func stateDir(t *testing.T, data string) string {
	t.Helper()
	dirs, err := platform.DefaultDirs(data)
	if err != nil {
		t.Fatal(err)
	}
	return dirs.State
}

func fileIs(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", path, got, want)
	}
}

// TestServeConfirmsUpdate: B starts, listens, recovers its sessions and
// confirms; the marker and the copy go.
func TestServeConfirmsUpdate(t *testing.T) {
	data := t.TempDir()
	exe, m := updateTrial(t, data, 0)
	exited := make(chan int, 1)
	r := startServeAt(t, data, t.TempDir(), script.Script{}, func(h *serveHooks) {
		h.update = &updateHooks{exe: exe, version: "0.5.0", deadline: time.Hour, exit: func(c int) { exited <- c }}
	})
	if got, err := updater.ReadMarker(stateDir(t, data)); err != nil || got != nil {
		t.Errorf("marker after confirming = %+v, %v", got, err)
	}
	if _, err := os.Stat(m.Previous); !os.IsNotExist(err) {
		t.Errorf("previous copy after confirming: %v", err)
	}
	fileIs(t, exe, "binary 0.5.0")
	if !strings.Contains(r.stderr.String(), "Update to version 0.5.0 confirmed") {
		t.Errorf("stderr does not say it confirmed:\n%s", r.stderr.String())
	}
	// It answers as any engine.
	if code, _, errOut := r.cli(t, "status"); code != 0 {
		t.Errorf("status = %d: %s", code, errOut)
	}
	select {
	case c := <-exited:
		t.Errorf("exited with %d after confirming", c)
	default:
	}
}

// TestServeRollsBackCrashLoop: the fourth start of a B that never confirmed
// restores A before opening anything and exits.
func TestServeRollsBackCrashLoop(t *testing.T) {
	data := t.TempDir()
	exe, m := updateTrial(t, data, updater.MaxAttempts)
	fake := fakeprovider.New(t, script.Script{})
	testHooks.serve = &serveHooks{
		providers: func() []provider.Provider { return fake.Providers() },
		hosts:     func(context.Context) pairlink.LinkHosts { return pairlink.LinkHosts{IPs: []string{"192.0.2.1"}} },
		update:    &updateHooks{exe: exe, version: "0.5.0", deadline: time.Hour, exit: func(int) { t.Error("exit called") }},
	}
	t.Cleanup(func() { testHooks.serve = nil })
	sock := filepath.Join(testutil.SocketDir(t), "run", SocketName)
	var errb lockedBuffer
	env := &cliEnv{hooks: testHooks, stdin: strings.NewReader(""), stdout: &errb, stderr: &errb}
	code := dispatch(env, []string{"serve", "--data-dir", data, "--socket", sock, "--listen", "none"})
	if code == 0 {
		t.Fatalf("serve ended with 0 after rolling back:\n%s", errb.String())
	}
	fileIs(t, exe, "binary 0.4.0")
	if _, err := os.Stat(m.Previous); !os.IsNotExist(err) {
		t.Errorf("previous copy after restoring: %v", err)
	}
	state := stateDir(t, data)
	if got, _ := updater.ReadMarker(state); got != nil {
		t.Errorf("marker after rolling back = %+v", got)
	}
	rb, err := updater.ReadRollback(state)
	if err != nil || rb == nil || rb.Version != "0.5.0" || rb.RestoredTo != "0.4.0" || rb.Reason != updater.ReasonCrashLoop {
		t.Fatalf("rollback record = %+v, %v", rb, err)
	}
	if want := rolledBackMessage(rb); !strings.Contains(errb.String(), want) {
		t.Errorf("stderr does not say %q:\n%s", want, errb.String())
	}
	// Nothing was opened: no socket, no identity.
	if _, err := os.Stat(sock); !os.IsNotExist(err) {
		t.Errorf("socket after rolling back: %v", err)
	}
}

// TestServeWatchdogDeadline: a B whose deadline passes before it confirms
// is replaced by A and the process exits. The deadline is already over when
// the engine starts, so it fires while the engine is starting.
func TestServeWatchdogDeadline(t *testing.T) {
	data := t.TempDir()
	exe, m := updateTrial(t, data, 0)
	exited := make(chan int, 1)
	r := startServeAt(t, data, t.TempDir(), script.Script{}, func(h *serveHooks) {
		h.update = &updateHooks{exe: exe, version: "0.5.0", started: time.Now().Add(-time.Hour), deadline: time.Nanosecond,
			exit: func(c int) { exited <- c }}
	})
	select {
	case c := <-exited:
		if c == 0 {
			t.Errorf("exited with 0")
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("the watchdog did not exit:\n%s", r.stderr.String())
	}
	fileIs(t, exe, "binary 0.4.0")
	if _, err := os.Stat(m.Previous); !os.IsNotExist(err) {
		t.Errorf("previous copy after restoring: %v", err)
	}
	state := stateDir(t, data)
	if got, _ := updater.ReadMarker(state); got != nil {
		t.Errorf("marker after the deadline = %+v", got)
	}
	rb, err := updater.ReadRollback(state)
	if err != nil || rb == nil || rb.Reason != updater.ReasonDeadline || rb.Attempts != 1 {
		t.Fatalf("rollback record = %+v, %v", rb, err)
	}
	if strings.Contains(r.stderr.String(), "Update to version 0.5.0 confirmed") {
		t.Errorf("confirmed after the deadline:\n%s", r.stderr.String())
	}
	if want := rolledBackMessage(rb); !strings.Contains(r.stderr.String(), want) {
		t.Errorf("stderr does not say %q:\n%s", want, r.stderr.String())
	}
}

// TestServeDropsMarkerOfUnfinishedSwap: the swap never happened, A starts
// with the marker of B: it is dropped with its copy, nothing reverted.
func TestServeDropsMarkerOfUnfinishedSwap(t *testing.T) {
	data := t.TempDir()
	exe, m := updateTrial(t, data, 0)
	if err := os.WriteFile(exe, []byte("binary 0.4.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	startServeAt(t, data, t.TempDir(), script.Script{}, func(h *serveHooks) {
		h.update = &updateHooks{exe: exe, version: "0.4.0", deadline: time.Hour, exit: func(int) { t.Error("exit called") }}
	})
	state := stateDir(t, data)
	if got, _ := updater.ReadMarker(state); got != nil {
		t.Errorf("marker = %+v", got)
	}
	if _, err := os.Stat(m.Previous); !os.IsNotExist(err) {
		t.Errorf("previous copy: %v", err)
	}
	if rb, _ := updater.ReadRollback(state); rb != nil {
		t.Errorf("rollback recorded: %+v", rb)
	}
	fileIs(t, exe, "binary 0.4.0")
}

// TestServeAppEngineLeavesUpdatesAlone: the engine inside the Mac app is
// the app's to update (Sparkle): it reads no marker, not even one that
// would roll back a standalone engine, and its updater is off.
func TestServeAppEngineLeavesUpdatesAlone(t *testing.T) {
	data := t.TempDir()
	_, m := updateTrial(t, data, updater.MaxAttempts)
	app := filepath.Join(t.TempDir(), "KoeCode.app", "Contents", "MacOS")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(app, "koecode")
	if err := os.WriteFile(exe, []byte("binary 0.5.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := startServeAt(t, data, t.TempDir(), script.Script{}, func(h *serveHooks) {
		h.update = &updateHooks{exe: exe, version: "0.5.0", deadline: time.Hour, exit: func(int) { t.Error("exit called") }}
	})
	if k := updater.KindOf(r.engine.updateOff); k != updater.ErrManagedByApp {
		t.Errorf("updateOff = %v (%v), want managed_by_app", r.engine.updateOff, k)
	}
	if r.engine.watchdog != nil {
		t.Error("the app's engine armed a watchdog")
	}
	if got, err := updater.ReadMarker(stateDir(t, data)); err != nil || got == nil || got.Attempts != m.Attempts {
		t.Errorf("marker = %+v, %v; want it untouched", got, err)
	}
	fileIs(t, m.Previous, "binary 0.4.0")
	fileIs(t, exe, "binary 0.5.0")
}

// TestServeEmbeddedFlag: an embedded engine leaves updates to the app.
func TestServeEmbeddedFlag(t *testing.T) {
	var errb strings.Builder
	o, err := parseServeFlags(&cliEnv{hooks: testHooks, stderr: &errb}, []string{"--embedded"})
	if err != nil || !o.embedded {
		t.Fatalf("--embedded: %+v, %v (%s)", o, err, errb.String())
	}
	if o, _ = parseServeFlags(&cliEnv{hooks: testHooks, stderr: &errb}, nil); o.embedded {
		t.Error("embedded without the flag")
	}
	if k := updater.KindOf(updater.Disabled("/home/u/.local/bin/koecode", true, "1.0.0")); k != updater.ErrManagedByApp {
		t.Errorf("embedded engine: %v", k)
	}
}
