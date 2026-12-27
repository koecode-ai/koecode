// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package host

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
)

// outlivesKill stands for a tree with a member that is still there after
// SIGKILL and its bounded wait (one in uninterruptible sleep, or a zombie
// its parent outside the tree never reaps): it is signalled as the real
// tree is, and never found gone.
type outlivesKill struct{ *platform.ProcTree }

func (outlivesKill) Alive() bool { return true }

// survivorSpec is a program whose tree outlives SIGKILL (term.Spec.Tree).
func survivorSpec() term.Spec {
	return term.Spec{
		Path: "/bin/sh",
		Args: []string{"-c", "exec sleep 60"},
		Tree: func(t *platform.ProcTree) platform.Tree { return outlivesKill{t} },
	}
}

// wantSurvivor fails unless err reports the tree of pid as still there
// after SIGKILL, naming its pid.
func wantSurvivor(t *testing.T, err error, pid int) {
	t.Helper()
	survivors, ok := errors.AsType[*platform.SurvivorsError](err)
	if !ok {
		t.Fatalf("error = %v, want the tree %d reported as outliving SIGKILL", err, pid)
	}
	if len(survivors.Pids) != 1 || survivors.Pids[0] != pid {
		t.Fatalf("survivors %v, want [%d]", survivors.Pids, pid)
	}
	if !strings.Contains(err.Error(), strconv.Itoa(pid)) {
		t.Fatalf("error %q does not name pid %d", err, pid)
	}
}

// CloseOwner returns the pid of a process that outlives SIGKILL, so a plan
// agent whose processes survive the close leaves a trace.
func TestCloseOwnerReportsATreeThatOutlivesKill(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start func(h *Host, owner Owner, spec term.Spec) (int, error)
	}{
		{"piped", func(h *Host, owner Owner, spec term.Spec) (int, error) {
			p, err := h.StartPiped(owner, "agent", spec)
			if err != nil {
				return 0, err
			}
			return p.Pid(), nil
		}},
		{"terminal", func(h *Host, owner Owner, spec term.Spec) (int, error) {
			tm, err := h.Start(owner, "agent", spec)
			if err != nil {
				return 0, err
			}
			return tm.Process().Pid(), nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHost(t, Config{Grace: 100 * time.Millisecond})
			owner := Owner{Kind: OwnerRun, ID: "job-" + tc.name}
			open(t, h, owner)
			pid, err := tc.start(h, owner, survivorSpec())
			if err != nil {
				t.Fatal(err)
			}
			wantSurvivor(t, h.CloseOwner(context.Background(), owner), pid)
		})
	}
}

// Release runs the ending in the background: a tree that outlives SIGKILL
// reaches Config.OnError, with the owner.
func TestReleaseReportsATreeThatOutlivesKill(t *testing.T) {
	type report struct {
		owner Owner
		err   error
	}
	reports := make(chan report, 4)
	h := newHost(t, Config{
		Grace:   100 * time.Millisecond,
		OnError: func(o Owner, err error) { reports <- report{o, err} },
	})
	owner := Owner{Kind: OwnerRun, ID: "job-1"}
	open(t, h, owner)
	p, err := h.StartPiped(owner, "agent", survivorSpec())
	if err != nil {
		t.Fatal(err)
	}
	h.Release(owner, "agent")
	select {
	case r := <-reports:
		if r.owner != owner {
			t.Fatalf("reported for %v, want %v", r.owner, owner)
		}
		wantSurvivor(t, r.err, p.Pid())
	case <-time.After(testTimeout):
		t.Fatal("Release reported nothing for a tree that outlived SIGKILL")
	}
	if err := h.CloseOwner(context.Background(), owner); err != nil {
		t.Fatalf("CloseOwner after Release = %v, want nil: Release reported its slot", err)
	}
}

// Host.Close returns what ending the slot's program found.
func TestCloseReportsATreeThatOutlivesKill(t *testing.T) {
	h := newHost(t, Config{Grace: 100 * time.Millisecond})
	owner := Owner{Kind: OwnerRun, ID: "job-1"}
	open(t, h, owner)
	p, err := h.StartPiped(owner, "agent", survivorSpec())
	if err != nil {
		t.Fatal(err)
	}
	wantSurvivor(t, h.Close(owner, "agent"), p.Pid())
}
