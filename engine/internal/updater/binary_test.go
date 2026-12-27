// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// envRunning makes TestHelperRunning a running binary: it waits until its
// stdin closes.
const envRunning = "KOECODE_UPDATER_TEST_RUNNING"

// TestHelperRunning is the program the tests run from a binary they swap.
func TestHelperRunning(t *testing.T) {
	if os.Getenv(envRunning) == "" {
		t.Skip("run by TestSwapRunningBinaries")
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// running is a process running a binary the test swaps.
type running struct {
	cmd *exec.Cmd
	in  io.WriteCloser
}

// runBinary runs the test binary copied at exe as TestHelperRunning; it
// stops at the end of the test at the latest.
func runBinary(t *testing.T, exe string) *running {
	t.Helper()
	cmd := exec.Command(exe, "-test.run=^TestHelperRunning$")
	cmd.Env = append(os.Environ(), envRunning+"=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r := &running{cmd: cmd, in: in}
	t.Cleanup(r.stop)
	return r
}

// stop ends the process and waits for it, so its binary is free.
func (r *running) stop() {
	if r.in != nil {
		_ = r.in.Close()
		_ = r.cmd.Wait()
		r.in = nil
	}
}

// variant is the test binary with a mark appended: a binary that still runs
// and whose bytes say which one it is.
func variant(t *testing.T, self []byte, mark string, path string) []byte {
	t.Helper()
	b := append(slices.Clone(self), mark...)
	if err := os.WriteFile(path, b, 0o755); err != nil {
		t.Fatal(err)
	}
	return b
}

func isBinary(t *testing.T, path string, want []byte, name string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is not %s", path, name)
	}
}

// TestSwapRunningBinaries: an update, its confirmation, a second update and
// its rollback, with the binaries running as Windows runs them under
// `koecode service run`: the supervisor keeps running the first one the
// whole time, and the engine runs the installed one. Windows refuses to
// delete a running binary or to rename over its last name, so this is the
// test of swap and retire there; on Unix it runs the same path. Once
// nothing runs them, the next start leaves only the binary.
func TestSwapRunningBinaries(t *testing.T) {
	exe := filepath.Join(t.TempDir(), exeName)
	state := filepath.Join(t.TempDir(), "state")
	a := variant(t, selfBinary, "A", exe)
	exe, _ = ResolveExe(exe)
	stage := func(mark string) (*Staged, []byte) {
		path := leftoverName(exe) // any name next to exe
		return &Staged{Path: path, Version: mark}, variant(t, selfBinary, mark, path)
	}

	supervisor := runBinary(t, exe)
	engine := runBinary(t, exe)

	// A → B while A runs twice.
	stB, b := stage("B")
	u := &Updater{cfg: Config{StateDir: state, Version: "A", Now: time.Now}, exe: exe}
	m, err := u.Install(stB)
	if err != nil {
		t.Fatalf("installing B over a running A: %v", err)
	}
	isBinary(t, exe, b, "B")
	isBinary(t, m.Previous, a, "A")
	engine.stop()
	engine = runBinary(t, exe)
	if err := Confirm(state, m); err != nil {
		t.Fatalf("confirming B while the supervisor runs A: %v", err)
	}
	if _, err := os.Stat(m.Previous); !os.IsNotExist(err) {
		t.Fatalf("the copy of A is still at %s: %v", m.Previous, err)
	}

	// B → C while B runs (its only name) and the supervisor still runs A.
	stC, c := stage("C")
	u.cfg.Version = "B"
	m, err = u.Install(stC)
	if err != nil {
		t.Fatalf("installing C over a running B: %v", err)
	}
	isBinary(t, exe, c, "C")
	engine.stop()
	engine = runBinary(t, exe)

	// C does not confirm: back to B, while C runs.
	r, err := Restore(state, m, ReasonDeadline, time.Now())
	if r == nil || err != nil {
		t.Fatalf("restoring B over a running C: %v, %v", r, err)
	}
	isBinary(t, exe, b, "B")

	engine.stop()
	supervisor.stop()
	if res := Boot(state, "B", exe, time.Now()); res.Action != BootClean {
		t.Fatalf("boot = %+v", res)
	}
	if names := dirNames(t, filepath.Dir(exe)); !slices.Equal(names, []string{exeName}) {
		t.Errorf("binary directory holds %v, want only %s", names, exeName)
	}
}
