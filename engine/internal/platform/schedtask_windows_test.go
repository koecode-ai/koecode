// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// TestReadScheduledTask reads a task the test makes, with its program and
// arguments, asks for one that is not there and for one of a folder that
// is not there, and gets a failure that is not «not there» as that error:
// schtasks /Query exits with 1 for all of them.
func TestReadScheduledTask(t *testing.T) {
	path := fmt.Sprintf(`\KoeCode-tests\Exists %d`, os.Getpid())
	out, err := exec.Command("schtasks", "/Create", "/TN", path, "/TR", `"C:\Program Files\x y\run.exe" service run --embedded --data-dir "C:\a b\\"`, "/SC", "ONCE", "/ST", "00:00", "/F").CombinedOutput()
	if err != nil {
		t.Fatalf("schtasks /Create: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("schtasks", "/Delete", "/TN", path, "/F").Run() })

	// schtasks splits /TR into the program, kept with its quotes (measured
	// on Windows 11), and its arguments.
	want := ScheduledTask{Command: `"C:\Program Files\x y\run.exe"`, Arguments: `service run --embedded --data-dir "C:\a b\\"`}
	if task, ok, err := ReadScheduledTask(path); task != want || !ok || err != nil {
		t.Errorf("%s: %+v, %v, %v; want %+v", path, task, ok, err, want)
	}
	for _, missing := range []string{path + " not", `\KoeCode-tests-not-there\Exists`} {
		if task, ok, err := ReadScheduledTask(missing); task != (ScheduledTask{}) || ok || err != nil {
			t.Errorf("%s: %+v, %v, %v; want not there", missing, task, ok, err)
		}
	}
	// A folder's name past the limit: the Task Scheduler answers
	// ERROR_INVALID_NAME (measured on Windows 11).
	if _, ok, err := ReadScheduledTask(`\` + strings.Repeat("x", 300) + `\Exists`); ok || !errors.Is(err, windows.ERROR_INVALID_NAME) {
		t.Errorf("an invalid name: %v, %v; want ERROR_INVALID_NAME", ok, err)
	}
}
