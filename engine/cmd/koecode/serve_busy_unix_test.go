// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package main

// What holds an update waiting for the engine to be idle,
// against `koecode serve` running fakeclaude: only real work, named in
// engine.update_status and in the log, and the wait ends on the change
// that frees it, never on a clock.

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// Log lines of a wait for the engine to be idle.
const (
	waitBeginsLine  = "update: waiting for the engine to be idle"
	waitChangedLine = "update: still waiting; what keeps the engine busy changed"
)

// frozenClock is an applier clock that never moves: a wait that ends does
// so on a change signal.
func frozenClock(u *updateHooks) {
	at := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	u.now = func() time.Time { return at }
	// No periodic check pokes the applier either.
	u.checkDelay, u.checkInterval = time.Hour, time.Hour
}

// openAtDialog opens a session of r without prompt and waits until it
// shows activity.
func openAtDialog(t *testing.T, r *serveRun, activity koewire.SessionActivity) string {
	t.Helper()
	ctx := testutil.Context(t, 30*time.Second)
	c, err := client.Dial(ctx, client.Options{Socket: r.sock, AppVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	proj, err := c.CreateProject(ctx, "Proyecto", r.cwd)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.CreateSession(ctx, koewire.SessionCreateParams{ProjectID: proj.ID}, false)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the session at "+string(activity), 10*time.Second, func() bool {
		got, ok := r.engine.mgr.Session(s.ID)
		return ok && got.Activity == activity
	})
	return s.ID
}

// TestServeUpdateNotHeldByDialogs: under a service manager, a session left
// at its agent's folder-trust prompt, or at another dialog of its agent,
// waits for the user, maybe for days: it does not hold an update found by the
// periodic check, which the engine applies on its own. The busy rule must not
// count every activity but idle, or such a session holds every update
// forever.
func TestServeUpdateNotHeldByDialogs(t *testing.T) {
	trust := script.Script{
		// The CLI asks to trust the folder before the conversation starts:
		// no SessionStart yet.
		Start: []script.Step{script.Print("\x1b[2J\x1b[H Accessing workspace:\r\n\r\n /tmp/proyecto\r\n\r\n" +
			" Is this a project you created or one you trust?\r\n\r\n \x1b[36m❯ 1. Yes, I trust this folder\x1b[39m\r\n   2. No, exit\r\n\r\n" +
			" \x1b[2mEnter to confirm · Esc to cancel\x1b[22m\r\n")},
		Steps: []script.Step{{AwaitKey: true}},
	}
	dialog := script.Script{
		Steps: []script.Step{
			script.Print("\r\n\x1b[1mTry the new fullscreen renderer?\x1b[22m\r\n\x1b[36m❯ 1. Yes\x1b[39m\r\n  2. Not now\r\n\r\n" +
				"\x1b[2mEnter to confirm · Esc to cancel\x1b[22m\r\n\x1b[3A"),
			{AwaitKey: true},
		},
	}
	for _, c := range []struct {
		name     string
		sc       script.Script
		activity koewire.SessionActivity
	}{
		{"folder trust", trust, koewire.SessionActivityWaitingFolderTrust},
		{"another dialog", dialog, koewire.SessionActivityWaitingDialog},
	} {
		t.Run(c.name, func(t *testing.T) {
			site := newUpdateSite(t)
			r, exe := startUpdateEngine(t, site, c.sc, "0.4.0", true)
			openAtDialog(t, r, c.activity)
			site.publish("stable", "0.5.0")
			if code := r.waitExit(t, 20*time.Second); code != exitRestart {
				t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
			}
			if !isBinary(t, exe, "0.5.0") {
				t.Fatal("0.5.0 not installed")
			}
		})
	}
}

// TestServeUpdateWaitsOnTheBusyChange: an update asked while one session
// works is applied on the change of the busy rule that the end of its turn
// raises: the applier has no ticker, the periodic checks are an hour away
// and its clock never moves.
func TestServeUpdateWaitsOnTheBusyChange(t *testing.T) {
	pipe, held := heldTurn(t)
	site := newUpdateSite(t)
	r, exe := startUpdateEngine(t, site, script.Script{Turns: [][]script.Step{append(held, script.Stop())}}, "0.4.0", true, frozenClock)
	c := r.dialLocal(t, "en")
	session := startTurn(t, r)
	site.publish("stable", "0.5.0")
	if res, rerr := applyUpdate(t, c, false); rerr != nil || res.Outcome != koewire.EngineUpdateOutcomeScheduled {
		t.Fatalf("update_apply: %+v %+v", res, rerr)
	}
	waitStatus(t, c, "waiting for the turn", func(st koewire.EngineUpdateStatusResult) bool {
		return st.WaitingIdle != nil && st.Holders != nil && slices.Equal(st.Holders.TurnSessions, []string{session})
	})
	if !isBinary(t, exe, "0.4.0") {
		t.Fatal("applied with the turn running")
	}
	letGo(t, pipe)
	if code := r.waitExit(t, 20*time.Second); code != exitRestart {
		t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
	}
	if !isBinary(t, exe, "0.5.0") {
		t.Fatal("0.5.0 not installed")
	}
}

