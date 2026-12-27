// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// envFakeEngine names the file where the test binary, run as `serve` by
// Supervise, records each start: it is then a fake engine.
const envFakeEngine = "KOECODE_SERVICE_TEST_ENGINE"

// envFakeExits is the fake engine's exit statuses, one per start, comma
// separated; after the last it runs until it is ended.
const envFakeExits = "KOECODE_SERVICE_TEST_EXITS"

// envHeldEngine names the file where the test binary, run as `serve` by
// Supervise, writes its pid; it then runs until it is ended.
const envHeldEngine = "KOECODE_SERVICE_TEST_HELD_ENGINE"

// envPrintArgs makes the test binary print its arguments (os.Args after
// the program) as JSON and exit: how Go reads a command line
// (windowsarg_windows_test.go).
const envPrintArgs = "KOECODE_SERVICE_TEST_PRINT_ARGS"

// envSupervisor names the state folder of the test binary run as
// `koecode service run` is: Supervise of the test binary, until it is
// ended.
const envSupervisor = "KOECODE_SERVICE_TEST_SUPERVISOR"

func TestMain(m *testing.M) {
	serve := len(os.Args) > 1 && os.Args[1] == "serve"
	switch {
	case os.Getenv(envPrintArgs) != "":
		_ = json.NewEncoder(os.Stdout).Encode(os.Args[1:])
		return
	case serve && os.Getenv(envFakeEngine) != "":
		fakeEngine(os.Getenv(envFakeEngine), strings.Split(os.Getenv(envFakeExits), ","), os.Args[2:])
		return
	case serve && os.Getenv(envHeldEngine) != "":
		if err := os.WriteFile(os.Getenv(envHeldEngine), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
			os.Exit(1)
		}
		time.Sleep(time.Hour)
		return
	case os.Getenv(envSupervisor) != "":
		exe, err := os.Executable()
		if err != nil {
			os.Exit(1)
		}
		err = Supervise(context.Background(), RunSpec{Exe: exe, StateDir: os.Getenv(envSupervisor), Log: io.Discard})
		fmt.Fprintln(os.Stderr, "supervisor:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// fakeEngine records its start (its supervised mark and arguments) and
// exits with the status of exits for this start (75 is an engine that
// applies an update; 0, one shut down); past them it runs until it is
// ended.
func fakeEngine(starts string, exits, args []string) {
	f, err := os.OpenFile(starts, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		os.Exit(1)
	}
	fmt.Fprintf(f, "%s|%s\n", os.Getenv(SupervisedEnv), strings.Join(args, " "))
	f.Close()
	data, _ := os.ReadFile(starts)
	if n := bytes.Count(data, []byte("\n")); n <= len(exits) {
		code, err := strconv.Atoi(exits[n-1])
		if err != nil {
			os.Exit(1)
		}
		fmt.Printf("fake engine: exiting %d\n", code)
		os.Exit(code)
	}
	time.Sleep(time.Hour)
}

// waitForStarts waits until the fake engine has started n times, and
// returns its starts.
func waitForStarts(t *testing.T, starts string, n int, log *syncBuffer) []string {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		data, _ := os.ReadFile(starts)
		if bytes.Count(data, []byte("\n")) >= n {
			return strings.Split(strings.TrimSpace(string(data)), "\n")
		}
		if time.Now().After(deadline) {
			t.Fatalf("not started %d times: %q\n%s", n, data, log.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// syncBuffer is the supervisor's log.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestSupervise: the engine is started again after each exit, with 0 or
// another status, marked as supervised whatever the environment said,
// with its arguments; one supervisor at a time; its lock says it runs; and
// ending it ends the engine and frees the lock.
func TestSupervise(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	starts := filepath.Join(t.TempDir(), "starts")
	t.Setenv(envFakeEngine, starts)
	t.Setenv(envFakeExits, "0,75")
	t.Setenv(SupervisedEnv, "something else")
	state := t.TempDir()
	log := &syncBuffer{}
	spec := RunSpec{Exe: exe, Args: []string{"--listen", "none"}, StateDir: state, Log: log, Delay: 10 * time.Millisecond, Grace: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- Supervise(ctx, spec) }()

	for _, line := range waitForStarts(t, starts, 3, log) {
		if line != Label+"|--listen none" {
			t.Errorf("start %q, want %q", line, Label+"|--listen none")
		}
	}
	if !RunActive(state) {
		t.Error("the lock does not say the supervisor runs")
	}
	if err := Supervise(context.Background(), spec); !errors.Is(err, ErrRunning) {
		t.Errorf("a second supervisor: %v, want ErrRunning", err)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Supervise = %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Supervise did not return after its context ended")
	}
	if RunActive(state) {
		t.Error("the lock is still held")
	}
	out := log.String()
	for _, want := range []string{"fake engine: exiting 75", "the engine exited (status 0); starting it again", "the engine exited (status 75); starting it again", "started the engine (pid ", "stopped the engine"} {
		if !strings.Contains(out, want) {
			t.Errorf("the log has no %q:\n%s", want, out)
		}
	}
}

// TestSuperviseApp: the app's engine runs as `serve --embedded` and is
// started again after a failure (75 included) but not after an exit with
// 0, which ends the supervision and frees the lock, as the app's systemd
// unit's Restart=on-failure.
func TestSuperviseApp(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	starts := filepath.Join(t.TempDir(), "starts")
	t.Setenv(envFakeEngine, starts)
	t.Setenv(envFakeExits, "75,3,0")
	state := t.TempDir()
	log := &syncBuffer{}
	spec := RunSpec{Mode: ModeApp, Exe: exe, Args: []string{"--listen", "none"}, StateDir: state, Log: log, Delay: 10 * time.Millisecond, Grace: time.Second}
	done := make(chan error, 1)
	go func() { done <- Supervise(context.Background(), spec) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Supervise = %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("Supervise did not return after the engine exited with 0:\n%s", log.String())
	}
	got := waitForStarts(t, starts, 3, log)
	want := []string{Label + "|--embedded --listen none", Label + "|--embedded --listen none", Label + "|--embedded --listen none"}
	if !slices.Equal(got, want) {
		t.Errorf("starts %q, want %q", got, want)
	}
	if RunActive(state) {
		t.Error("the lock is still held")
	}
	out := log.String()
	for _, want := range []string{"the engine exited (status 75); starting it again", "the engine exited (status 3); starting it again", "the engine exited (status 0): it stays stopped"} {
		if !strings.Contains(out, want) {
			t.Errorf("the log has no %q:\n%s", want, out)
		}
	}
}
