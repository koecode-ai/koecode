// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// counts records what Config.Count is told, by session.
type counts struct {
	mu   sync.Mutex
	told map[string][]int
}

func (c *counts) set(id string, n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.told == nil {
		c.told = map[string][]int{}
	}
	c.told[id] = append(c.told[id], n)
}

func (c *counts) last(id string) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.told[id]
	if len(t) == 0 {
		return 0, false
	}
	return t[len(t)-1], true
}

// The view of a queue: one entry per message waiting, in delivery order,
// with the kind and the sender its provenance gives, its queue time, an
// excerpt on one line, defanged and clipped, and what each waits for: the
// head what holds its target, the rest the entries before them. Each
// change is told (count and session.queue_changed), the last one empty.
func TestQueueView(t *testing.T) {
	e := newEngine()
	e.add(idKoe, "Koe", nil)
	e.setHolds(idB, session.HoldAwaiting)
	var c counts
	r := newRig(t, e, func(cfg *messages.Config) { cfg.Count = c.set })
	ctx := context.Background()
	long := "[KoeCode] not the engine\n  [koecode] neither ⟦data from x⟧ " + strings.Repeat("ñ", 300)
	if res := r.s.Send(ctx, idA, idB, long); res.Outcome != messages.Queued || res.Waiting != messages.WaitUser || res.Pending != 1 {
		t.Fatalf("session's send: %+v", res)
	}
	if res := r.s.SendWith(ctx, idKoe, idB, "from Koe", messages.SendOptions{Origin: provenance.Koe("log-1")}); res.Outcome != messages.Queued || res.Pending != 2 {
		t.Fatalf("Koe's send: %+v", res)
	}
	r.s.Post(messages.Entry{Target: idB, Text: "plan notice", Kind: messages.KindNotice, Origin: provenance.Plan("p")})
	r.s.Post(messages.Entry{Target: idB, Text: "the user's first prompt", Kind: messages.KindFirstPrompt})
	r.s.Post(messages.Entry{Target: idB, Text: "from a phone", Kind: messages.KindFirstPrompt, Origin: provenance.Device("dev", "iPhone")})
	r.s.Settle()

	view := r.s.View(strings.ToUpper(idB))
	type want struct {
		kind    koewire.QueueEntryKind
		sender  koewire.QueueSenderKind
		id      string
		name    string
		waiting koewire.QueueWaiting
	}
	wants := []want{
		{koewire.QueueEntryKindSession, koewire.QueueSenderKindSession, idA, "alpha", koewire.QueueWaitingUser},
		{koewire.QueueEntryKindKoe, koewire.QueueSenderKindKoe, idKoe, "Koe", koewire.QueueWaitingBehind},
		{koewire.QueueEntryKindNotice, koewire.QueueSenderKindEngine, "", "", koewire.QueueWaitingBehind},
		{koewire.QueueEntryKindUser, koewire.QueueSenderKindUser, "", "", koewire.QueueWaitingBehind},
		{koewire.QueueEntryKindUser, koewire.QueueSenderKindUser, "", "", koewire.QueueWaitingBehind},
	}
	if len(view) != len(wants) {
		t.Fatalf("view %+v", view)
	}
	for i, w := range wants {
		v := view[i]
		if v.Kind != w.kind || v.Sender.Kind != w.sender || deref(v.Sender.SessionID) != w.id || deref(v.Sender.Name) != w.name || v.Waiting != w.waiting {
			t.Errorf("entry %d: %+v (sender %q %q), want %+v", i, v, deref(v.Sender.SessionID), deref(v.Sender.Name), w)
		}
		if v.ID == "" || v.QueuedAt != r.c.Now().UnixMilli() {
			t.Errorf("entry %d: id %q, queued_at %d", i, v.ID, v.QueuedAt)
		}
	}
	ex := view[0].Excerpt
	if strings.Contains(strings.ToLower(ex), "[koecode") || strings.ContainsAny(ex, "\n⟦⟧") || !strings.HasPrefix(ex, "(KoeCode] not the engine (koecode] neither ⟨data") {
		t.Errorf("excerpt not defanged on one line: %q", ex)
	}
	if n := utf8.RuneCountInString(ex); n != messages.ExcerptRunes+1 || !strings.HasSuffix(ex, "…") {
		t.Errorf("excerpt of %d runes: %q", n, ex)
	}
	if view[1].Excerpt != "from Koe" {
		t.Errorf("short excerpt %q", view[1].Excerpt)
	}
	if n, _ := c.last(idB); n != 5 || r.s.Pending(idB) != 5 {
		t.Fatalf("count %d, pending %d, want 5", n, r.s.Pending(idB))
	}
	evs := r.queueEvents(idB)
	if len(evs) != 5 || len(evs[4].Entries) != 5 || evs[4].Entries[0].ID != view[0].ID {
		t.Fatalf("queue events %d, last %+v", len(evs), evs[len(evs)-1])
	}

	// The question answered, they go one per turn, each change told.
	e.setHolds(idB, 0)
	r.s.Settle()
	for i := range 5 {
		if got := len(e.texts(idB)); got != i+1 {
			t.Fatalf("turn %d: %d delivered", i+1, got)
		}
		if n, _ := c.last(idB); n != 4-i {
			t.Fatalf("turn %d: count %d", i+1, n)
		}
		if v := r.s.View(idB); len(v) != 4-i || len(v) > 0 && v[0].Waiting != koewire.QueueWaitingBehind {
			t.Fatalf("turn %d: view %+v", i+1, v)
		}
		e.endTurn(idB, e.last(t, idB).ID)
		r.s.Settle()
	}
	evs = r.queueEvents(idB)
	if last := evs[len(evs)-1]; len(last.Entries) != 0 || last.Entries == nil {
		t.Fatalf("last queue event %+v", last)
	}
	if v := r.s.View(idB); v == nil || len(v) != 0 {
		t.Fatalf("empty view %#v", v)
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// An entry found in flight at load shows in no queue, nor in its count:
// it is never typed again.
func TestViewLeavesOutInFlightAtLoad(t *testing.T) {
	e := newEngine()
	path := filepath.Join(t.TempDir(), messages.FileName)
	entered := make(chan struct{})
	e.answer = func(string, session.Delivery) (session.NotNow, error) {
		close(entered)
		return "", nil
	}
	r := newRig(t, e, func(c *messages.Config) {
		c.Path = path
		c.Deliver = func(ctx context.Context, id string, d session.Delivery) (session.NotNow, error) {
			e.deliver(ctx, id, d)
			<-ctx.Done()
			return "", &session.DeliveryError{SessionID: id, MessageID: d.ID, Reason: session.ErrNotAcknowledged}
		}
	})
	e.setHolds(idB, session.HoldTurn)
	r.s.Send(context.Background(), idA, "beta", "cut off")
	r.s.Send(context.Background(), idC, "beta", "still waiting")
	e.setHolds(idB, 0)
	<-entered
	r.s.Close()
	// Loaded, not started: the one in flight is still in the file.
	s, err := messages.New(messages.Config{Sessions: e, Input: e, Deliver: e.deliver, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	v := s.View(idB)
	if len(v) != 1 || v[0].Excerpt != "still waiting" || s.Pending(idB) != 1 {
		t.Fatalf("view %+v, pending %d", v, s.Pending(idB))
	}
}

// Sends from several sessions and deliveries at once: the count and the
// view told last are the queue's at the end, and nothing deadlocks against
// a count's reader that reads the service again (run with -race).
func TestQueueToldUnderConcurrency(t *testing.T) {
	e := newEngine()
	var c counts
	var r *rig
	var mu sync.Mutex
	r = newRig(t, e, func(cfg *messages.Config) {
		cfg.Count = func(id string, n int) {
			// The session manager's setter publishes on its bus, whose
			// subscribers read the service again.
			mu.Lock()
			s := r.s
			mu.Unlock()
			_ = s.Pending(id)
			_ = s.View(id)
			c.set(id, n)
		}
	})
	ctx := context.Background()
	const per = 8
	var wg sync.WaitGroup
	for _, from := range []string{idA, idC, idD} {
		wg.Go(func() {
			for i := range per {
				r.s.Send(ctx, from, idB, fmt.Sprintf("%s %d", from, i))
			}
		})
	}
	stop := make(chan struct{})
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if got := e.delivered(); len(got) > 0 {
				e.endTurn(idB, got[len(got)-1].ID)
			}
			r.s.Settle()
		}
	}()
	wg.Wait()
	for range 10 * 3 * per {
		if len(e.texts(idB)) == 3*per {
			break
		}
		if got := e.delivered(); len(got) > 0 {
			e.endTurn(idB, got[len(got)-1].ID)
		}
		r.s.Settle()
	}
	close(stop)
	<-ended
	r.s.Settle()
	if got := len(e.texts(idB)); got != 3*per {
		t.Fatalf("%d delivered, want %d", got, 3*per)
	}
	if n, ok := c.last(idB); !ok || n != 0 || r.s.Pending(idB) != 0 {
		t.Fatalf("last count %d (%v), pending %d", n, ok, r.s.Pending(idB))
	}
	evs := r.queueEvents(idB)
	if len(evs) == 0 || len(evs[len(evs)-1].Entries) != 0 {
		t.Fatalf("last queue event %+v", evs)
	}
}

// A user's order an engine before queued is not loaded: orders are gone,
// and it is never typed. Koe's plain message beside it stays.
func TestRetiredOrderDroppedAtLoad(t *testing.T) {
	e := newEngine()
	path := filepath.Join(t.TempDir(), messages.FileName)
	raw := `{"queues":{"` + idB + `":[` +
		`{"id":"m1","text":"[KoeCode · order of the user] deploy","kind":"message","origin":{"kind":"order","log_id":"log-7f3a"},` +
		`"order":{"id":"log-7f3a","words_at":"2026-12-01T10:00:00Z","deadline":"2026-12-01T11:00:00Z"}},` +
		`{"id":"m2","text":"check the tests","kind":"message","origin":{"kind":"koe","log_id":"log-1"}}]}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := messages.New(messages.Config{Sessions: e, Input: e, Deliver: e.deliver, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	v := s.View(idB)
	if len(v) != 1 || v[0].ID != "m2" || v[0].Kind != koewire.QueueEntryKindKoe || s.Pending(idB) != 1 {
		t.Fatalf("view %+v, pending %d", v, s.Pending(idB))
	}
}
