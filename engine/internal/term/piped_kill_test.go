// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package term

import (
	"bufio"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil"
)

// startPipedLines starts script under sh with pipes and grace, and reads
// the n pids it prints on stdout first.
func startPipedLines(t *testing.T, script string, grace time.Duration, n int) (*Piped, []int) {
	t.Helper()
	p, err := StartPiped(Spec{Path: "/bin/sh", Args: []string{"-c", script}, Stdin: true, Grace: grace}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	r := bufio.NewReader(p.Stdout())
	var pids []int
	for range n {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("reading the pids: %v", err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil {
			t.Fatal(err)
		}
		if pid != p.Pid() {
			// The program itself is reaped by Piped; what it started
			// is not, and must not outlive a failed test.
			t.Cleanup(platform.AdoptTree(pid).Kill)
		}
		pids = append(pids, pid)
	}
	return p, pids
}

// killWithin runs p.Kill and fails unless it returns within d: with a
// grace period of an hour, only a SIGKILL sent first ends a program that
// ignores SIGTERM in time.
func killWithin(t *testing.T, p *Piped, d time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		p.Kill()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("Kill did not return within %v (grace one hour)", d)
	}
}

// Kill sends SIGKILL to the program first, without the grace period Close
// gives: a program that ignores SIGTERM ends at once, its status is
// «killed by SIGKILL», and it counts as closed by the engine.
func TestPipedKillIgnoringSIGTERM(t *testing.T) {
	p, _ := startPipedLines(t, `trap '' HUP TERM; echo $$; exec cat >/dev/null`, time.Hour, 1)
	if p.Closed() {
		t.Fatal("closed before Kill")
	}
	killWithin(t, p, 5*time.Second)
	if code := p.ExitCode(); code != -int(syscall.SIGKILL) {
		t.Fatalf("exit status %d, want -SIGKILL", code)
	}
	if !p.Closed() {
		t.Fatal("not closed after Kill")
	}
	// The close that follows (the slot's) does nothing more.
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if code := p.ExitCode(); code != -int(syscall.SIGKILL) {
		t.Fatalf("exit status %d after Close, want -SIGKILL", code)
	}
}

// Kill does not change the status of a program that already exited by
// itself.
func TestPipedKillAfterExitKeepsStatus(t *testing.T) {
	p, err := StartPiped(Spec{Path: "/bin/sh", Args: []string{"-c", "exit 3"}, Grace: time.Hour}, nil)
	if err != nil {
		t.Fatal(err)
	}
	<-p.Exited()
	killWithin(t, p, 5*time.Second)
	if code := p.ExitCode(); code != 3 {
		t.Fatalf("exit status %d, want 3", code)
	}
}

// Kill ends the rest of the tree as Close does: a child in the program's
// group, which ignores SIGTERM, and one that left it for a session of its
// own (found before the program dies) end too. The detached one gets
// SIGTERM, the child of the group SIGKILL once the grace period of the
// test (500 ms) is over.
func TestPipedKillEndsTheTree(t *testing.T) {
	script := `perl -MPOSIX -e 'POSIX::setsid(); $|=1; print "$$\n"; sleep 300' &
sh -c "trap '' TERM; echo \$\$; exec sleep 300" &
exec cat >/dev/null`
	p, pids := startPipedLines(t, script, 500*time.Millisecond, 2)
	killWithin(t, p, 5*time.Second)
	if code := p.ExitCode(); code != -int(syscall.SIGKILL) {
		t.Fatalf("exit status %d, want -SIGKILL", code)
	}
	for _, pid := range pids {
		testutil.Eventually(t, "pid "+strconv.Itoa(pid)+" ended", 5*time.Second, func() bool {
			return !platform.ProcessExists(pid)
		})
	}
}
