// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
)

// The inbox: a burst of events is one digest, handed to the session's
// delivery queue, which delivers it when the session can take input, however
// long that takes; what a closed session drops is forgotten; an event no
// longer true at the hand-over is left out.

// inbox stands in for the sessions' delivery queues: it records the
// digests handed over, with answers (Queued once they run out), and lets a
// test withdraw or report them.
type inbox struct {
	mu      sync.Mutex
	got     []delivered
	answers []plans.Delivery
	signal  chan struct{}
	// queued are the digests in the queues, in flight or not.
	queued []delivered
}

type delivered struct {
	session  string
	id       string
	digest   plans.NoticeDigest
	inFlight bool
}

func newInbox(answers ...plans.Delivery) *inbox {
	return &inbox{answers: answers, signal: make(chan struct{}, 64)}
}

func (b *inbox) queue(session, id string, d plans.NoticeDigest) plans.Delivery {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.got = append(b.got, delivered{session: session, id: id, digest: d})
	answer := plans.Queued
	if len(b.answers) > 0 {
		answer, b.answers = b.answers[0], b.answers[1:]
	}
	if answer == plans.Queued {
		b.queued = append(b.queued, delivered{session: session, id: id, digest: d})
	}
	b.signal <- struct{}{}
	return answer
}

func (b *inbox) withdraw(session string, ids []string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	b.queued = slices.DeleteFunc(b.queued, func(d delivered) bool {
		if d.session != session || d.inFlight || !slices.Contains(ids, d.id) {
			return false
		}
		out = append(out, d.id)
		return true
	})
	return out
}

// report reports the oldest digest in the queue to n, as the queue's
// report hook does.
func (b *inbox) report(t *testing.T, n *plans.Notices, delivered bool) {
	t.Helper()
	b.mu.Lock()
	if len(b.queued) == 0 {
		b.mu.Unlock()
		t.Fatal("no digest in the queue")
	}
	d := b.queued[0]
	b.queued = b.queued[1:]
	b.mu.Unlock()
	n.Report(d.session, d.id, plans.NoticeReport{PlanID: d.digest.PlanID, Text: d.digest.Text,
		Delivered: delivered})
}

func (b *inbox) take() []delivered {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.got
	b.got = nil
	return out
}

// wait waits for n more hand-overs.
func (b *inbox) wait(t *testing.T, n int) {
	t.Helper()
	for range n {
		select {
		case <-b.signal:
		case <-time.After(5 * time.Second):
			t.Fatal("no delivery")
		}
	}
}

// manual is an inbox whose loop never fires: the tests call Flush.
func manual(b *inbox, now func() time.Time) *plans.Notices {
	return plans.NewNotices(plans.NoticesConfig{Queue: b.queue, Withdraw: b.withdraw, Coalesce: time.Hour, Now: now})
}

// notice is a notice of plan, as any plan's events give it.
func notice(header, line, footer, plan string) plans.Notice {
	return plans.Notice{Header: header, Line: line, Footer: footer, PlanID: plan}
}

func TestNoticesDigest(t *testing.T) {
	b := newInbox()
	n := manual(b, nil)
	n.Post("s", notice("Plan 1 «P» (Alpha)", "#1 «A»: STOPPED (its agent asks)", "Answer it.", "p1"))
	n.Post("s", notice("Plan 2 «Q» (Alpha)", "#1 «X»: delivered to the plan branch", "Try it.", "p2"))
	n.Post("s", notice("Plan 1 «P» (Alpha)", "#2 «B»: STOPPED (its agent asks)", "Answer it.", "p1"))
	n.Post("s", notice("Plan 1 «P» (Alpha)", "#3 «C»: delivered to the plan branch", "Try it.", "p1"))
	n.Post("", notice("H", "nobody asked", "F", "p1"))
	if left := n.Flush(); left != 0 {
		t.Fatalf("Flush left %d sessions", left)
	}
	got := b.take()
	if len(got) != 1 || got[0].session != "s" || got[0].id == "" {
		t.Fatalf("deliveries = %+v, want one digest for s", got)
	}
	want := "[KoeCode] Plan 1 «P» (Alpha):\n- #1 «A»: STOPPED (its agent asks)\n- #2 «B»: STOPPED (its agent asks)\n- #3 «C»: delivered to the plan branch\n\n" +
		"Plan 2 «Q» (Alpha):\n- #1 «X»: delivered to the plan branch\n\nAnswer it.\nTry it."
	if d := got[0].digest; d.Text != want || d.PlanID != "" {
		t.Fatalf("digest = %q (%s),\nwant %q", d.Text, d.PlanID, want)
	}

	// One plan: its id stays.
	n.Post("s", notice("H", "a", "F", "p1"))
	n.Post("s", notice("H", "b", "F", "p1"))
	n.Post("s2", notice("H", "c", "F", "p1"))
	n.Flush()
	got = b.take()
	if len(got) != 2 || got[0].session != "s" || got[1].session != "s2" {
		t.Fatalf("deliveries = %+v, want s then s2", got)
	}
	if d := got[0].digest; d.PlanID != "p1" || d.Text != "[KoeCode] H:\n- a\n- b\n\nF" {
		t.Fatalf("digest of s = %+v", d)
	}
	if d := got[1].digest; d.PlanID != "p1" || d.Text != "[KoeCode] H:\n- c\n\nF" {
		t.Fatalf("digest of s2 = %+v", d)
	}
}

