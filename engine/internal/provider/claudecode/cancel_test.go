// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil"
)

// cancelSession is a session typing into a fake terminal, whose events are
// recorded (got) once its hooks were handled.
type cancelSession struct {
	*session
	pty *fakePTY

	mu     sync.Mutex
	events []provider.Event
}

func newCancelSession(t *testing.T, pty provider.PTY, fp *fakePTY) *cancelSession {
	t.Helper()
	s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping()})
	s.Route = bareRoute(t)
	cs := &cancelSession{session: s, pty: fp}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range s.Queue.Out() {
			cs.mu.Lock()
			cs.events = append(cs.events, ev)
			cs.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		s.Queue.Close()
		<-done
	})
	s.Attach(pty)
	return cs
}

func (cs *cancelSession) escapes() int {
	writes, _, _ := cs.pty.Typed()
	return strings.Count(strings.Join(writes, ""), "\x1b")
}

// Cancel answered provider.ErrNoTurn after a mid-turn compaction: the
// CLI's SessionStart of source compact, which comes in the middle of a
// turn once the summary is applied, made the translator believe no turn
// ran, so the interrupt was never typed and the turn went on. The provider no longer keeps a turn: the cancel types the Escape.
func TestCancelAfterAMidTurnCompactSessionStartTypesTheEscape(t *testing.T) {
	fp := &fakePTY{}
	fp.holding("")
	cs := newCancelSession(t, fp, fp)
	for _, h := range []tuihooks.HookEvent{
		{HookEventName: "UserPromptSubmit", Prompt: "trabajo largo"},
		{HookEventName: "PreToolUse", ToolName: "Bash", ToolUseID: "t1"},
		{HookEventName: "PreCompact"},
		{HookEventName: "SessionStart", Source: "compact"},
	} {
		cs.OnHook(h)
	}
	if err := cs.Cancel(context.Background()); err != nil {
		t.Fatalf("Cancel = %v, want the interrupt sent", err)
	}
	if n := cs.escapes(); n != 1 {
		t.Fatalf("%d Escapes typed, want 1", n)
	}
}

// brokenPTY is a terminal whose writes fail while broken.
type brokenPTY struct {
	*fakePTY
	broken atomic.Bool
}

var errBroken = errors.New("brokenPTY: write failed")

func (p *brokenPTY) WriteWait(ctx context.Context, b []byte) error {
	if p.broken.Load() {
		return errBroken
	}
	return p.fakePTY.WriteWait(ctx, b)
}

func (p *brokenPTY) Write(b []byte) error { return p.WriteWait(context.Background(), b) }

// A failed write of the interrupt leaves everything as it was: the error is
// returned, nothing is reported, and the next cancel types the Escape. Ending
// the turn first would leave the next cancel with provider.ErrNoTurn while
// the agent still works.
func TestCancelWriteFailureLeavesTheTurn(t *testing.T) {
	fp := &fakePTY{}
	fp.holding("")
	pty := &brokenPTY{fakePTY: fp}
	cs := newCancelSession(t, pty, fp)
	cs.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "hola"})
	cs.OnHook(tuihooks.HookEvent{HookEventName: "PreToolUse", ToolName: "Bash", ToolUseID: "t1"})
	// procStart and prompt, then tool: the hooks' events, before the cancel.
	const before = 3
	testutil.Eventually(t, "the hooks' events", 5*time.Second, func() bool {
		cs.mu.Lock()
		defer cs.mu.Unlock()
		return len(cs.events) >= before
	})

	pty.broken.Store(true)
	if err := cs.Cancel(context.Background()); !errors.Is(err, errBroken) {
		t.Fatalf("Cancel = %v, want the write's error", err)
	}
	pty.broken.Store(false)
	if err := cs.Cancel(context.Background()); err != nil {
		t.Fatalf("Cancel after a failed one = %v, want the interrupt sent", err)
	}
	if n := cs.escapes(); n != 1 {
		t.Fatalf("%d Escapes typed, want 1", n)
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for _, ev := range cs.events[before:] {
		t.Errorf("the cancel reported %v: only the agent ends the turn", ev.Kind)
	}
}
