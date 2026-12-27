// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// TopicKind says what an event is about.
type TopicKind string

// Kinds of topic.
const (
	TopicEngine  TopicKind = "engine"
	TopicSession TopicKind = "session"
	TopicChat    TopicKind = "chat"
	TopicProject TopicKind = "project"
)

// Topic says whom an event interests; the server filters with it.
type Topic struct {
	Kind TopicKind
	// SessionID is the session of a chat or session event (and of an
	// engine notice about one).
	SessionID string
	// ProjectID is the project of a project event, and of a session event
	// when the session belongs to a project.
	ProjectID string
}

// ProjectTopic is the topic of project id's events.
func ProjectTopic(id string) Topic {
	return Topic{Kind: TopicProject, ProjectID: id}
}

// SessionTopic is the topic of session id's events, for a session outside
// any project (the session events of one in a project carry its ProjectID
// too).
func SessionTopic(id string) Topic {
	return Topic{Kind: TopicSession, SessionID: id}
}

// Event is a fact the engine broadcasts. Frame is a KoeWire message of x-kind
// event (session.upsert|patch|removed, project.upsert|removed,
// chat.upsert, engine.notice, and those the domain areas add). The bus
// assigns no seq: the server does.
type Event struct {
	Topic Topic
	Frame koewire.Message
	Time  time.Time
}

// Publisher publishes events on the bus. The Manager is one; the domain
// stores get it from the assembly instead of the whole Manager.
type Publisher interface {
	Publish(Event)
}

// ErrSlowSubscriber ends a subscription whose reader fell more than its
// limit behind: the transport then resyncs it from the session state.
var ErrSlowSubscriber = errors.New("session: subscriber too slow")

// ErrSubscriptionClosed is returned by Next after Close.
var ErrSubscriptionClosed = errors.New("session: subscription closed")

// DefaultSubscriptionLimit is how many events a subscriber may have
// pending before it is cut off.
const DefaultSubscriptionLimit = 8192

// SubscribeOptions configure a subscription.
type SubscribeOptions struct {
	// SessionID limits it to the events of one session (Topic.SessionID);
	// empty is every event.
	SessionID string
	// Limit of pending events (DefaultSubscriptionLimit when zero).
	Limit int
	// Keep, when set, names the events a subscription cut off for being
	// slow still keeps: those it held when cut and those published after,
	// until Renew hands them to the reader with its next subscription. A
	// subscription without it stops receiving when cut.
	Keep func(Event) bool
}

// Subscription receives session events in order. A publisher never
// blocks on it: a subscriber that falls Limit events behind is ended with
// ErrSlowSubscriber.
type Subscription struct {
	opts   SubscribeOptions
	bus    *bus
	remove func()

	mu    sync.Mutex
	items []Event
	// kept are the events Keep kept since the subscription was cut.
	kept   []Event
	err    error
	notify chan struct{}
	done   chan struct{} // closed when err is set
}

func newSubscription(b *bus, opts SubscribeOptions, remove func()) *Subscription {
	opts.SessionID = strings.ToLower(opts.SessionID)
	if opts.Limit <= 0 {
		opts.Limit = DefaultSubscriptionLimit
	}
	return &Subscription{opts: opts, bus: b, remove: remove, notify: make(chan struct{}, 1), done: make(chan struct{})}
}

func (s *Subscription) push(ev Event) {
	if s.opts.SessionID != "" && ev.Topic.SessionID != s.opts.SessionID {
		return
	}
	keep := s.opts.Keep
	s.mu.Lock()
	if s.err != nil {
		if s.err == ErrSlowSubscriber && keep != nil && keep(ev) {
			s.kept = append(s.kept, ev)
		}
		s.mu.Unlock()
		return
	}
	cut := len(s.items) >= s.opts.Limit
	if cut {
		if keep != nil {
			for _, it := range s.items {
				if keep(it) {
					s.kept = append(s.kept, it)
				}
			}
			if keep(ev) {
				s.kept = append(s.kept, ev)
			}
		}
		s.items = nil
		s.err = ErrSlowSubscriber
		close(s.done)
	} else {
		s.items = append(s.items, ev)
	}
	s.mu.Unlock()
	s.signal()
	if cut && keep == nil {
		s.remove()
	}
}

// Renew replaces a subscription cut off for being slow: next receives
// every event published from now on, and kept are, in order, the events
// Keep kept from what the cut one held and what was published since, none
// of which next receives. The cut subscription is closed. Renew is atomic
// with the bus's publishing: every event is in kept, in next, or was read
// before the cut.
func (s *Subscription) Renew() (next *Subscription, kept []Event) {
	b := s.bus
	b.order.Lock()
	defer b.order.Unlock()
	next = b.subscribe(s.opts)
	s.mu.Lock()
	kept, s.kept = s.kept, nil
	s.mu.Unlock()
	s.Close()
	return next, kept
}

func (s *Subscription) signal() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// Next returns the next event, waiting for one. Once the subscription is
// over it returns its error (ErrSlowSubscriber, ErrSubscriptionClosed).
func (s *Subscription) Next(ctx context.Context) (Event, error) {
	for {
		s.mu.Lock()
		if len(s.items) > 0 {
			ev := s.items[0]
			s.items[0] = Event{}
			s.items = s.items[1:]
			s.mu.Unlock()
			return ev, nil
		}
		err := s.err
		s.mu.Unlock()
		if err != nil {
			return Event{}, err
		}
		select {
		case <-s.notify:
		case <-ctx.Done():
			return Event{}, ctx.Err()
		}
	}
}

// Pending is how many events wait to be read.
func (s *Subscription) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}

// Done is closed when the subscription ends (cut off or closed): a
// transport blocked writing to a client that stopped reading learns from
// it that the client fell behind, without waiting for Next.
func (s *Subscription) Done() <-chan struct{} { return s.done }

// Err is why the subscription ended, nil while it runs.
func (s *Subscription) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Close ends the subscription; pending events are dropped.
func (s *Subscription) Close() {
	s.mu.Lock()
	if s.err == nil {
		s.err = ErrSubscriptionClosed
		close(s.done)
	}
	s.items = nil
	s.kept = nil
	s.mu.Unlock()
	s.signal()
	s.remove()
}

// Bus is a bus of its own, outside any Manager, for the tests of an area
// that follows one (Follow): the zero value is ready.
type Bus struct{ b bus }

// Subscribe subscribes to the bus (Subscriber).
func (b *Bus) Subscribe(opts SubscribeOptions) *Subscription { return b.b.subscribe(opts) }

// Publish puts ev on the bus (Publisher).
func (b *Bus) Publish(ev Event) { b.b.publish(ev) }

// bus fans events out to the subscriptions.
type bus struct {
	// order makes every subscriber see the events in the same order.
	order sync.Mutex
	mu    sync.Mutex
	subs  map[*Subscription]struct{}
}

func (b *bus) subscribe(opts SubscribeOptions) *Subscription {
	var s *Subscription
	s = newSubscription(b, opts, func() {
		b.mu.Lock()
		delete(b.subs, s)
		b.mu.Unlock()
	})
	b.mu.Lock()
	if b.subs == nil {
		b.subs = map[*Subscription]struct{}{}
	}
	b.subs[s] = struct{}{}
	b.mu.Unlock()
	return s
}

func (b *bus) publish(ev Event) {
	b.order.Lock()
	defer b.order.Unlock()
	b.mu.Lock()
	subs := make([]*Subscription, 0, len(b.subs))
	for s := range b.subs {
		subs = append(subs, s)
	}
	b.mu.Unlock()
	for _, s := range subs {
		s.push(ev)
	}
}