// TestNoticesCoalesce runs the inbox's own loop: the events of the
// coalescing window go to the queue as one digest, once; nothing is handed
// again on a clock; a new event starts the loop again.
func TestNoticesCoalesce(t *testing.T) {
	b := newInbox()
	n := plans.NewNotices(plans.NoticesConfig{Queue: b.queue, Coalesce: 100 * time.Millisecond})
	defer n.Close()
	start := time.Now()
	n.Post("s", notice("H", "one", "F", "p"))
	n.Post("s", notice("H", "two", "F", "p"))
	b.wait(t, 1)
	if since := time.Since(start); since < 100*time.Millisecond {
		t.Fatalf("handed over after %v, before the coalescing window", since)
	}
	if first := b.take(); len(first) != 1 || first[0].digest.Text != "[KoeCode] H:\n- one\n- two\n\nF" {
		t.Fatalf("first hand-over = %+v", first)
	}
	if left := n.Flush(); left != 0 {
		t.Fatalf("%d sessions still wait after the hand-over", left)
	}
	n.Post("s", notice("H", "three", "F", "p"))
	b.wait(t, 1)
	if got := b.take(); len(got) != 1 || got[0].digest.Text != "[KoeCode] H:\n- three\n\nF" {
		t.Fatalf("after a new event = %+v", got)
	}
}

func TestNoticesDropAndNoMaxAge(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	clock := func() time.Time { return now }

	// A closed session: dropped, not kept for when it opens.
	b := newInbox(plans.Drop)
	n := manual(b, clock)
	n.Post("s", notice("H", "a", "F", "p"))
	if left := n.Flush(); left != 0 {
		t.Fatalf("a dropped digest is kept: %d", left)
	}
	n.Flush()
	if got := b.take(); len(got) != 1 {
		t.Fatalf("hand-overs = %+v, want one", got)
	}
	if got := n.Take("s", "p"); len(got) != 0 {
		t.Fatalf("a dropped digest is still taken: %+v", got)
	}

	// No age limit: notices of hours ago are handed as one digest; a drop
	// in the queue (its session closed) is forgotten.
	b = newInbox()
	n = manual(b, clock)
	n.Post("s", notice("H", "old", "F", "p"))
	now = now.Add(5 * time.Hour)
	n.Post("s", notice("H", "new", "F", "p"))
	n.Flush()
	if got := b.take(); len(got) != 1 || !strings.Contains(got[0].digest.Text, "old") || !strings.Contains(got[0].digest.Text, "new") {
		t.Fatalf("hand-overs = %+v, want one with both", got)
	}
	b.report(t, n, false)
	if got := n.Take("s", "p"); len(got) != 0 {
		t.Fatalf("a digest the queue dropped is still taken: %+v", got)
	}

	// A digest queued before a restart is no longer the inbox's: its
	// report changes nothing.
	n.Report("s", "from-before", plans.NoticeReport{PlanID: "p", Text: "[KoeCode] H:\n- a\n\nF"})
	if left := n.Flush(); left != 0 || len(b.take()) != 0 {
		t.Fatal("a report from before the restart handed something over")
	}
}

