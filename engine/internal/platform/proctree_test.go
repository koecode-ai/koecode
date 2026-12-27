// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"syscall"
	"testing"
	"time"
)

// TestProcTreeStop: a tree whose root put a job in a process group of its
// own lists it as detached, and Stop ends the root, its group and that job.
func TestProcTreeStop(t *testing.T) {
	cmd := exec.Command("/bin/bash", "-c", "set -m; sleep 30 & echo $!; sleep 30")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	tree, err := StartTree(cmd, TreeSpec{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	reaped := make(chan struct{})
	go func() { _ = cmd.Wait(); close(reaped) }()
	var job int
	if _, err := fmt.Fscan(out, &job); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(job, syscall.SIGKILL) })
	if tree.Pid() != cmd.Process.Pid || !tree.Alive() {
		t.Fatalf("tree %d alive %v, want the root %d alive", tree.Pid(), tree.Alive(), cmd.Process.Pid)
	}
	var detached []int
	for _, d := range tree.Detached() {
		detached = append(detached, d.Pid())
	}
	if !slices.Contains(detached, job) {
		t.Fatalf("Detached() = %v, want the job's group %d", detached, job)
	}
	if err := tree.Stop(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	<-reaped
	if tree.Alive() || AdoptTree(job).Alive() || ProcessExists(job) {
		t.Fatal("something of the tree outlived Stop")
	}
}

// TestAdoptTree: an adopted tree is found alive by its root and ended
// by EndTrees; a root of 1 or less is no tree.
func TestAdoptTree(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "trap '' HUP TERM; echo ready; sleep 30 & wait")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StartTree(cmd, TreeSpec{}, nil); err != nil {
		t.Fatal(err)
	}
	reaped := make(chan struct{})
	go func() { _ = cmd.Wait(); close(reaped) }()
	var ready string
	if _, err := fmt.Fscan(out, &ready); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	tree := AdoptTree(cmd.Process.Pid)
	if !tree.Alive() {
		t.Fatal("adopted tree not alive")
	}
	if err := EndTrees([]*ProcTree{tree}, start.Add(200*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	<-reaped
	if tree.Alive() {
		t.Fatal("a tree that ignores SIGHUP and SIGTERM outlived EndTrees")
	}
	if waited := time.Since(start); waited < 200*time.Millisecond {
		t.Fatalf("ended after %s, before the grace period", waited)
	}
	for _, root := range []int{-1, 0, 1} {
		if AdoptTree(root).Alive() || AdoptTree(root).Detached() != nil {
			t.Fatalf("AdoptTree(%d) is a tree", root)
		}
	}
}

func TestStartTreeCgroupUnsupported(t *testing.T) {
	if cgroupsSupported {
		t.Skip("this system starts children in cgroups")
	}
	cmd := exec.Command("/bin/true")
	if _, err := StartTree(cmd, TreeSpec{Cgroup: t.TempDir()}, nil); !errors.Is(err, errNoCgroups) {
		t.Fatalf("err = %v, want errNoCgroups", err)
	}
}

func TestExitStatus(t *testing.T) {
	run := func(script string) error { return exec.Command("/bin/sh", "-c", script).Run() }
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"success", nil, 0},
		{"exit code", run("exit 3"), 3},
		{"signal", run("kill -9 $$"), -int(syscall.SIGKILL)},
		{"not started", errors.New("exec: not started"), -1},
	}
	for _, c := range cases {
		if got := ExitStatus(c.err); got != c.want {
			t.Errorf("%s: ExitStatus(%v) = %d, want %d", c.name, c.err, got, c.want)
		}
	}
}
