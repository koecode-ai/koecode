// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package host

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
)

// A program without a terminal: its output through pipes, the slot busy
// while it runs, recorded among the owner's processes, and ended with its
// owner.
func TestStartPiped(t *testing.T) {
	needsSh(t)
	h := newHost(t, Config{})
	owner := Owner{Kind: OwnerRun, ID: "job-1"}
	spec := term.Spec{Path: "/bin/sh", Args: []string{"-c", "echo out; echo err >&2"}}
	if _, err := h.StartPiped(owner, "agent", spec); !errors.Is(err, term.ErrClosed) {
		t.Fatalf("closed owner: %v", err)
	}
	if err := h.Open(owner); err != nil {
		t.Fatal(err)
	}
	p, err := h.StartPiped(owner, "agent", spec)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(p.Stdout())
	errOut, _ := io.ReadAll(p.Stderr())
	if string(out) != "out\n" || string(errOut) != "err\n" || p.ExitCode() != 0 {
		t.Fatalf("out %q err %q code %d", out, errOut, p.ExitCode())
	}
	<-p.Done()

	long, err := h.StartPiped(owner, "agent", term.Spec{Path: "/bin/sleep", Args: []string{"300"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.StartPiped(owner, "agent", spec); !errors.Is(err, term.ErrRunning) {
		t.Fatalf("busy slot: %v", err)
	}
	if o, ok := h.OwnerOf(long.Pid()); !ok || o != owner {
		t.Fatalf("owner %v %v", o, ok)
	}
	found := false
	for _, g := range h.Processes() {
		found = found || (g.PGID == long.Pid() && strings.HasSuffix(g.Label, "run/job-1/agent"))
	}
	if !found {
		t.Fatalf("not recorded: %+v", h.Processes())
	}
	if err := h.CloseOwner(context.Background(), owner); err != nil {
		t.Fatal(err)
	}
	select {
	case <-long.Done():
	default:
		t.Fatal("the program outlived its owner")
	}
}

// A program spoken to over stdio (Spec.Stdin): what is written to its stdin
// comes back through its stdout, closing stdin is its EOF, and the bound
// host's Close ends it in its slot.
func TestStartPipedWithStdin(t *testing.T) {
	needsSh(t)
	h := newHost(t, Config{})
	owner := Owner{Kind: OwnerSession, ID: "s-1"}
	if err := h.Open(owner); err != nil {
		t.Fatal(err)
	}
	b := h.For(owner)
	p, err := b.StartPiped("server", term.Spec{Path: "/bin/cat", Stdin: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Stdin() == nil {
		t.Fatal("no stdin")
	}
	line := strings.Repeat("x", 1<<20) + "\n"
	go func() {
		_, _ = io.WriteString(p.Stdin(), line)
		_ = p.Stdin().Close()
	}()
	out, _ := io.ReadAll(p.Stdout())
	if string(out) != line {
		t.Fatalf("echoed %d bytes, want %d", len(out), len(line))
	}
	<-p.Done()

	long, err := b.StartPiped("server", term.Spec{Path: "/bin/cat", Stdin: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Close("server"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-long.Done():
	default:
		t.Fatal("Close left the program running")
	}
	if _, err := b.StartPiped("server", term.Spec{Path: "/bin/sh", Args: []string{"-c", "true"}}); err != nil {
		t.Fatalf("slot not freed: %v", err)
	}
	if err := h.CloseOwner(context.Background(), owner); err != nil {
		t.Fatal(err)
	}
}

// A program that ends on its stdin's EOF (codex app-server) is closed with
// what it started in a session of its own (Codex runs its commands so):
// they are found before its stdin closes, so they do not outlive it
// reparented to init.
func TestClosePipedEndsDetachedChildren(t *testing.T) {
	needsSh(t)
	h := newHost(t, Config{})
	owner := Owner{Kind: OwnerSession, ID: "s-1"}
	if err := h.Open(owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.CloseOwner(context.Background(), owner) })
	b := h.For(owner)
	p, err := b.StartPiped("server", term.Spec{Path: "/bin/sh", Stdin: true, Args: []string{"-c",
		`perl -MPOSIX -e 'POSIX::setsid(); $|=1; print "$$\n"; sleep 300' & exec cat >/dev/null`}})
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(p.Stdout()).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(platform.AdoptTree(child).Kill)
	if err := b.Close("server"); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the detached child ended", 3*time.Second, func() bool {
		return !platform.ProcessExists(child)
	})
}
