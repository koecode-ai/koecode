// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package enginetest runs a real koecode engine and its command-line client
// as separate processes, for the end-to-end tests of the engine
// (engine/e2e) and of the services that talk to it.
// It is the one harness both use; it needs only the standard library.
package enginetest

import (
	"bytes"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Timeouts of the harness.
const (
	// CommandTimeout bounds one client command.
	CommandTimeout = 60 * time.Second
	// WaitTimeout bounds every wait for a process or an output.
	WaitTimeout = 30 * time.Second
	// StopTimeout bounds a process's exit after SIGTERM.
	StopTimeout = 20 * time.Second
)

// Buffer is a bytes.Buffer safe for a process's output read while it runs.
type Buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *Buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// ExitCode is a finished command's exit code: 0 for nil, -1 when it did not
// run to an exit.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	return -1
}

// Process is a long-running program of a test, stopped at its end.
type Process struct {
	Name string
	Cmd  *exec.Cmd
	// Out and Err are its stdout and stderr; the same Buffer when it was
	// started with Combined.
	Out, Err *Buffer
	// In is its stdin, when it was started with Stdin.
	In   io.WriteCloser
	done chan error
}

// Options of Start.
type Options struct {
	Combined bool // stdout and stderr into one Buffer, in order
	Stdin    bool // a pipe to its stdin, In
}

// Start starts cmd, its output kept in Out and Err. At the end of the test
// a process still running is asked to stop (Terminate: SIGCONT and SIGTERM
// on Unix), then killed after five seconds.
func Start(t testing.TB, name string, cmd *exec.Cmd, o Options) *Process {
	t.Helper()
	p := &Process{Name: name, Cmd: cmd, Out: &Buffer{}, done: make(chan error, 1)}
	p.Err = p.Out
	if !o.Combined {
		p.Err = &Buffer{}
	}
	cmd.Stdout, cmd.Stderr = p.Out, p.Err
	if o.Stdin {
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		p.In = in
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	go func() { p.done <- cmd.Wait() }()
	t.Cleanup(func() {
		if p.Ended() {
			return
		}
		Terminate(cmd.Process)
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-p.done
		}
	})
	return p
}

// Ended reports whether the process has exited.
func (p *Process) Ended() bool {
	select {
	case err := <-p.done:
		p.done <- err
		return true
	default:
		return false
	}
}

// output is what the process printed, for failure messages.
func (p *Process) output() string {
	if p.Err == p.Out {
		return p.Out.String()
	}
	return "stdout:\n" + p.Out.String() + "\nstderr:\n" + p.Err.String()
}

// Wait waits for the process to end and returns its exit code.
func (p *Process) Wait(t testing.TB) int {
	t.Helper()
	select {
	case err := <-p.done:
		p.done <- err
		return ExitCode(err)
	case <-time.After(WaitTimeout):
		t.Fatalf("%s did not end:\n%s", p.Name, p.output())
	}
	return -1
}

// Stop asks the process to stop (Terminate) and waits for it to end; it
// returns the exit code, killing it (and failing the test) when it does
// not end in time.
func (p *Process) Stop(t testing.TB) int {
	t.Helper()
	Terminate(p.Cmd.Process)
	select {
	case err := <-p.done:
		p.done <- err
		return ExitCode(err)
	case <-time.After(StopTimeout):
		_ = p.Cmd.Process.Kill()
		t.Errorf("%s did not stop when asked:\n%s", p.Name, p.output())
		err := <-p.done
		p.done <- err
		return ExitCode(err)
	}
}

// Kill kills the process and waits for it to end.
func (p *Process) Kill(t testing.TB) {
	t.Helper()
	if err := p.Cmd.Process.Kill(); err != nil && !p.Ended() {
		t.Fatalf("%s: kill: %v", p.Name, err)
	}
	p.Wait(t)
}

// Signal sends sig to the process.
func (p *Process) Signal(t testing.TB, sig syscall.Signal) {
	t.Helper()
	if err := p.Cmd.Process.Signal(sig); err != nil {
		t.Fatalf("%s: signal %v: %v", p.Name, sig, err)
	}
}

// Keys writes s to the process's stdin.
func (p *Process) Keys(t testing.TB, s string) {
	t.Helper()
	if _, err := io.WriteString(p.In, s); err != nil {
		t.Fatalf("%s: keys %q: %v\n%s", p.Name, s, err, p.output())
	}
}

// WaitFor waits until stdout matches re and returns the match.
func (p *Process) WaitFor(t testing.TB, re *regexp.Regexp) []string {
	t.Helper()
	deadline := time.Now().Add(WaitTimeout)
	for {
		if m := re.FindStringSubmatch(p.Out.String()); m != nil {
			return m
		}
		if p.Ended() || time.Now().After(deadline) {
			t.Fatalf("%s: no %q in its output:\n%s", p.Name, re, p.output())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// WaitOut waits until stdout holds want.
func (p *Process) WaitOut(t testing.TB, want string) {
	t.Helper()
	p.waitIn(t, p.Out, "stdout", want)
}

// WaitErr waits until stderr holds want.
func (p *Process) WaitErr(t testing.TB, want string) {
	t.Helper()
	p.waitIn(t, p.Err, "stderr", want)
}

func (p *Process) waitIn(t testing.TB, b *Buffer, which, want string) {
	t.Helper()
	deadline := time.Now().Add(WaitTimeout)
	for !strings.Contains(b.String(), want) {
		if p.Ended() && !strings.Contains(b.String(), want) {
			t.Fatalf("%s ended without %q in its %s:\n%s", p.Name, want, which, p.output())
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %s lacks %q:\n%s", p.Name, which, want, p.output())
		}
		time.Sleep(25 * time.Millisecond)
	}
}
