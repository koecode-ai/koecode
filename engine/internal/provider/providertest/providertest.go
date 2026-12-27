// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package providertest is what the providers' tests share: a Rig that
// opens sessions of any provider.Provider on a process host of the test's
// own, the next event of a session, and an EventLog and a Driver for the
// tests that wait for a session's events in order (the real-server
// tests). Two batteries every provider runs with its fake agent:
// CheckContract, the contract of provider.Session, and CheckReplies, each
// reply reaching the session once, whole, before the turn ends (a reply in
// chunks, text around a tool, a cut turn). The providers with an agent
// server of their own also run CheckTurnEnd, the one end of a turn. It
// holds nothing of any one provider.
package providertest

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/realtests"
)

// Rig is one engine-side setup for a provider: a process host and the
// state and project folders under Base, the test's own folder.
type Rig struct {
	T     *testing.T
	Procs *host.Host
	Base  string
	State string
	Cwd   string
}

// NewRig makes the folders (Base/state, Base/proj) and the host.
func NewRig(t *testing.T) *Rig {
	t.Helper()
	base := t.TempDir()
	r := &Rig{T: t, Procs: host.New(host.Config{Grace: 300 * time.Millisecond}), Base: base,
		State: filepath.Join(base, "state"), Cwd: filepath.Join(base, "proj")}
	for _, d := range []string{r.State, r.Cwd} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// Open opens the engine session id of p with cfg's other fields (its own
// process owner, the rig's state folder, Cwd unless cfg names one) and h
// as its provider.Host (nil is AllowAll). The owner and the session close
// when the test ends.
func (r *Rig) Open(p provider.Provider, h provider.Host, id string, cfg provider.SessionConfig) (provider.Session, error) {
	r.T.Helper()
	owner := host.SessionOwner(id)
	if err := r.Procs.Open(owner); err != nil {
		r.T.Fatal(err)
	}
	r.T.Cleanup(func() { _ = r.Procs.CloseOwner(context.Background(), owner) })
	cfg.SessionID, cfg.StateDir, cfg.Spawner = id, r.State, r.Procs.For(owner)
	if cfg.Cwd == "" {
		cfg.Cwd = r.Cwd
	}
	s, err := p.Open(testutil.Context(r.T, 20*time.Second), cfg, h)
	if err != nil {
		return nil, err
	}
	r.T.Cleanup(func() { _ = s.Close() })
	return s, nil
}

// StartAgent starts the agent's command of session id (s.Launch) as the
// engine does, in the agent slot of a 120×40 terminal in dir (Cwd when
// empty), and returns the terminal, which the caller attaches to s.
func (r *Rig) StartAgent(s provider.Session, id, dir string) *term.Terminal {
	r.T.Helper()
	if dir == "" {
		dir = r.Cwd
	}
	spec := s.Launch().Command
	spec.Cols, spec.Rows, spec.Dir = 120, 40, dir
	agent, err := r.Procs.Start(host.SessionOwner(id), string(term.SlotAgent), spec)
	if err != nil {
		r.T.Fatal(err)
	}
	return agent
}

// NextEvent is the session's next event, failing the test after 5 s or
// when its events end.
func NextEvent(t testing.TB, s provider.Session) provider.Event {
	t.Helper()
	select {
	case ev, ok := <-s.Events():
		if !ok {
			t.Fatal("events closed")
		}
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	return provider.Event{}
}

// EventLog collects the events of one or more sessions as they come (a
// session and the one that resumes it), for tests that look at them in
// order: each wait looks at the events after the ones already looked at.
type EventLog struct {
	t    testing.TB
	wait time.Duration

	mu     sync.Mutex
	events []provider.Event
	more   chan struct{}
	seen   int // events already looked at
}

// NewEventLog is an empty log whose waits fail the test after wait.
func NewEventLog(t testing.TB, wait time.Duration) *EventLog {
	return &EventLog{t: t, wait: wait, more: make(chan struct{}, 1)}
}

// Follow adds the events of s to the log until they end.
func (l *EventLog) Follow(s provider.Session) {
	go func() {
		for ev := range s.Events() {
			l.mu.Lock()
			l.events = append(l.events, ev)
			l.mu.Unlock()
			select {
			case l.more <- struct{}{}:
			default:
			}
		}
	}()
}

// Next is the next event of kind after the ones already looked at; the
// events skipped on the way count as looked at.
func (l *EventLog) Next(kind provider.EventKind) provider.Event {
	l.t.Helper()
	var found provider.Event
	l.nextOf(func(ev provider.Event) bool {
		found = ev
		return ev.Kind == kind
	}, func() string { return "no event of kind " + strconv.Itoa(int(kind)) })
	return found
}

// NextOf looks at the events after the ones already looked at, passing
// each to f, until f returns true.
func (l *EventLog) NextOf(f func(provider.Event) bool) {
	l.t.Helper()
	l.nextOf(f, func() string { return "not seen" })
}

func (l *EventLog) nextOf(f func(provider.Event) bool, what func() string) {
	l.t.Helper()
	deadline := time.After(l.wait)
	for {
		l.mu.Lock()
		for l.seen < len(l.events) {
			ev := l.events[l.seen]
			l.seen++
			l.mu.Unlock()
			if f(ev) {
				return
			}
			l.mu.Lock()
		}
		l.mu.Unlock()
		select {
		case <-l.more:
		case <-deadline:
			l.t.Fatalf("%s in %s; events: %s", what(), l.wait, l.Kinds())
		}
	}
}

// Since are the events of kind among those looked at from index from.
func (l *EventLog) Since(from int, kind provider.EventKind) []provider.Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []provider.Event
	for _, ev := range l.events[from:l.seen] {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}

// All is every event collected so far, in the order they came, whether
// looked at or not.
func (l *EventLog) All() []provider.Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.events)
}