// TestNoticesRelevance: an event is checked again at the hand-over (the
// step was answered from a device meanwhile).
func TestNoticesRelevance(t *testing.T) {
	b := newInbox()
	n := manual(b, nil)
	relevant := true
	stale := notice("H", "answered meanwhile", "Answer it.", "p")
	stale.Relevant = func() bool { return relevant }
	n.Post("s", stale)
	n.Post("s", notice("H", "still stopped", "Answer it.", "p"))
	n.Flush()
	relevant = false
	n.Post("s", stale)
	n.Post("s", notice("H", "still stopped", "Answer it.", "p"))
	n.Flush()
	got := b.take()
	if len(got) != 2 || got[0].digest.Text != "[KoeCode] H:\n- answered meanwhile\n- still stopped\n\nAnswer it." ||
		got[1].digest.Text != "[KoeCode] H:\n- still stopped\n\nAnswer it." || got[1].digest.PlanID != "p" {
		t.Fatalf("hand-overs = %+v", got)
	}

	// Nothing relevant left: no hand-over, nothing kept.
	only := notice("H", "x", "F", "p")
	only.Relevant = func() bool { return false }
	n.Post("s", only)
	if left := n.Flush(); left != 0 {
		t.Fatalf("irrelevant events kept: %d", left)
	}
	if got := b.take(); len(got) != 0 {
		t.Fatalf("irrelevant events handed over: %+v", got)
	}
}

// Close ends the inbox's loop at once, even inside its coalescing window,
// and hands nothing over afterwards: what was pending and what is posted
// later are dropped.
func TestNoticesClose(t *testing.T) {
	b := newInbox()
	n := plans.NewNotices(plans.NoticesConfig{Queue: b.queue, Coalesce: time.Hour})
	n.Post("s", notice("H", "one", "F", "p"))
	closed := make(chan struct{})
	go func() {
		n.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not end the coalescing wait")
	}
	n.Post("s", notice("H", "two", "F", "p"))
	n.Close()
	if got := b.take(); len(got) != 0 {
		t.Fatalf("handed over after Close: %+v", got)
	}
}

// A new owner takes a plan's notices: those pending, and those of a digest
// still waiting in the old owner's queue (withdrawn; the digest's other
// notices go again). A digest in flight stays with the old owner.
func TestNoticesTakeWithdrawsQueued(t *testing.T) {
	b := newInbox()
	n := manual(b, nil)
	n.Post("old", plans.Notice{Header: "Login", Line: "a", PlanID: "p1"})
	n.Post("old", plans.Notice{Header: "Search", Line: "b", PlanID: "p2"})
	n.Flush()
	n.Post("old", plans.Notice{Header: "Login", Line: "c", PlanID: "p1"})
	taken := n.Take("old", "p1")
	if len(taken) != 2 || taken[0].Line != "a" || taken[1].Line != "c" {
		t.Fatalf("taken %+v", taken)
	}
	if len(b.queued) != 0 {
		t.Fatalf("still queued %+v", b.queued)
	}
	b.take()
	n.Flush()
	if got := b.take(); len(got) != 1 || got[0].digest.Text != "[KoeCode] Search:\n- b\n\n" {
		t.Fatalf("hand-overs after the take = %+v", got)
	}

	// In flight: not withdrawn, not taken.
	b.queued[0].inFlight = true
	b.queued[0].digest.PlanID = "p2"
	if taken := n.Take("old", "p2"); len(taken) != 0 {
		t.Fatalf("took a digest in flight: %+v", taken)
	}
}

