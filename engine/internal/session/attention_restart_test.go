// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/alerts"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// restart shuts r's manager down and opens another on the same state
// directory, with Koe not running yet; it is the manager after the
// restart.
func (r *routeRig) restart(t *testing.T) *session.Manager {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	r.clock.set(r.clock.now().Add(time.Hour))
	return newStubManager(t, r.p, func(c *session.Config) {
		c.StateDir = r.dir
		c.Now = r.clock.now
	})
}

// sessionAlerts are the alerts of session id among the user's events of
// m's sessions (alerts.Events).
func sessionAlerts(m *session.Manager, id string) []koewire.Alert {
	var out []koewire.Alert
	for _, a := range alerts.Events(alerts.Inputs{Sessions: m.Sessions()}) {
		if a.SessionID != nil && *a.SessionID == id {
			out = append(out, a)
		}
	}
	return out
}

// savedRoute is the route saved in session id's record.
func savedRoute(t *testing.T, m *session.Manager, id string) session.SavedAttention {
	t.Helper()
	rec, ok := m.Store().Session(id)
	if !ok || rec.Attention == nil {
		t.Fatalf("no route saved for %s: %+v", id, rec.Attention)
	}
	return *rec.Attention
}

// An event routed to Koe and settled keeps its route through a restart of
// the engine: a question Koe escalated is saved settled and comes back to
// nobody as an alert of the session; a block (saved, so it shows again at
// once) Koe settled stays Koe's after the restart, with no alert, while
// one Koe never settled follows the rule again and is the user's, as Koe
// does not run yet.
func TestSettledAttentionSurvivesRestart(t *testing.T) {
	t.Run("question", func(t *testing.T) {
		r := newRouteRig(t, true)
		r.takes.Store(true)
		r.askQuestion(r.s, "q1", "Which?")
		key := session.QuestionKey(r.shown(t, r.s, "q1").RequestID)
		if !r.m.SettleAttention(r.s, key) {
			t.Fatal("not settled")
		}
		// The settled route reaches the record once no other writer holds
		// the registry (flushRoutes does not wait for one: that writer
		// writes it after its own), so the record is waited for.
		testutil.Eventually(t, "the route saved settled, Koe's", 5*time.Second, func() bool {
			got := savedRoute(t, r.m, r.s)
			return got.Key == key && got.Route == koewire.QuestionRouteKoe && got.Settled
		})
		if a := sessionAlerts(r.m, r.s); len(a) != 0 {
			t.Fatalf("alerts before the restart: %+v", a)
		}
		m2 := r.restart(t)
		if a := sessionAlerts(m2, r.s); len(a) != 0 {
			t.Fatalf("alerts after the restart: %+v", a)
		}
	})

	t.Run("block", func(t *testing.T) {
		for _, settle := range []bool{true, false} {
			r := newRouteRig(t, true)
			r.takes.Store(true)
			if err := r.m.SetBlock(r.s, session.Block{Reason: koewire.SessionBlockReasonCredentials}); err != nil {
				t.Fatal(err)
			}
			a, ok := r.m.AttentionRoute(r.s)
			if !ok || a.Kind != session.AttentionBlocked || a.Route != koewire.QuestionRouteKoe {
				t.Fatalf("the block's route %+v (%v), want Koe's", a, ok)
			}
			if settle && !r.m.SettleAttention(r.s, a.Key) {
				t.Fatal("not settled")
			}
			// The saved block shows at once, on the stopped session.
			m2 := r.restart(t)
			got, ok := m2.AttentionRoute(r.s)
			if !ok || got.Key != a.Key {
				t.Fatalf("settle %v: after the restart %+v (%v), want the event %s", settle, got, ok, a.Key)
			}
			alerted := len(sessionAlerts(m2, r.s)) > 0
			switch {
			case settle && (got.Route != koewire.QuestionRouteKoe || !got.Settled || alerted):
				t.Fatalf("settled: after the restart %+v, alerted %v; want Koe's, settled, no alert", got, alerted)
			case !settle && (got.Route != koewire.QuestionRouteUser || savedRoute(t, m2, r.s).Reason != session.RouteKoeStopped || !alerted):
				t.Fatalf("not settled: after the restart %+v, alerted %v; want the user's for Koe stopped, with its alert", got, alerted)
			}
		}
	})
}

// A route is written to the registry after the session table's lock is
// released: while the registry's file is held (a slow disk), the change of
// route waits, but nothing that reads or changes a session waits with it,
// and the route reaches the record once the file is free.
func TestRouteSaveOutsideTheTableLock(t *testing.T) {
	r := newRouteRig(t, true)
	r.takes.Store(true)
	if err := r.m.SetBlock(r.s, session.Block{Reason: koewire.SessionBlockReasonCredentials}); err != nil {
		t.Fatal(err)
	}
	a, ok := r.m.AttentionRoute(r.s)
	if !ok || a.Route != koewire.QuestionRouteKoe {
		t.Fatalf("the block's route %+v (%v), want Koe's", a, ok)
	}

	held, release := make(chan struct{}), make(chan struct{})
	go func() {
		_, _ = r.m.Store().UpdateSession(r.s, func(*session.Record) bool {
			close(held)
			<-release
			return false
		})
	}()
	<-held
	settled := make(chan bool)
	go func() { settled <- r.m.SettleAttention(r.s, a.Key) }()

	read := make(chan struct{})
	go func() {
		// Settled in the table before the write waits on the file.
		for {
			if got, _ := r.m.AttentionRoute(r.s); got.Settled {
				break
			}
			time.Sleep(time.Millisecond)
		}
		r.m.Session(r.s)
		r.m.SetQueuedMessages(r.s, 1)
		close(read)
	}()
	select {
	case <-read:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("the session table waited for the registry's file")
	}
	close(release)
	if !<-settled {
		t.Fatal("not settled")
	}
	if got := savedRoute(t, r.m, r.s); got.Key != a.Key || !got.Settled {
		t.Fatalf("saved %+v, want %s settled", got, a.Key)
	}
}