// Mark is the index from which Since counts.
func (l *EventLog) Mark() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.seen
}

// Ran reports whether a tool named tool finished with success among the
// events looked at since from.
func (l *EventLog) Ran(from int, tool string) bool {
	for _, ev := range l.Since(from, provider.EvToolFinished) {
		if ev.Tool == tool && ev.Success {
			return true
		}
	}
	return false
}

// Kinds is every event's kind (and tool), for a failure's message.
func (l *EventLog) Kinds() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var b strings.Builder
	for _, ev := range l.events {
		b.WriteString(" ")
		b.WriteString(strconv.Itoa(int(ev.Kind)))
		if ev.Tool != "" {
			b.WriteString(":" + ev.Tool)
		}
	}
	return b.String()
}

// Driver drives a session S in a test: its events (the EventLog), its
// prompts and answers, waiting at most Wait, and its project folder Work.
// On a real agent, Budget (realtests.Start) counts its prompts.
type Driver struct {
	*EventLog
	T      *testing.T
	S      provider.Session
	Work   string
	Wait   time.Duration
	Budget *realtests.Meter
}

// NewDriver follows s's events.
func NewDriver(t *testing.T, s provider.Session, work string, wait time.Duration) *Driver {
	d := &Driver{EventLog: NewEventLog(t, wait), T: t, S: s, Work: work, Wait: wait}
	d.Follow(s)
	return d
}

// Prompt sends text, within the Budget.
func (d *Driver) Prompt(text string) {
	d.T.Helper()
	d.Budget.Prompt(d.T)
	if err := d.S.SendPrompt(testutil.Context(d.T, d.Wait), provider.Prompt{Text: text}); err != nil {
		d.T.Fatalf("prompt %q: %v", text, err)
	}
}

// Turn sends text and waits for its end; it returns the index the turn's
// events start at.
func (d *Driver) Turn(text string) int {
	d.T.Helper()
	from := d.Mark()
	d.Prompt(text)
	d.Next(provider.EvProcessingFinished)
	return from
}

// Answer answers the permission ev asked.
func (d *Driver) Answer(ev provider.Event, granted, always bool) {
	d.T.Helper()
	if err := d.S.AnswerPermission(testutil.Context(d.T, d.Wait), provider.PermissionAnswer{Granted: granted, Always: always, ToolUseID: ev.ToolUseID}); err != nil {
		d.T.Fatalf("answer %s: %v", ev.Tool, err)
	}
}

// Exists tells whether name exists in the project folder.
func (d *Driver) Exists(name string) bool {
	_, err := os.Stat(filepath.Join(d.Work, name))
	return err == nil
}
