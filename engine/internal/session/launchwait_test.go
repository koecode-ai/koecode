// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
)

// The agent terminal of a launch that is not ready yet
// (provider.Launch.Waiting) and its start on EvLaunchChanged.

const launchWaitText = "The terminal opens after the first reply."

// waitingLaunch is an on-demand launch that cannot start yet.
var waitingLaunch = provider.Launch{Terminal: provider.TerminalOnDemand, Waiting: launchWaitText}

// readyLaunch is an on-demand launch whose command prints marker and stays.
func readyLaunch(t *testing.T, marker string) provider.Launch {
	return provider.Launch{Terminal: provider.TerminalOnDemand, Command: staying(t, fakecli.Spec{Stdout: marker + "\n"})}
}

// launchSession is a running session of a stub provider whose launch is
// waiting, with the channel the manager reports each handled
// EvLaunchChanged on.
func launchSession(t *testing.T, grace time.Duration) (*session.Manager, *stubSession, string, chan string) {
	t.Helper()
	p := newStubProvider()
	p.launch = waitingLaunch
	m := newStubManager(t, p, func(cfg *session.Config) { cfg.UnwatchedGrace = grace })
	handled := make(chan string, 16)
	m.OnLaunchHandled(func(id string) { handled <- id })
	rec, err := m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return m, p.session(rec.ID()), rec.ID(), handled
}

// launchChanged emits EvLaunchChanged for conv and waits until the manager
// has acted on it.
func launchChanged(t *testing.T, s *stubSession, conv string, handled <-chan string) {
	t.Helper()
	s.emit(provider.Event{Kind: provider.EvLaunchChanged, AgentSessionID: conv})
	select {
	case <-handled:
	case <-time.After(5 * time.Second):
		t.Fatal("EvLaunchChanged was not handled")
	}
}

// screenShows reports whether a row of tm's screen contains want.
func screenShows(tm *term.Terminal, want string) bool {
	for _, row := range tm.ScreenText() {
		if strings.Contains(row, want) {
			return true
		}
	}
	return false
}

// seeOutput reads v until its output has contained want.
func seeOutput(t *testing.T, v *term.Viewer, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got strings.Builder
	for !strings.Contains(got.String(), want) {
		ev, err := v.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for %q: %v (got %q)", want, err, got.String())
		}
		if ev.Kind == term.EventExit {
			t.Fatalf("the terminal ended before showing %q (got %q)", want, got.String())
		}
		got.Write(ev.Data)
	}
}

// waitingTerminal opens the agent terminal of a waiting launch: it has no
// process and shows the waiting text.
func waitingTerminal(t *testing.T, m *session.Manager, id string) *term.Terminal {
	t.Helper()
	tm, err := m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	if !tm.Waiting() || tm.Process() != nil {
		t.Fatalf("Waiting %v, Process %v: want a terminal with no process", tm.Waiting(), tm.Process())
	}
	if !screenShows(tm, launchWaitText) {
		t.Fatalf("the screen %q lacks the waiting text", tm.ScreenText())
	}
	return tm
}

// A viewer of the waiting terminal sees the text and no process; on the
// readiness the same viewer, without subscribing again, sees the command
// start in that terminal, which the provider is handed.
func TestWaitingTerminalStartsOnReadiness(t *testing.T) {
	m, s, id, handled := launchSession(t, time.Minute)
	tm := waitingTerminal(t, m, id)
	v, _, err := tm.Subscribe(term.SubscribeOptions{ID: "phone", Drive: true})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if s.attaches() != 0 {
		t.Fatal("the provider was handed a terminal with no process")
	}
	if _, err := m.RunningTerminal(id, term.SlotAgent); !errors.Is(err, session.ErrNotRunning) {
		t.Fatalf("RunningTerminal of a waiting terminal: %v, want ErrNotRunning", err)
	}
	before, _ := m.Session(id)
	s.setLaunch(readyLaunch(t, "tui-started"))
	launchChanged(t, s, s.AgentSessionID(), handled)
	seeOutput(t, v, "tui-started")
	if tm.Waiting() || tm.Process() == nil {
		t.Fatal("the terminal has no process after the readiness")
	}
	if got := m.Host().Get(host.SessionOwner(id), string(term.SlotAgent)); got != tm {
		t.Fatal("the agent slot holds another terminal")
	}
	if s.attaches() != 1 {
		t.Fatalf("Attach called %d times, want 1", s.attaches())
	}
	if _, err := m.RunningTerminal(id, term.SlotAgent); err != nil {
		t.Fatalf("RunningTerminal once started: %v", err)
	}
	// Not a turn event: the session's state is as it was.
	if after, _ := m.Session(id); !reflect.DeepEqual(before, after) {
		t.Fatalf("EvLaunchChanged changed the session:\n%+v\n%+v", before, after)
	}
	// A second readiness of the same conversation starts nothing more.
	launchChanged(t, s, s.AgentSessionID(), handled)
	if s.attaches() != 1 {
		t.Fatalf("Attach called %d times after a second readiness, want 1", s.attaches())
	}
}

