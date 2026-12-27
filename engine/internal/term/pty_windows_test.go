// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
)

// Closing a console whose probe does not answer (its console hangs) ends
// the probe: a Canonical waiting for the answer gets false, and Close
// returns without waiting for it.
func TestCloseEndsAWaitingCanonical(t *testing.T) {
	c, err := platform.NewConsole(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	asked := filepath.Join(t.TempDir(), "asked")
	cmd := exec.Command(exe)
	// The test binary's TestMain runs as the silent probe (silentProbeEnv).
	cmd.Env = append(os.Environ(), "KOECODE_TEST_SILENT_PROBE="+asked)
	probe, err := platform.StartConsoleProbe(cmd)
	if err != nil {
		t.Fatal(err)
	}
	p := &winPTY{c: c, probe: probe}
	canonical := make(chan bool, 1)
	go func() { canonical <- p.Canonical() }()
	for !platform.FileExists(asked) {
		time.Sleep(5 * time.Millisecond)
	}
	closed := make(chan error, 1)
	go func() { closed <- p.Close() }()
	select {
	case <-closed:
	case <-time.After(30 * time.Second):
		t.Fatal("Close waits for the probe's answer")
	}
	if <-canonical {
		t.Fatal("a probe that never answered reads as canonical")
	}
}
