// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

var (
	fpKoe   = koewire.SessionKoeFootprintKoe
	fpTaken = koewire.SessionKoeFootprintTakenByUser
)

// footprintOf is the session's footprint as its Session publishes it:
// "" when it has none.
func footprintOf(t *testing.T, m *session.Manager, id string) string {
	t.Helper()
	s, ok := m.Session(id)
	if !ok {
		t.Fatalf("no session %s", id)
	}
	if s.KoeFootprint == nil {
		if s.KoeFootprintAt != nil {
			t.Fatalf("koe_footprint_at %d without koe_footprint", *s.KoeFootprintAt)
		}
		return ""
	}
	if s.KoeFootprintAt == nil {
		t.Fatalf("koe_footprint %s without koe_footprint_at", *s.KoeFootprint)
	}
	return string(*s.KoeFootprint)
}

// waitFootprint waits until the session publishes footprint want.
func waitFootprint(t *testing.T, m *session.Manager, id, want string) {
	t.Helper()
	testutil.Eventually(t, "footprint "+want, 10*time.Second, func() bool {
		s, ok := m.Session(id)
		got := ""
		if ok && s.KoeFootprint != nil {
			got = string(*s.KoeFootprint)
		}
		return got == want
	})
	footprintOf(t, m, id)
}

// setFootprint puts f on the session or fails the test.
func setFootprint(t *testing.T, m *session.Manager, id string, f *koewire.SessionKoeFootprint, cause session.FootprintCause) {
	t.Helper()
	if _, err := m.SetKoeFootprint(id, f, cause); err != nil {
		t.Fatal(err)
	}
}

// For the footprint, a prompt of a device or a local one is the user
// writing, and a turn opened by one with nothing else in it is the user's;
// what gives authority (ByUser) stays the device's alone.
func TestFootprintUserOrigin(t *testing.T) {
	phone := provenance.Device("iphone-1", "iPhone")
	local := provenance.Local("conn-1", "desktop")
	for _, c := range []struct {
		o        provenance.Origin
		mixed    bool
		writes   bool
		byUserFP bool
		byUser   bool
	}{
		{phone, false, true, true, true},
		{phone, true, true, false, false},
		{local, false, true, true, false},
		{local, true, true, false, false},
		{provenance.Koe("l"), false, false, false, false},
		{provenance.Session("s", "API"), false, false, false, false},
		{provenance.Digest(), false, false, false, false},
		{provenance.Plan("p"), false, false, false, false},
		{provenance.Origin{}, false, false, false, false},
	} {
		if got := session.FootprintUserOrigin(c.o); got != c.writes {
			t.Errorf("FootprintUserOrigin(%+v) = %v", c.o, got)
		}
		op := session.TurnOpening{Origin: c.o, Mixed: c.mixed}
		if got := op.ByUserForFootprint(); got != c.byUserFP {
			t.Errorf("%+v.ByUserForFootprint() = %v", op, got)
		}
		if got := op.ByUser(); got != c.byUser {
			t.Errorf("%+v.ByUser() = %v", op, got)
		}
	}
}

// Koe never carries a footprint, a stopped session neither, and an id
// that is not a session of the engine is not found; clearing a stopped
// session's footprint is allowed.
func TestFootprintRefusals(t *testing.T) {
	p := newStubProvider()
	m := newStubManager(t, p, nil)
	ctx := context.Background()
	koe, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Orchestrator: true})
	if err != nil {
		t.Fatal(err)
	}
	stopped, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id   string
		want error
	}{
		{koe.ID(), session.ErrFootprintKoe},
		{stopped.ID(), session.ErrFootprintStopped},
		{"00000000-0000-4000-8000-000000000000", session.ErrNotFound},
	} {
		for _, f := range []koewire.SessionKoeFootprint{fpKoe, fpTaken} {
			if changed, err := m.SetKoeFootprint(c.id, &f, session.FootprintKoeSupervised); !errors.Is(err, c.want) || changed {
				t.Errorf("SetKoeFootprint(%s, %s) = %v, %v; want %v", c.id, f, changed, err, c.want)
			}
		}
	}
	if changed, err := m.SetKoeFootprint(stopped.ID(), nil, session.FootprintKoeReleased); err != nil || changed {
		t.Fatalf("clearing a stopped session = %v, %v", changed, err)
	}
	if footprintOf(t, m, koe.ID()) != "" || footprintOf(t, m, stopped.ID()) != "" {
		t.Fatal("a refused footprint was set")
	}
}