// A new owner takes the notices of a plan while a digest is being handed
// to the old one: the take waits for that hand-over, so nothing is handed
// twice and the queue is never cut under it. Run with -race.
func TestNoticesTakeDuringDelivery(t *testing.T) {
	for range 50 {
		entered := make(chan struct{})
		release := make(chan struct{})
		var mu sync.Mutex
		handed := map[string]int{}
		// The first hand-over always stops until the test has seen it and
		// lets it go; the later ones go at once. (Choosing by whether the
		// test was already waiting let a hand-over that came first pass
		// unseen, and the test then waited for ever.)
		var first atomic.Bool
		b := plans.NewNotices(plans.NoticesConfig{Coalesce: time.Hour, Queue: func(_, _ string, d plans.NoticeDigest) plans.Delivery {
			if first.CompareAndSwap(false, true) {
				entered <- struct{}{}
				<-release
			}
			mu.Lock()
			handed[d.Text]++
			mu.Unlock()
			return plans.Queued
		}})
		b.Post("old", plans.Notice{Header: "Login", Line: "a", PlanID: "p1"})
		b.Post("old", plans.Notice{Header: "Search", Line: "b", PlanID: "p2"})
		flushed := make(chan struct{})
		go func() {
			defer close(flushed)
			b.Flush()
		}()
		<-entered
		taken := make(chan []plans.Notice)
		go func() { taken <- b.Take("old", "p1") }()
		// A notice posted meanwhile stays for the next round.
		b.Post("old", plans.Notice{Header: "Search", Line: "c", PlanID: "p2"})
		close(release)
		<-flushed
		// No Withdraw: what the queue holds stays there.
		if got := <-taken; len(got) != 0 {
			t.Fatalf("took %d notices the old owner's queue holds", len(got))
		}
		b.Flush()
		b.Close()
		mu.Lock()
		for text, n := range handed {
			if n != 1 {
				t.Fatalf("%q handed %d times", text, n)
			}
		}
		if len(handed) != 2 {
			t.Fatalf("handed %v", handed)
		}
		mu.Unlock()
	}
}

// A hand-over that panics is a defect: the panic reaches the caller of
// Flush, and the batch it carried is not handed again by a later Flush.
// The session's next notices still go out, and Take does not wait on it.
func TestNoticesPanickingDeliveryIsNotRetried(t *testing.T) {
	var mu sync.Mutex
	var got []string
	panics := true
	b := plans.NewNotices(plans.NoticesConfig{Coalesce: time.Hour, Queue: func(_, _ string, d plans.NoticeDigest) plans.Delivery {
		mu.Lock()
		defer mu.Unlock()
		if panics {
			panics = false
			panic("delivery defect")
		}
		got = append(got, d.Text)
		return plans.Queued
	}})
	defer b.Close()
	b.Post("s1", notice("Login", "first", "Answer it.", "p1"))

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		b.Flush()
	}()
	if recovered != "delivery defect" {
		t.Fatalf("Flush's caller got %v, want the hand-over's panic", recovered)
	}
	if left := b.Flush(); left != 0 {
		t.Fatalf("sessions still waiting after the panic = %d", left)
	}
	b.Post("s1", notice("Login", "second", "Answer it.", "p1"))
	if left := b.Flush(); left != 0 {
		t.Fatalf("sessions still waiting = %d", left)
	}
	b.Flush()
	if taken := b.Take("s1", "p1"); len(taken) != 0 {
		t.Fatalf("taken = %+v", taken)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || !strings.Contains(got[0], "second") || strings.Contains(got[0], "first") {
		t.Fatalf("handed %q, want only the second notice", got)
	}
}

// A digest queued before a restart is unknown to the inbox, which lives in
// memory: delivered after the start, it is the session's opportunity for
// its plans (the report's PlanIDs) until the turn that took it ends; a
// turn that ended before its report came opens nothing.
func TestNoticesDigestQueuedBeforeRestart(t *testing.T) {
	n := plans.NewNotices(plans.NoticesConfig{Queue: func(string, string, plans.NoticeDigest) plans.Delivery { return plans.Queued }, Coalesce: time.Hour})
	t.Cleanup(n.Close)
	n.Report("web", "old-1", plans.NoticeReport{PlanID: "p1", PlanIDs: []string{"p1", "p2"}, Delivered: true})
	if !n.Waiting("web", "p1") || !n.Waiting("web", "p2") || n.Waiting("api", "p1") {
		t.Fatal("the delivered digest is not web's opportunity for its plans")
	}
	n.TurnEnded("web", []string{"old-1"})
	if n.Waiting("web", "p1") || n.Waiting("web", "p2") {
		t.Fatal("the opportunity outlived its turn")
	}

	n.TurnEnded("web", []string{"old-2"})
	n.Report("web", "old-2", plans.NoticeReport{PlanID: "p1", PlanIDs: []string{"p1"}, Delivered: true})
	if n.Waiting("web", "p1") {
		t.Fatal("a late report opened a turn that is over")
	}
	n.Report("web", "old-3", plans.NoticeReport{PlanID: "p1", PlanIDs: []string{"p1"}})
	if n.Waiting("web", "p1") {
		t.Fatal("a digest not delivered opened an opportunity")
	}
}
