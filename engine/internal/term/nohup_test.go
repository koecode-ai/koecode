// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package term

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// An engine started with SIGHUP ignored (nohup) still hangs up its
// terminals: the Close tests pass in a process that inherited SIGHUP
// ignored, as `nohup go test` makes it. Before platform reset it for the
// children, every shell inherited it ignored: the tree ended on SIGTERM
// (exit -15, want -SIGHUP) and an interactive shell, which ignores
// SIGTERM, only on SIGKILL after the whole grace period.
func TestCloseWithSIGHUPIgnoredByTheEngine(t *testing.T) {
	// sh's trap '' sets SIGHUP ignored, and exec keeps it so for the test
	// binary, as nohup does. The run names only the Close tests, so it does
	// not start this one again.
	cmd := exec.Command("/bin/sh", "-c", `trap '' HUP; exec "$0" "$@"`, os.Args[0],
		"-test.run", "^(TestCloseLeavesNoDescendants|TestCloseInteractiveShellIsQuick)$", "-test.count", "1", "-test.v")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the Close tests with SIGHUP ignored: %v\n%s", err, out)
	}
	for _, name := range []string{"TestCloseLeavesNoDescendants", "TestCloseInteractiveShellIsQuick"} {
		if !strings.Contains(string(out), "--- PASS: "+name+" ") {
			t.Fatalf("%s did not run with SIGHUP ignored:\n%s", name, out)
		}
	}
}
