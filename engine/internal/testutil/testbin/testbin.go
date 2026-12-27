// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package testbin builds the programs a test binary runs (fakeclaude,
// fakeopencode, the e2e's koecode): each once per test binary, in its own
// temporary folder, which Main removes when the tests end.
//
// A package whose tests call Build has
//
//	func TestMain(m *testing.M) { testbin.Main(m) }
//
// (or calls Run from a TestMain that does more); Build fails the test
// otherwise, so a build is never left behind by a normal run. A run that
// does not reach the end (a panic, -timeout, a kill) leaves its folders: the
// next Build of the same prefix removes those of test binaries that are no
// longer running.
//
// A test binary under Main or Run also acts as the engine's binary for the
// commands the agents run of it (selfcmd: `<test binary> statusline …`),
// so that a session of a test runs them without building the engine.
package testbin

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/selfcmd"
)

var (
	mu     sync.Mutex
	inMain bool
	builds = map[string]*build{}
	dirs   []string
	// startEnv and goTool are the environment the test binary started
	// with and the go it found then: a build uses them, not what a test
	// changed since (a HOME of its own would move Go's module cache, a
	// PATH of its own would hide go).
	startEnv []string
	goTool   = "go"
)

type build struct {
	once sync.Once
	path string
	err  error
}

// Main runs the tests, removes every folder Build made and exits with the
// tests' code.
func Main(m *testing.M) {
	os.Exit(Run(m))
}

// Run runs the tests, removes every folder Build made and returns the
// tests' exit code, for a TestMain that does more than Main. A test binary
// started with a command (a first argument that is not a flag) runs it
// when it is one of the engine's (selfcmd.Serve) and fails otherwise:
// it never runs its tests again.
func Run(m *testing.M) int {
	selfcmd.Serve(os.Args[1:])
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		fmt.Fprintf(os.Stderr, "testbin: %s is not one of the engine's commands\n", os.Args[1])
		return 2
	}
	noRaceExitSleep()
	mu.Lock()
	inMain = true
	startEnv = os.Environ()
	if exe, err := exec.LookPath("go"); err == nil {
		goTool = exe
	}
	mu.Unlock()
	defer Cleanup()
	return m.Run()
}

// noRaceExitSleep keeps the race detector of the programs the tests start
// from sleeping before they exit: built with -race, a program that ends
// with 0 sleeps a second first (GORACE's atexit_sleep_ms), and a session of
// a test runs this binary for every hook and statusLine, which the agent
// waits for. It sets GORACE for those programs only: this binary read it
// when it started.
func noRaceExitSleep() {
	v := os.Getenv("GORACE")
	if strings.Contains(v, "atexit_sleep_ms") {
		return
	}
	_ = os.Setenv("GORACE", strings.TrimSpace(v+" atexit_sleep_ms=0"))
}

// Cleanup removes every folder Build made in this process.
func Cleanup() {
	mu.Lock()
	defer mu.Unlock()
	for _, d := range dirs {
		_ = os.RemoveAll(d)
	}
	dirs = nil
}

// Build compiles the package pkg (an import path) once per test binary as
// <TempDir>/<prefix>-<pid>-*/<name> and returns its path.
func Build(t testing.TB, prefix, name, pkg string) string {
	t.Helper()
	mu.Lock()
	if !inMain {
		mu.Unlock()
		t.Fatalf("testbin: building %s needs `func TestMain(m *testing.M) { testbin.Main(m) }` in this package, which removes the build when the tests end", pkg)
	}
	b := builds[pkg]
	if b == nil {
		b = &build{}
		builds[pkg] = b
	}
	mu.Unlock()
	b.once.Do(func() {
		var dir string
		dir, b.err = BuildAll(prefix, Program{Name: name, Pkg: pkg})
		b.path = filepath.Join(dir, ExeName(name))
	})
	if b.err != nil {
		t.Fatal(b.err)
	}
	return b.path
}

// ExeName is the file name of the program name: with .exe on Windows,
// which finds and starts a program by that extension (PATHEXT), as it is
// elsewhere.
func ExeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// Program is a program BuildAll builds.
type Program struct {
	// Name is the executable's file name, without .exe (ExeName adds it
	// on Windows).
	Name string
	// Pkg is the package's import path.
	Pkg string
	// Tags are its build tags (go build -tags), if any.
	Tags string
}

// BuildAll builds the programs into one new folder <TempDir>/<prefix>-<pid>-*
// and returns it, for a TestMain that builds before running its tests with
// Run, which removes the folder; Cleanup removes it otherwise. It first
// sweeps the prefix's folders of ended test binaries (Sweep).
func BuildAll(prefix string, progs ...Program) (string, error) {
	Sweep(prefix)
	dir, err := os.MkdirTemp("", fmt.Sprintf("%s-%d-", prefix, os.Getpid()))
	if err != nil {
		return "", err
	}
	mu.Lock()
	dirs = append(dirs, dir)
	mu.Unlock()
	for _, p := range progs {
		// No VCS stamp: a double does not need it, and a test may have
		// pointed git elsewhere (GIT_DIR) when it builds one.
		args := []string{"build", "-buildvcs=false"}
		if p.Tags != "" {
			args = append(args, "-tags", p.Tags)
		}
		args = append(args, "-o", filepath.Join(dir, ExeName(p.Name)), p.Pkg)
		mu.Lock()
		cmd := exec.Command(goTool, args...)
		cmd.Env = startEnv
		mu.Unlock()
		if out, err := cmd.CombinedOutput(); err != nil {
			return dir, fmt.Errorf("building %s: %w: %s", p.Pkg, err, out)
		}
	}
	return dir, nil
}

// Sweep removes the folders <TempDir>/<prefix>-<pid>-* whose test binary
// is no longer running: those of a run that ended before Main's cleanup.
func Sweep(prefix string) {
	matches, _ := filepath.Glob(filepath.Join(os.TempDir(), prefix+"-*"))
	for _, m := range matches {
		pidText, _, ok := strings.Cut(strings.TrimPrefix(filepath.Base(m), prefix+"-"), "-")
		pid, err := strconv.Atoi(pidText)
		if !ok || err != nil || pid <= 0 || pid == os.Getpid() || platform.ProcessExists(pid) {
			continue
		}
		_ = os.RemoveAll(m)
	}
}
