// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"log/slog"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestKeepAwakeStartsAndStopsTheInhibitor(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	k := newKeepAwakeWith(nil, []string{sleep, "600"})
	k.Set(true)
	if !k.Active() {
		t.Fatal("inhibitor not started")
	}
	pid := k.cmd.Process.Pid
	k.Set(true) // idempotent: the same inhibitor
	if k.cmd == nil || k.cmd.Process.Pid != pid {
		t.Fatal("a second Set(true) started another inhibitor")
	}
	k.Set(false)
	if k.Active() {
		t.Fatal("inhibitor still recorded")
	}
	deadline := time.Now().Add(5 * time.Second)
	for ProcessExists(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("inhibitor %d still running", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
	k.Close()
}

func TestKeepAwakeRenewsTheInhibitor(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	k := newKeepAwakeWith(discardLog(), []string{sleep, "1.2"})
	k.Set(true)
	k.mu.Lock()
	first := k.cmd.Process.Pid
	k.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for {
		k.mu.Lock()
		renewed := k.cmd != nil && k.cmd.Process.Pid != first
		k.mu.Unlock()
		if renewed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the inhibitor was not renewed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	k.Close()
	if k.Active() {
		t.Fatal("still active after Close")
	}
}

func TestKeepAwakeWithoutInhibitorOnlyLogs(t *testing.T) {
	k := newKeepAwakeWith(discardLog(), nil)
	k.Set(true)
	if k.Active() {
		t.Fatal("no inhibitor should run")
	}
	k.Set(false)
}

func TestInhibitCommand(t *testing.T) {
	argv := inhibitCommand()
	switch runtime.GOOS {
	case "darwin":
		if len(argv) == 0 || !slices.Equal(argv[1:], []string{"-i", "-t", strconv.Itoa(inhibitRenewal)}) {
			t.Fatalf("caffeinate: %v", argv)
		}
	case "linux":
		if _, err := exec.LookPath("systemd-inhibit"); err != nil {
			if argv != nil {
				t.Fatalf("no systemd-inhibit, yet %v", argv)
			}
			return
		}
		if !slices.Contains(argv, "--what=idle") {
			t.Fatalf("systemd-inhibit: %v", argv)
		}
	}
}

func discardLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

// newKeepAwakeWith is a KeepAwake running argv (tests).
func newKeepAwakeWith(log *slog.Logger, argv []string) *KeepAwake {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &KeepAwake{log: log, command: argv}
}
