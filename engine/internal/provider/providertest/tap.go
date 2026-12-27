// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"context"
	"sync"

	"koecode.ai/engine/internal/provider"
)

// Tap wraps a provider so a test knows when the reader of its sessions'
// events, one that answers every permission request at once (the plan
// agents' driver), handled one: Handled(kind) is closed once an event of
// that kind was taken and handled. The tap hands the reader one event at a
// time, and after an event of a kind asked for, a permission request of its
// own (ToolUseID TapRequest) whose answer it keeps: the reader answering
// it means it is done with the event before and with the request itself,
// so nothing of the reader's runs after Handled is closed until the
// session's next event. Nothing waits on a clock.
type Tap struct {
	provider.Provider

	mu      sync.Mutex
	handled map[provider.EventKind]chan struct{}
}

// TapRequest is the ToolUseID of the tap's own permission requests.
const TapRequest = "providertest-tap"

// NewTap is p, tapped.
func NewTap(p provider.Provider) *Tap {
	return &Tap{Provider: p, handled: map[provider.EventKind]chan struct{}{}}
}

// Handled is closed once the reader handled an event of kind. Ask before
// the event can come.
func (t *Tap) Handled(kind provider.EventKind) <-chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	ch := t.handled[kind]
	if ch == nil {
		ch = make(chan struct{})
		t.handled[kind] = ch
	}
	return ch
}

// waiting is the channel of kind when it was asked for and not closed yet.
func (t *Tap) waiting(kind provider.EventKind) chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ch := t.handled[kind]; ch != nil && t.waitingLocked(ch) {
		return ch
	}
	return nil
}

// done closes ch, kind's channel, once.
func (t *Tap) done(kind provider.EventKind, ch chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.handled[kind] == ch && t.waitingLocked(ch) {
		close(ch)
	}
}

func (t *Tap) waitingLocked(ch chan struct{}) bool {
	select {
	case <-ch:
		return false
	default:
		return true
	}
}

// Open opens the provider's session and taps its events.
func (t *Tap) Open(ctx context.Context, cfg provider.SessionConfig, h provider.Host) (provider.Session, error) {
	s, err := t.Provider.Open(ctx, cfg, h)
	if err != nil {
		return nil, err
	}
	ts := &tapSession{Session: s, out: make(chan provider.Event), closed: make(chan struct{}), answered: make(chan struct{})}
	go ts.pump(t)
	return ts, nil
}

type tapSession struct {
	provider.Session
	out       chan provider.Event
	closed    chan struct{}
	closeOnce sync.Once
	answered  chan struct{} // gets the reader's answer to the tap's request
}

// AnswerPermission keeps the answer to the tap's own request and passes
// any other on.
func (s *tapSession) AnswerPermission(ctx context.Context, a provider.PermissionAnswer) error {
	if a.ToolUseID != TapRequest {
		return s.Session.AnswerPermission(ctx, a)
	}
	select {
	case s.answered <- struct{}{}:
	case <-s.closed:
	}
	return nil
}

func (s *tapSession) Events() <-chan provider.Event { return s.out }

func (s *tapSession) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	return s.Session.Close()
}

// pump hands the session's events to the reader one at a time, until they
// end or the session is closed.
func (s *tapSession) pump(t *Tap) {
	defer close(s.out)
	for ev := range s.Session.Events() {
		if !s.give(ev) {
			return
		}
		if ch := t.waiting(ev.Kind); ch != nil {
			if !s.give(provider.Event{Kind: provider.EvPermissionRequested, Signal: provider.SignalProtocol, Tool: TapRequest, ToolUseID: TapRequest, Time: ev.Time}) {
				return
			}
			select {
			case <-s.answered:
			case <-s.closed:
				return
			}
			t.done(ev.Kind, ch)
		}
	}
}

func (s *tapSession) give(ev provider.Event) bool {
	select {
	case s.out <- ev:
		return true
	case <-s.closed:
		return false
	}
}