// A waiting terminal nobody watches stops after UnwatchedGrace; a readiness
// afterwards starts nothing.
func TestUnwatchedWaitingTerminalStops(t *testing.T) {
	m, s, id, handled := launchSession(t, 200*time.Millisecond)
	tm := waitingTerminal(t, m, id)
	select {
	case <-tm.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the unwatched waiting terminal did not stop")
	}
	s.setLaunch(readyLaunch(t, "tui-started"))
	launchChanged(t, s, s.AgentSessionID(), handled)
	if got := m.Host().Get(host.SessionOwner(id), string(term.SlotAgent)); got != nil {
		t.Fatal("a readiness after the stop placed or started an agent terminal")
	}
	if tm.Process() != nil || s.attaches() != 0 {
		t.Fatalf("Process %v, Attach called %d times: want nothing started", tm.Process(), s.attaches())
	}
	if !running(m, id) {
		t.Fatal("the session stopped")
	}
}

// A readiness with nobody watching the waiting terminal starts nothing; the
// next Terminal call, for a viewer about to subscribe, starts the process
// in that same terminal.
func TestReadinessWithoutViewerStartsNothing(t *testing.T) {
	m, s, id, handled := launchSession(t, time.Minute)
	tm := waitingTerminal(t, m, id)
	s.setLaunch(readyLaunch(t, "tui-started"))
	launchChanged(t, s, s.AgentSessionID(), handled)
	if !tm.Waiting() || tm.Process() != nil || s.attaches() != 0 {
		t.Fatalf("Waiting %v, Process %v, Attach called %d times: want nothing started",
			tm.Waiting(), tm.Process(), s.attaches())
	}
	again, err := m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	if again != tm {
		t.Fatal("Terminal gave another terminal than the waiting one")
	}
	if tm.Waiting() || tm.Process() == nil || s.attaches() != 1 {
		t.Fatalf("Waiting %v, Process %v, Attach called %d times: want the process started in it",
			tm.Waiting(), tm.Process(), s.attaches())
	}
}

// A viewer waits on conversation A; /clear moves the session to B, which
// ends the waiting terminal, and a readiness of A starts nothing. The next
// viewer waits for B and joins it once B is ready.
func TestReadinessAfterClearStartsNothing(t *testing.T) {
	m, s, id, handled := launchSession(t, time.Minute)
	a := s.AgentSessionID()
	first := waitingTerminal(t, m, id)
	v, _, err := first.Subscribe(term.SubscribeOptions{ID: "phone", Drive: true})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	s.setAgentID("conversation-b")
	s.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "conversation-b", Source: provider.SourceClear})
	s.setLaunch(readyLaunch(t, "tui-started"))
	launchChanged(t, s, a, handled)
	select {
	case <-first.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the terminal waiting on the old conversation still runs after /clear")
	}
	if first.Process() != nil || s.attaches() != 0 {
		t.Fatalf("Process %v, Attach called %d times: a readiness of A started a TUI", first.Process(), s.attaches())
	}

	s.setLaunch(waitingLaunch)
	second := waitingTerminal(t, m, id)
	if second == first {
		t.Fatal("the next viewer got the old terminal")
	}
	w, _, err := second.Subscribe(term.SubscribeOptions{ID: "phone", Drive: true})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	s.setLaunch(readyLaunch(t, "tui-b"))
	launchChanged(t, s, a, handled)
	if !second.Waiting() || s.attaches() != 0 {
		t.Fatal("a readiness of A started the terminal waiting for B")
	}
	launchChanged(t, s, "conversation-b", handled)
	seeOutput(t, w, "tui-b")
	if s.attaches() != 1 {
		t.Fatalf("Attach called %d times, want 1", s.attaches())
	}
}

// A launch that is ready starts its command at once, with no waiting text.
func TestReadyLaunchStartsAtOnce(t *testing.T) {
	m, s, id, _ := launchSession(t, time.Minute)
	s.setLaunch(readyLaunch(t, "tui-started"))
	tm, err := m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	if tm.Waiting() || tm.Process() == nil {
		t.Fatal("a ready launch gave a waiting terminal")
	}
	if screenShows(tm, launchWaitText) {
		t.Fatal("a ready launch shows the waiting text")
	}
	if s.attaches() != 1 {
		t.Fatalf("Attach called %d times, want 1", s.attaches())
	}
}