// A prompt of the user's (a device's or a local one) takes a session with
// Koe's footprint from Koe; what Koe, another session, a plan or the
// engine sends, Esc and a prompt to a session without footprint do not.
// The change goes out in a session.patch and into the saved record with
// its cause.
func TestFootprintTakenByTheUsersPrompt(t *testing.T) {
	ctx := context.Background()
	for _, origin := range []provenance.Origin{provenance.Device("iphone-1", "iPhone"), provenance.Local("conn-1", "desktop")} {
		t.Run(string(origin.Kind), func(t *testing.T) {
			f := newAwaitingFixture(t, false)
			n := 0
			send := func(text string, o provenance.Origin, injected bool) {
				t.Helper()
				n++
				if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: text, Origin: o, MessageID: "m" + string(rune('a'+n))}); err != nil {
					t.Fatal(err)
				}
				f.accept(text, injected)
				f.waitOpening(t, text, func(op session.TurnOpening) bool { return op.Origin.Kind == o.Kind })
				f.finish(t)
			}

			// Without footprint, the user's prompt changes nothing.
			send("hola", origin, false)
			if got := footprintOf(t, f.m, f.id); got != "" {
				t.Fatalf("footprint %q after a prompt without one", got)
			}

			setFootprint(t, f.m, f.id, &fpKoe, session.FootprintKoeWrote)
			waitFootprint(t, f.m, f.id, string(fpKoe))
			send("[KoeCode · Koe] revisa los tests", provenance.Koe("koe-1"), true)
			send("[KoeCode · sesión API] listo", provenance.Session("s2", "API"), true)
			send("[KoeCode · plan] tarea", provenance.Plan("p"), true)
			send("[KoeCode] Wake digest", provenance.Digest(), true)
			if err := f.m.Cancel(ctx, f.id); err != nil && !errors.Is(err, session.ErrNotRunning) {
				t.Fatal(err)
			}
			// A peer message within a turn is not a prompt of the user's.
			f.emit(provider.Event{Kind: provider.EvPeerMessage, Text: "listo", PeerKind: koewire.ChatPeerKindSession, Source: "API"})
			if got := footprintOf(t, f.m, f.id); got != string(fpKoe) {
				t.Fatalf("footprint %q after messages that are not the user's", got)
			}

			send("déjalo, sigo yo", origin, false)
			waitFootprint(t, f.m, f.id, string(fpTaken))
			rec, _ := f.m.Store().Session(f.id)
			if rec.KoeFootprintCause != session.FootprintUserWrote || rec.Session.KoeFootprint == nil || *rec.Session.KoeFootprint != fpTaken {
				t.Fatalf("saved %v, cause %q", rec.Session.KoeFootprint, rec.KoeFootprintCause)
			}
			if *rec.Session.KoeFootprintAt != f.clock.now().UnixMilli() {
				t.Fatalf("koe_footprint_at %d, want %d", *rec.Session.KoeFootprintAt, f.clock.now().UnixMilli())
			}

			// Taken stays taken: another prompt of the user's changes nothing.
			send("y otra cosa", origin, false)
			if got := footprintOf(t, f.m, f.id); got != string(fpTaken) {
				t.Fatalf("footprint %q after a second prompt", got)
			}
		})
	}
}

// A session that stops being open loses Koe's footprint and the user's
// mark of having taken it: the user closing it and its agent ending alike.
// The session's record keeps no cause then.
func TestFootprintGoesWhenTheSessionCloses(t *testing.T) {
	p := newStubProvider()
	m := newStubManager(t, p, nil)
	ctx := context.Background()
	closed, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ended, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	setFootprint(t, m, closed.ID(), &fpKoe, session.FootprintKoeCreated)
	setFootprint(t, m, ended.ID(), &fpTaken, session.FootprintUserTook)
	if err := m.Close(ctx, closed.ID()); err != nil {
		t.Fatal(err)
	}
	p.session(ended.ID()).end()
	within(t, 5*time.Second, "the agent's end", func() { _ = m.Wait(ctx, ended.ID()) })
	for _, id := range []string{closed.ID(), ended.ID()} {
		waitFootprint(t, m, id, "")
		rec, _ := m.Store().Session(id)
		if rec.Session.KoeFootprint != nil || rec.Session.KoeFootprintAt != nil || rec.KoeFootprintCause != "" {
			t.Fatalf("saved footprint %+v after the session closed", rec)
		}
	}

	// Started again, it has none until a rule puts one.
	if err := m.Resume(ctx, closed.ID()); err != nil {
		t.Fatal(err)
	}
	if got := footprintOf(t, m, closed.ID()); got != "" {
		t.Fatalf("footprint %q after starting again", got)
	}
	setFootprint(t, m, closed.ID(), &fpKoe, session.FootprintKoeOpened)
	waitFootprint(t, m, closed.ID(), string(fpKoe))
}

// The footprint is saved: a stop of the engine with the sessions open
// keeps every session's state, which the next start publishes as it was,
// also once it reopens them. Nothing expires it.
func TestFootprintSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	onDir := func(c *session.Config) { c.StateDir = dir }
	p := newStubProvider()
	m := newStubManager(t, p, onDir)
	ctx := context.Background()
	names := map[string]*koewire.SessionKoeFootprint{"con huella": &fpKoe, "cogida": &fpTaken, "sin huella": nil}
	byName := map[string]string{}
	for name, f := range names {
		rec, err := m.Create(ctx, session.CreateRequest{Name: name, Cwd: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		byName[name] = rec.ID()
		if f != nil {
			setFootprint(t, m, rec.ID(), f, session.FootprintUserGave)
		}
	}
	snapshot := func(m *session.Manager) map[string]string {
		out := map[string]string{}
		for name, id := range byName {
			out[name] = footprintOf(t, m, id)
			s, _ := m.Session(id)
			if s.KoeFootprintAt != nil {
				out[name] += "@" + time.UnixMilli(*s.KoeFootprintAt).UTC().Format(time.RFC3339Nano)
			}
		}
		return out
	}
	before := snapshot(m)
	if before["con huella"] == "" || before["cogida"] == "" || before["sin huella"] != "" {
		t.Fatalf("before the stop %v", before)
	}
	if err := m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}

	drainOpened(p)
	m2 := newStubManager(t, p, onDir)
	if after := snapshot(m2); !maps.Equal(after, before) {
		t.Fatalf("after the restart %v, want %v", after, before)
	}
	m2.ReopenSessions(ctx, time.Millisecond)
	if after := snapshot(m2); !maps.Equal(after, before) {
		t.Fatalf("after reopening %v, want %v", after, before)
	}
}
