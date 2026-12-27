// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package testbin

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	// envHelper names the file where the helper writes the path it built.
	envHelper = "TESTBIN_HELPER"
	// envNoMain makes TestMain run the tests without Main.
	envNoMain = "TESTBIN_NO_MAIN"
	// prefix of this package's builds, its own so no other test's
	// folders are swept.
	prefix   = "testbin-check"
	helloPkg = "koecode.ai/engine/internal/testutil/testbin/testdata/hello"
)

func TestMain(m *testing.M) {
	if os.Getenv(envNoMain) != "" {
		os.Exit(m.Run())
	}
	Main(m)
}

// TestHelperBuild is run by the other tests as a child test binary: it
// builds hello and writes where.
func TestHelperBuild(t *testing.T) {
	out := os.Getenv(envHelper)
	if out == "" {
		t.Skip("run by TestRunLeavesNoFolder")
	}
	path := Build(t, prefix, "hello", helloPkg)
	if again := Build(t, prefix, "hello", helloPkg); again != path {
		t.Fatalf("built twice: %s and %s", path, again)
	}
	if err := os.WriteFile(out, []byte(path), 0o600); err != nil {
		t.Fatal(err)
	}
}

// helper runs TestHelperBuild in a child test binary and returns its pid,
// the path it built and its output.
func helper(t *testing.T, env ...string) (pid int, built string, out string, err error) {
	t.Helper()
	pathFile := filepath.Join(t.TempDir(), "path")
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperBuild$", "-test.v")
	cmd.Env = append(os.Environ(), append([]string{envHelper + "=" + pathFile}, env...)...)
	b, err := cmd.CombinedOutput()
	p, _ := os.ReadFile(pathFile)
	return cmd.Process.Pid, string(p), string(b), err
}

// TestRunLeavesNoFolder: a test binary that built a program removes its
// folder when its tests end, and no folder of its pid is left in TempDir.
func TestRunLeavesNoFolder(t *testing.T) {
	pid, built, out, err := helper(t)
	if err != nil || built == "" {
		t.Fatalf("helper: %v\n%s", err, out)
	}
	if !strings.HasPrefix(filepath.Base(filepath.Dir(built)), fmt.Sprintf("%s-%d-", prefix, pid)) {
		t.Errorf("built %s, want it in a %s-%d-* folder", built, prefix, pid)
	}
	if _, err := os.Stat(filepath.Dir(built)); !os.IsNotExist(err) {
		t.Errorf("%s is left after the run (%v)", filepath.Dir(built), err)
	}
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), fmt.Sprintf("%s-%d-*", prefix, pid))); len(left) != 0 {
		t.Errorf("left in TempDir: %v", left)
	}
}

// TestBuildNeedsMain: without Main in TestMain, Build fails the test and
// builds nothing.
func TestBuildNeedsMain(t *testing.T) {
	pid, built, out, err := helper(t, envNoMain+"=1")
	if err == nil || built != "" || !strings.Contains(out, "testbin.Main") {
		t.Fatalf("helper without Main: err %v, built %q\n%s", err, built, out)
	}
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), fmt.Sprintf("%s-%d-*", prefix, pid))); len(left) != 0 {
		t.Errorf("left in TempDir: %v", left)
	}
}

// TestSweep: the folders of test binaries that are no longer running go;
// those of running ones, and names of another form, stay.
func TestSweep(t *testing.T) {
	// This test binary, running no test: a process that ends, on every
	// system.
	ended := exec.Command(os.Args[0], "-test.run=^$")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	mk := func(name string) string {
		d := filepath.Join(os.TempDir(), name)
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(d) })
		return d
	}
	dead := mk(fmt.Sprintf("%s-%d-1", prefix, ended.Process.Pid))
	ours := mk(fmt.Sprintf("%s-%d-1", prefix, os.Getpid()))
	parent := mk(fmt.Sprintf("%s-%d-1", prefix, os.Getppid()))
	other := mk(prefix + "-12345")
	Sweep(prefix)
	if _, err := os.Stat(dead); !os.IsNotExist(err) {
		t.Errorf("%s of an ended process is left", dead)
	}
	for _, d := range []string{ours, parent, other} {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s was removed: %v", d, err)
		}
	}
}
