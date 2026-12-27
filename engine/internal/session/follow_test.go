// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// followLog is what a Follow loop saw: the labels of its events and
// "resync" where onResync ran.
type followLog struct {
	mu   sync.Mutex
	seen []string
	more chan struct{}
}

func (l *followLog) add(s string) {
	l.mu.Lock()
	l.seen = append(l.seen, s)
	l.mu.Unlock()
	select {
	case l.more <- struct{}{}:
	default:
	}
}

// waitFor waits until the log ends with want.
func (l *followLog) waitFor(t *testing.T, want ...string) []string {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		l.mu.Lock()
		seen := slices.Clone(l.seen)
		l.mu.Unlock()
		if len(seen) >= len(want) && slices.Equal(seen[len(seen)-len(want):], want) {
			return seen
		}
		select {
		case <-l.more:
		case <-deadline:
			t.Fatalf("saw %v, want it to end with %v", seen, want)
		}
	}
}

// labelled is an engine event the test tells apart by its label.
func labelled(label string) session.Event {
	return session.Event{
		Topic: session.Topic{Kind: session.TopicEngine, SessionID: label},
		Frame: &koewire.EngineNotice{Level: koewire.EngineNoticeLevelInfo, Message: texts.SessionActionFailed(label)},
	}
}

// TestFollowResubscribesBeforeResync: a loop that falls behind is cut,
// subscribes again and then resyncs once; what is published from the new
// subscription on (even from onResync itself) reaches it in order, the
// events Keep kept come right after the resync, and the loop ends with its
// context.
func TestFollowResubscribesBeforeResync(t *testing.T) {
	h := newHarness(t, script.Script{})
	log := &followLog{more: make(chan struct{}, 1)}
	hold := make(chan struct{})
	held := make(chan struct{})
	var once sync.Once
	resyncs := 0
	ctx, cancel := context.WithCancel(context.Background())
	run := session.Follow(ctx, h.m,
		session.SubscribeOptions{Limit: 2, Keep: func(ev session.Event) bool { return ev.Topic.SessionID == "kept" }},
		func(ev session.Event) {
			log.add(ev.Topic.SessionID)
			if ev.Topic.SessionID == "first" {
				once.Do(func() { close(held) })
				<-hold
			}
		},
		func() {
			resyncs++
			log.add("resync")
			// Published after the renewal: the new subscription has it.
			h.m.Publish(labelled("during-resync"))
		})
	done := make(chan struct{})
	go func() {
		defer close(done)
		run()
	}()

	// Subscribed when Follow returned: the first event reaches the loop,
	// which then stops reading until the subscription is cut.
	h.m.Publish(labelled("first"))
	<-held
	for i := range 3 {
		h.m.Publish(labelled(fmt.Sprint("lost-", i)))
	}
	h.m.Publish(labelled("kept"))
	close(hold)
	log.waitFor(t, "first", "resync", "kept", "during-resync")
	// One at a time, within the limit: nothing more is cut.
	for i := range 3 {
		h.m.Publish(labelled(fmt.Sprint("after-", i)))
		log.waitFor(t, fmt.Sprint("after-", i))
	}
	seen := log.waitFor(t, "first", "resync", "kept", "during-resync", "after-0", "after-1", "after-2")
	if len(seen) != 7 || resyncs != 1 {
		t.Fatalf("saw %v with %d resyncs, want the cut events lost and one resync", seen, resyncs)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Follow did not return when its context ended")
	}
}

// TestFollowStopsWhenCtxEndsDuringResync: a context that ends while
// onResync runs ends the loop when onResync returns; neither the events
// kept from the cut subscription nor those published during onResync reach
// onEvent.
func TestFollowStopsWhenCtxEndsDuringResync(t *testing.T) {
	h := newHarness(t, script.Script{})
	log := &followLog{more: make(chan struct{}, 1)}
	hold := make(chan struct{})
	held := make(chan struct{})
	var once sync.Once
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	run := session.Follow(ctx, h.m,
		session.SubscribeOptions{Limit: 2, Keep: func(ev session.Event) bool { return ev.Topic.SessionID == "kept" }},
		func(ev session.Event) {
			log.add(ev.Topic.SessionID)
			if ev.Topic.SessionID == "first" {
				once.Do(func() { close(held) })
				<-hold
			}
		},
		func() {
			log.add("resync")
			h.m.Publish(labelled("during-resync"))
			cancel()
		})
	done := make(chan struct{})
	go func() {
		defer close(done)
		run()
	}()

	h.m.Publish(labelled("first"))
	<-held
	for i := range 3 {
		h.m.Publish(labelled(fmt.Sprint("lost-", i)))
	}
	h.m.Publish(labelled("kept"))
	close(hold)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Follow did not return when its context ended during onResync")
	}
	log.mu.Lock()
	seen := slices.Clone(log.seen)
	log.mu.Unlock()
	if want := []string{"first", "resync"}; !slices.Equal(seen, want) {
		t.Fatalf("saw %v, want %v: onEvent ran after the context ended", seen, want)
	}
}
