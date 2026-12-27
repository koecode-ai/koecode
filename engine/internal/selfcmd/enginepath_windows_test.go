// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package selfcmd

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// holdEnv makes TestHoldStdin wait for its stdin to end: a program that
// runs from a file for as long as the test wants.
const holdEnv = "KOECODE_SELFCMD_HOLD"

func TestHoldStdin(t *testing.T) {
	if os.Getenv(holdEnv) == "" {
		t.Skip("run by TestSoloDirOverARunningBinary")
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// An agent's hook may be running the folder's binary when the engine was
// updated: Windows refuses the rename over it, and the folder serves with
// that binary until the next call, which renews it once it has ended.
func TestSoloDirOverARunningBinary(t *testing.T) {
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	solo := filepath.Join(dir, soloDirName)
	if err := os.MkdirAll(solo, 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(solo, "koecode.exe")
	if err := copyBinary(testExe, old); err != nil {
		t.Fatal(err)
	}
	hook := exec.Command(old, "-test.run=^TestHoldStdin$")
	hook.Env = append(os.Environ(), holdEnv+"=1")
	stdin, err := hook.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := hook.Start(); err != nil {
		t.Fatal(err)
	}
	ended := false
	end := func() {
		if !ended {
			ended = true
			_ = stdin.Close()
			_ = hook.Wait()
		}
	}
	defer end()

	self := filepath.Join(dir, "koecode.exe")
	if err := os.WriteFile(self, []byte("engine v2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := soloDir(solo, self, "koecode.exe"); err != nil {
		t.Fatalf("over a running binary: %v", err)
	}
	if sameBinary(old, self) || !holdsOnly(solo, "koecode.exe") {
		t.Fatalf("replaced under the running hook, or left more than the binary")
	}
	end()
	if err := soloDir(solo, self, "koecode.exe"); err != nil || !sameBinary(old, self) {
		t.Fatalf("after the hook ended: %v, renewed %v", err, sameBinary(old, self))
	}
}
