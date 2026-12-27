// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"slices"
	"sync"
	"testing"
	"time"
)

// TestVoiceExchangesExpire runs a voice exchange on the clock: it holds
// until `false`, the connection's close or 2 minutes without a renewal, and
// one client's end does not end another's.
func TestVoiceExchangesExpire(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	v := newVoiceExchanges(clock, nil, nil)
	const koe = "6f9619ff-8b86-d011-b42d-00c04fc964ff"

	if v.active(koe) {
		t.Fatal("active before any call")
	}
	v.set("6F9619FF-8B86-D011-B42D-00C04FC964FF", "phone", true)
	if !v.active(koe) {
		t.Fatal("not active after true (ids in any case)")
	}
	// Renewed every minute it lasts.
	advance(time.Minute)
	v.set(koe, "phone", true)
	advance(VoiceExchangeTimeout - time.Second)
	if !v.active(koe) {
		t.Fatal("renewed exchange expired early")
	}
	// Not renewed: gone after 2 minutes.
	advance(time.Second)
	if v.active(koe) {
		t.Fatal("active after 2 min without a renewal")
	}

	// Two clients: one's false leaves the other's.
	v.set(koe, "phone", true)
	v.set(koe, "ipad", true)
	v.set(koe, "phone", false)
	if !v.active(koe) {
		t.Fatal("ipad's exchange ended by phone's false")
	}
	v.dropClient("ipad")
	if v.active(koe) || len(v.by) != 0 {
		t.Fatalf("active after the connection closed: %v", v.by)
	}
	// Another session's exchange is not Koe's.
	v.set("other", "phone", true)
	if v.active(koe) {
		t.Fatal("another session's exchange counted")
	}
}

// An exchange renewed for good holds the session VoiceExchangeCap at most
// (a voice machine stuck out of idle listening held Koe's digests for 26
// minutes), until the client ends it and starts another.
func TestVoiceExchangeCap(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	v := newVoiceExchanges(func() time.Time { return now }, nil, nil)
	const koe = "koe"
	v.set(koe, "phone", true)
	for d := time.Duration(0); d < VoiceExchangeCap; d += time.Minute {
		if !v.active(koe) {
			t.Fatalf("not active after %v of renewals", d)
		}
		now = now.Add(time.Minute)
		v.set(koe, "phone", true)
	}
	if v.active(koe) {
		t.Fatal("still holding past the cap")
	}
	v.set(koe, "phone", false)
	v.set(koe, "phone", true)
	if !v.active(koe) {
		t.Fatal("a new exchange does not hold")
	}
}

// voiceDeadlines is afterFunc for tests: a hold's deadlines fire by hand.
type voiceDeadlines struct {
	mu    sync.Mutex
	armed []*voiceDeadline
}

type voiceDeadline struct {
	d       time.Duration
	f       func()
	stopped bool
}

func (t *voiceDeadline) Stop() bool { was := !t.stopped; t.stopped = true; return was }

func (v *voiceDeadlines) afterFunc(d time.Duration, f func()) voiceTimer {
	v.mu.Lock()
	defer v.mu.Unlock()
	t := &voiceDeadline{d: d, f: f}
	v.armed = append(v.armed, t)
	return t
}

// fire runs the deadlines of length d armed and not stopped.
func (v *voiceDeadlines) fire(d time.Duration) {
	v.mu.Lock()
	var due []*voiceDeadline
	for _, t := range v.armed {
		if !t.stopped && t.d == d {
			t.stopped = true
			due = append(due, t)
		}
	}
	v.mu.Unlock()
	for _, t := range due {
		t.f()
	}
}

// The session manager hears each time an exchange may have begun or ended
// (its input gate's change signal): the first `true`, a `false`, the
// connection's close, and the two deadlines of a hold, its expiry without
// a renewal and the cap. A renewal is no change, and moves the expiry.
func TestVoiceExchangesSignalChanges(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	var heard []string
	v := newVoiceExchanges(clock, nil, func(id string) { heard = append(heard, id) })
	dl := &voiceDeadlines{}
	v.afterFunc = dl.afterFunc
	expect := func(what string, want ...string) {
		t.Helper()
		if !slices.Equal(heard, want) {
			t.Fatalf("%s: heard %v, want %v", what, heard, want)
		}
		heard = nil
	}

	v.set("KOE", "phone", true)
	expect("began", "koe")
	v.set("koe", "phone", true)
	expect("renewed")
	v.set("koe", "phone", false)
	expect("ended", "koe")
	v.set("koe", "phone", false)
	expect("ended again")

	v.set("koe", "phone", true)
	v.set("other", "phone", true)
	heard = nil
	v.dropClient("phone")
	slices.Sort(heard)
	expect("connection closed", "koe", "other")

	// Not renewed: its expiry is a deadline that signals, and the gate
	// then reads no exchange.
	v.set("koe", "phone", true)
	heard = nil
	advance(VoiceExchangeTimeout)
	dl.fire(VoiceExchangeTimeout)
	expect("expired", "koe")
	if v.active("koe") {
		t.Fatal("active after its expiry")
	}

	// Renewed for good: the cap is a deadline that signals too.
	v.set("koe", "ipad", true)
	heard = nil
	advance(VoiceExchangeCap)
	v.set("koe", "ipad", true)
	dl.fire(VoiceExchangeCap)
	expect("capped", "koe")
	if v.active("koe") {
		t.Fatal("still holding past the cap")
	}
}
