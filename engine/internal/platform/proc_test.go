// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestProcessInfo(t *testing.T) {
	self, err := ProcessInfo(os.Getpid())
	if err != nil {
		t.Fatalf("ProcessInfo(self): %v", err)
	}
	if self.Start == 0 || self.Zombie || self.PGID != syscall.Getpgrp() {
		t.Fatalf("ProcessInfo(self) = %+v", self)
	}
	again, _ := ProcessInfo(os.Getpid())
	if again.Start != self.Start {
		t.Fatalf("start time changed: %d then %d", self.Start, again.Start)
	}

	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := ProcessInfo(pid); !errors.Is(err, ErrNoProcess) {
		t.Fatalf("ProcessInfo(reaped child) err = %v, want ErrNoProcess", err)
	}
}

func TestGroupExists(t *testing.T) {
	cmd := exec.Command("/bin/sleep", "30")
	cmd.SysProcAttr, _, _ = treeAttr(TreeSpec{})
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if !GroupExists(pid) {
		t.Fatal("group of a new session leader does not exist")
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if GroupExists(pid) {
		t.Fatal("group still exists after its only member was reaped")
	}
}

func TestSessionMembers(t *testing.T) {
	// A session leader with a child in a process group of its own, as an
	// interactive shell's background job.
	// With job control (set -m) the shell puts the job in its own group.
	cmd := exec.Command("/bin/bash", "-c", "set -m; sleep 30 & echo $!; wait")
	cmd.SysProcAttr, _, _ = treeAttr(TreeSpec{})
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	sid := cmd.Process.Pid
	var child int
	if _, err := fmt.Fscan(out, &child); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = syscall.Kill(child, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	if pgid, err := syscall.Getpgid(child); err != nil || pgid == sid {
		t.Fatalf("job's group %d (%v), want one of its own", pgid, err)
	}
	members := SessionMembers(sid)
	if !slices.Contains(members, sid) || !slices.Contains(members, child) {
		t.Fatalf("SessionMembers(%d) = %v, want the leader and %d", sid, members, child)
	}
	if !SessionExists(sid) || SessionExists(-1) {
		t.Fatal("SessionExists")
	}
	if slices.Contains(SessionMembers(sid), os.Getpid()) {
		t.Fatal("the test process is not in that session")
	}
}

func TestUserShell(t *testing.T) {
	if got := userShell("/usr/bin/fish", func(string) bool { return false }); got != "/usr/bin/fish" {
		t.Fatalf("with $SHELL got %q", got)
	}
	if got := userShell("", func(string) bool { return false }); got != "/bin/sh" {
		t.Fatalf("nothing installed got %q", got)
	}
	want := defaultShells[len(defaultShells)-1]
	if got := userShell("", func(p string) bool { return p == want }); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestTreeWithoutTerminal: a command started as a tree with no terminal
// leads its own process group and session, and killing the group ends what
// it started too.
func TestTreeWithoutTerminal(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "sleep 30 & wait")
	cmd.SysProcAttr, _, _ = treeAttr(TreeSpec{})
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	defer func() { _ = syscall.Kill(-pid, syscall.SIGKILL); _ = cmd.Wait() }()
	if pgid, err := syscall.Getpgid(pid); err != nil || pgid != pid {
		t.Fatalf("pgid = %d (%v), want %d", pgid, err, pid)
	}
	if info, err := ProcessInfo(pid); err != nil || info.SID != pid {
		t.Fatalf("sid = %d (%v), want %d", info.SID, err, pid)
	}
	if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	deadline := time.Now().Add(5 * time.Second)
	for GroupExists(pid) {
		if time.Now().After(deadline) {
			t.Fatal("the group outlived a SIGTERM to it")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Descendants finds a child's child.
func TestDescendants(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("process table only on macOS and Linux")
	}
	cmd := exec.Command("/bin/sh", "-c", "sleep 30 & echo $!; wait")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	var grandchild int
	if _, err := fmt.Fscan(out, &grandchild); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(grandchild, syscall.SIGKILL) })
	if got := Descendants(cmd.Process.Pid); !slices.Contains(got, grandchild) {
		t.Fatalf("descendants of %d: %v, want %d", cmd.Process.Pid, got, grandchild)
	}
	if got := Descendants(grandchild); len(got) != 0 {
		t.Fatalf("descendants of sleep: %v", got)
	}
}
