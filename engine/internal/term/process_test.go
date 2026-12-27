// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package term

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/procs"
)

// drain copies the PTY output to a buffer until the PTY closes.
func drain(p *Process) (*syncBuffer, chan struct{}) {
	buf := &syncBuffer{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(buf, readerFunc(p.Read))
	}()
	return buf, done
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

// treeScript starts a shell with children and grandchildren in the
// background, writes every pid to $PIDS and waits.
const treeScript = `
echo $$ >> "$PIDS"
sleep 300 &
echo $! >> "$PIDS"
sh -c 'sleep 300 & echo $! >> "$PIDS"; sh -c "sleep 300" & echo $! >> "$PIDS"; wait' &
echo $! >> "$PIDS"
wait
`

func startTree(t *testing.T, script string, rec Recorder) (*Process, string) {
	t.Helper()
	pidFile := filepath.Join(t.TempDir(), "pids")
	p, err := Start(Spec{
		Path:  "/bin/sh",
		Args:  []string{"-c", script},
		Env:   append(os.Environ(), "PIDS="+pidFile),
		Grace: 500 * time.Millisecond,
		Label: "test",
	}, rec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p, pidFile
}

func TestCloseLeavesNoDescendants(t *testing.T) {
	p, pidFile := startTree(t, treeScript, nil)
	_, outDone := drain(p)
	pids := testutil.ReadPids(t, pidFile, 5, 10*time.Second)

	if info, err := platform.ProcessInfo(pids[1]); err != nil || info.PGID != p.Pid() {
		t.Fatalf("child pgid = %d (%v), want the leader's %d", info.PGID, err, p.Pid())
	}
	start := time.Now()
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	// Every member is dead. (The group itself may linger while orphaned
	// zombies wait for an init that reaps them, as in a bare container.)
	procs.WaitExited(t, 5*time.Second, pids...)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("Close took %v", elapsed)
	}
	select {
	case <-outDone:
	case <-time.After(3 * time.Second):
		t.Fatal("PTY reader did not finish after Close")
	}
	if code := p.ExitCode(); code != -int(syscall.SIGHUP) {
		t.Fatalf("exit code %d, want -SIGHUP", code)
	}
	// The leader is reaped: no zombie left behind.
	if _, err := platform.ProcessInfo(p.Pid()); err == nil {
		t.Fatal("leader still has a process entry (zombie)")
	}
}

func TestCloseKillsGroupIgnoringSIGTERM(t *testing.T) {
	script := `trap '' HUP TERM; echo $$ >> "$PIDS"; sh -c "trap '' HUP TERM; echo \$\$ >> \"$PIDS\"; while :; do sleep 1; done" & wait`
	p, pidFile := startTree(t, script, nil)
	drain(p)
	pids := testutil.ReadPids(t, pidFile, 2, 10*time.Second)
	start := time.Now()
	_ = p.Close()
	if elapsed := time.Since(start); elapsed < 400*time.Millisecond {
		t.Fatalf("SIGKILL came before the grace period (%v)", elapsed)
	}
	procs.WaitExited(t, 5*time.Second, pids...)
	if code := p.ExitCode(); code != -int(syscall.SIGKILL) {
		t.Fatalf("exit code %d, want -SIGKILL", code)
	}
}

// An interactive shell ignores SIGTERM; closing it must not wait for the
// grace period (the shell slot of a session).
func TestCloseInteractiveShellIsQuick(t *testing.T) {
	p, err := Start(Spec{
		Path:  "/bin/sh",
		Args:  []string{"-i"},
		Env:   append(os.Environ(), "PS1=ready$ "),
		Grace: 5 * time.Second,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	out, _ := drain(p)
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "ready$") {
		if time.Now().After(deadline) {
			t.Fatalf("no prompt; output %q", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	start := time.Now()
	_ = p.Close()
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Close took %v (grace 5s)", elapsed)
	}
	if code := p.ExitCode(); code == -int(syscall.SIGKILL) {
		t.Fatalf("exit code %d: killed after the grace period", code)
	}
}

func TestNaturalExitEndsTheRestOfTheGroup(t *testing.T) {
	script := `echo $$ >> "$PIDS"; sleep 300 & echo $! >> "$PIDS"; sleep 0.2; exit 3`
	p, pidFile := startTree(t, script, nil)
	drain(p)
	pids := testutil.ReadPids(t, pidFile, 2, 10*time.Second)
	select {
	case <-p.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("group not swept after the leader exited")
	}
	if code := p.ExitCode(); code != 3 {
		t.Fatalf("exit code %d, want 3", code)
	}
	procs.WaitExited(t, 5*time.Second, pids...)
}

func TestPTYIOAndSize(t *testing.T) {
	p, err := Start(Spec{Path: "/bin/sh", Args: []string{"-c", `read line; echo "got:$line"; stty size`}, Cols: 100, Rows: 30}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	out, outDone := drain(p)
	if cols, rows, err := p.Size(); err != nil || cols != 100 || rows != 30 {
		t.Fatalf("Size = %dx%d (%v)", cols, rows, err)
	}
	if err := p.Resize(120, 40); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Write([]byte("hola\n")); err != nil {
		t.Fatal(err)
	}
	<-p.Done()
	select {
	case <-outDone:
	case <-time.After(3 * time.Second):
		t.Fatal("PTY reader did not finish after exit")
	}
	if s := out.String(); !strings.Contains(s, "got:hola") || !strings.Contains(s, "40 120") {
		t.Fatalf("output %q", s)
	}
	if _, err := p.Write([]byte("x")); err != ErrClosed {
		t.Fatalf("Write after exit err = %v", err)
	}
}

func TestChildEnv(t *testing.T) {
	env := childEnv([]string{"TERM=dumb", "PATH=/bin", "COLORTERM=x"})
	joined := strings.Join(env, "\n")
	for _, want := range []string{"TERM=xterm-256color", "COLORTERM=truecolor", "LANG=en_US.UTF-8", "PATH=/bin"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("env %v lacks %s", env, want)
		}
	}
	if strings.Contains(joined, "TERM=dumb") {
		t.Fatal("caller TERM kept")
	}
	if env := childEnv([]string{"LANG=es_ES.UTF-8"}); !strings.Contains(strings.Join(env, " "), "LANG=es_ES.UTF-8") || strings.Contains(strings.Join(env, " "), "en_US") {
		t.Fatalf("LANG overridden: %v", env)
	}
}
