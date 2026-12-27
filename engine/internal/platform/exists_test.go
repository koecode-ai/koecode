// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
)

func TestProcessExists(t *testing.T) {
	if !ProcessExists(os.Getpid()) {
		t.Fatal("this process does not exist")
	}
	// Another user's process (EPERM, access denied) exists too: init on
	// Unix, the System process on Windows.
	other := 1
	if runtime.GOOS == "windows" {
		other = 4
	}
	if !ProcessExists(other) {
		t.Fatalf("pid %d does not exist", other)
	}
	// The test binary itself, running no test, as a child that ends.
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if ProcessExists(cmd.Process.Pid) {
		t.Fatal("a reaped child still exists")
	}
	if ProcessExists(0) || ProcessExists(-1) {
		t.Fatal("non-positive pids exist")
	}
}