// TestServeUpdateHolders: an update waiting because session S works and
// plan P runs names them in engine.update_status, absent
// when nothing waits; the log names the holders when the wait begins and
// on each change, and only then.
func TestServeUpdateHolders(t *testing.T) {
	pipe, held := heldTurn(t)
	site := newUpdateSite(t)
	r, exe := startUpdateEngine(t, site, script.Script{Turns: [][]script.Step{append(held, script.Stop())}}, "0.4.0", true, frozenClock)
	c := r.dialLocal(t, "en")
	if st := updateStatus(t, c); st.WaitingIdle != nil || st.Holders != nil {
		t.Fatalf("status with nothing waiting: %+v", st)
	}
	session := startTurn(t, r)
	s, _ := r.engine.mgr.Session(session)
	store := r.engine.planSvc.Store()
	plan, err := store.Create(*s.ProjectID, func(rec *plans.Record) error { rec.Plan.Title = "Plan"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	setStatus := func(status koewire.PlanStatus) {
		t.Helper()
		if _, err := store.Update(plan.Plan.ID, func(rec *plans.Record) error { rec.Plan.Status = status; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	setStatus(koewire.PlanStatusRunning)

	site.publish("stable", "0.5.0")
	if res, rerr := applyUpdate(t, c, false); rerr != nil || res.Outcome != koewire.EngineUpdateOutcomeScheduled {
		t.Fatalf("update_apply: %+v %+v", res, rerr)
	}
	st := waitStatus(t, c, "S and P holding the update", func(st koewire.EngineUpdateStatusResult) bool {
		return st.WaitingIdle != nil && st.Holders != nil
	})
	if h := st.Holders; !slices.Equal(h.TurnSessions, []string{session}) || !slices.Equal(h.RunningPlans, []string{plan.Plan.ID}) ||
		h.RequestSessions != nil || h.PlanAgents != nil {
		t.Fatalf("holders: %+v", h)
	}
	lines := func(msg string) []string {
		log, err := os.ReadFile(r.engine.logPath)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, l := range strings.Split(string(log), "\n") {
			if strings.Contains(l, msg) {
				out = append(out, l)
			}
		}
		return out
	}
	if l := lines(waitBeginsLine); len(l) != 1 || !strings.Contains(l[0], session) || !strings.Contains(l[0], plan.Plan.ID) {
		t.Fatalf("the wait's first line: %q", l)
	}
	if l := lines(waitChangedLine); len(l) != 0 {
		t.Fatalf("changes logged before any: %q", l)
	}

	// S's turn ends while P still runs: one line, naming P alone.
	letGo(t, pipe)
	st = waitStatus(t, c, "P alone holding the update", func(st koewire.EngineUpdateStatusResult) bool {
		return st.Holders != nil && st.Holders.TurnSessions == nil
	})
	if h := st.Holders; st.WaitingIdle == nil || !slices.Equal(h.RunningPlans, []string{plan.Plan.ID}) || h.RequestSessions != nil {
		t.Fatalf("status after S's turn: %+v %+v", st, h)
	}
	testutil.Eventually(t, "the change logged", 5*time.Second, func() bool { return len(lines(waitChangedLine)) == 1 })
	if l := lines(waitChangedLine)[0]; strings.Contains(l, session) || !strings.Contains(l, plan.Plan.ID) {
		t.Fatalf("the change's line: %q", l)
	}
	// Looking again with the same holders logs nothing more.
	for range 3 {
		r.engine.apply.step(context.Background())
	}
	if n, m := len(lines(waitBeginsLine)), len(lines(waitChangedLine)); n != 1 || m != 1 {
		t.Fatalf("%d first lines and %d changes after looking again with the same holders", n, m)
	}

	// P ends: nothing holds the update any more, and the engine applies it.
	setStatus(koewire.PlanStatusCompleted)
	if code := r.waitExit(t, 20*time.Second); code != exitRestart {
		t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
	}
	if !isBinary(t, exe, "0.5.0") {
		t.Fatal("0.5.0 not installed")
	}
}
