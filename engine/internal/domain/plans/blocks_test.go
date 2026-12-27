// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// The block of a session by its plans: one rule, worked out on every
// signal. Every need of a plan ends in exactly one place: resolved, in an
// escalation of Koe's about the plan, or in the block of the session that
// answers for it (the user's plans: the alerts' source, never a session).

// blockFixture is the route fixture with the blocks' hooks recorded.
type blockFixture struct {
	*routeFixture
	mu        sync.Mutex
	told      map[string][]string
	since     map[string]int64
	calls     int
	stopped   map[string]bool
	escalated map[string]bool
	queued    map[string]bool // session/plan held in the queue
	koe       string          // Koe's session, "" for none
	ever      map[string]bool // sessions SetPlanNeeds was ever told are blocked
	slowKoe   time.Duration   // how long KoeSession takes (a slow recompute)
}

func newBlockFixture(t *testing.T) *blockFixture {
	t.Helper()
	f := &blockFixture{told: map[string][]string{}, since: map[string]int64{}, stopped: map[string]bool{},
		escalated: map[string]bool{}, queued: map[string]bool{}, koe: "koe", ever: map[string]bool{}}
	f.routeFixture = &routeFixture{
		ownerFixture: &ownerFixture{svcFixture: newService(t), sessions: map[string]string{"web": projA, "api": projA, "koe": projA}},
		box:          newInbox(),
		now:          time.UnixMilli(1_800_000_000_000),
	}
	f.start(t)
	return f
}

// start (re)makes the notices and the run service on the fixture's store,
// as a restart of the engine does.
func (f *blockFixture) start(t *testing.T) {
	t.Helper()
	var runs *plans.RunService
	f.notices = plans.NewNotices(plans.NoticesConfig{Queue: f.box.queue, Withdraw: f.box.withdraw, Coalesce: time.Hour, Now: f.clock,
		Changed: func() {
			if runs != nil {
				runs.RecomputeNeeds()
			}
		}})
	var err error
	runs, err = plans.NewRunService(plans.RunConfig{
		Service: f.svc, Settings: plans.Settings{WorktreeRoot: t.TempDir()}, Now: f.clock,
		Notices:        f.notices,
		IsOrchestrator: func(id string) bool { return id == "koe" },
		KoeSession: func() string {
			f.mu.Lock()
			koe, slow := f.koe, f.slowKoe
			f.mu.Unlock()
			time.Sleep(slow)
			return koe
		},
		SessionProject: func(id string) (string, bool) { p, ok := f.sessions[id]; return p, ok },
		SetPlanNeeds: func(id string, planIDs []string, since int64) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.calls++
			f.told[id], f.since[id] = planIDs, since
			if len(planIDs) != 0 {
				f.ever[id] = true
			}
		},
		Available: func(id string) bool { f.mu.Lock(); defer f.mu.Unlock(); return !f.stopped[id] },
		QueueHolds: func(id, planID string) bool {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.queued[id+"/"+planID]
		},
		Escalated: func(planID string) bool { f.mu.Lock(); defer f.mu.Unlock(); return f.escalated[planID] },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.runs = runs
	f.runs.StartNeeds()
}

func (f *blockFixture) set(m map[string]bool, k string, v bool) {
	f.mu.Lock()
	m[k] = v
	f.mu.Unlock()
}

// blockedBy are the plans that block session id now.
func (f *blockFixture) blockedBy(id string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.told[id])
}

// stopTheStep saves the plan's step stopped by its agent's question, as
// its finish_step leaves it, and returns the owner's event.
func (f *blockFixture) stopTheStep(t *testing.T, rec plans.Record) plans.RunEvent {
	t.Helper()
	saved, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error {
		stopStep(r, f.clock().UnixMilli())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return stoppedEvent(saved)
}

// resolve answers the stopped step (skips it).
func (f *blockFixture) resolve(t *testing.T, planID string) {
	t.Helper()
	if _, err := f.s.Update(planID, func(r *plans.Record) error {
		skipStep(r, f.clock().UnixMilli())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.runs.RecomputeNeeds()
}

// deliver hands the session's digests to it and reports them delivered,
// and returns their message ids (the turn that takes them).
func (f *blockFixture) deliver(t *testing.T) []string {
	t.Helper()
	f.notices.Flush()
	var mids []string
	for _, d := range f.box.take() {
		mids = append(mids, d.id)
		f.box.report(t, f.notices, true)
	}
	return mids
}

// TestBlockRule is the rule alone: Koe with an escalation about the plan
// is never blocked; otherwise a session is when it is not available or
// nothing of the plan waits for it.
func TestBlockRule(t *testing.T) {
	for _, koe := range []bool{false, true} {
		for _, avail := range []bool{false, true} {
			for _, waiting := range []bool{false, true} {
				for _, esc := range []bool{false, true} {
					want := !(koe && esc) && (!avail || !waiting)
					if got := plans.Blocked(koe, avail, waiting, esc); got != want {
						t.Errorf("koe %v available %v waiting %v escalated %v: %v, want %v", koe, avail, waiting, esc, got, want)
					}
				}
			}
		}
	}
}

// TestBlockTable: owner kind × how the opportunity ends (turn ended,
// stopped or crashed, Koe paused) × resolved or not × an escalation about
// the plan (Koe only). Each need ends in exactly one place.
func TestBlockTable(t *testing.T) {
	type ending string
	const (
		turnEnded ending = "turn ended"
		stopped   ending = "stopped"
		dropped   ending = "message dropped"
	)
	for _, owner := range []plans.PlanOwner{plans.SessionOwner("web"), plans.KoeOwner, plans.UserOwner} {
		for _, end := range []ending{turnEnded, stopped, dropped} {
			for _, resolved := range []bool{false, true} {
				for _, esc := range []bool{false, true} {
					if esc && owner != plans.KoeOwner {
						continue
					}
					name := fmt.Sprintf("%s/%s/resolved=%v/escalated=%v", owner, end, resolved, esc)
					t.Run(name, func(t *testing.T) {
						f := newBlockFixture(t)
						rec := f.owned(t, owner)
						sid := map[koewire.PlanOwnerKind]string{koewire.PlanOwnerKindSession: "web", koewire.PlanOwnerKindKoe: "koe"}[owner.Kind]
						f.runs.DeliverEvent(f.stopTheStep(t, rec))
						if owner.Kind == koewire.PlanOwnerKindUser {
							// No session gets anything, none is blocked.
							f.notices.Flush()
							if sent := f.box.take(); len(sent) != 0 || len(f.blockedBy("web"))+len(f.blockedBy("koe")) != 0 {
								t.Fatalf("a plan of the user's: sent %+v, blocks %v %v", sent, f.blockedBy("web"), f.blockedBy("koe"))
							}
							return
						}
						// While the message waits or its turn runs: no block.
						if got := f.blockedBy(sid); len(got) != 0 {
							t.Fatalf("blocked %v while the message waits", got)
						}
						if esc {
							f.set(f.escalated, rec.Plan.ID, true)
						}
						if resolved {
							f.resolve(t, rec.Plan.ID)
						}
						switch end {
						case turnEnded:
							mids := f.deliver(t)
							if got := f.blockedBy(sid); len(got) != 0 {
								t.Fatalf("blocked %v in the turn that took the message", got)
							}
							f.notices.TurnEnded(sid, mids)
						case stopped:
							f.set(f.stopped, sid, true)
							f.runs.RecomputeNeeds()
						case dropped:
							f.notices.Flush()
							f.box.take()
							f.box.report(t, f.notices, false)
						}
						got := f.blockedBy(sid)
						wantBlocked := !resolved && !esc
						if wantBlocked != (len(got) == 1 && got[0] == rec.Plan.ID) {
							t.Fatalf("blocked by %v, want blocked %v", got, wantBlocked)
						}
						if wantBlocked {
							f.mu.Lock()
							since := f.since[sid]
							f.mu.Unlock()
							if since != f.clock().UnixMilli()+1 {
								t.Fatalf("since %d, want when the step stopped", since)
							}
							// Resolved later: the block goes in the same handling.
							f.resolve(t, rec.Plan.ID)
							if got := f.blockedBy(sid); len(got) != 0 {
								t.Fatalf("still blocked by %v once resolved", got)
							}
						}
					})
				}
			}
		}
	}
}

// A turn that ends at once may end before the queue reports its message
// delivered: the session is blocked when the turn ends, and the late report
// opens no opportunity that no turn would close.
func TestBlockTurnEndsBeforeReport(t *testing.T) {
	f := newBlockFixture(t)
	rec := f.owned(t, plans.SessionOwner("web"))
	f.runs.DeliverEvent(f.stopTheStep(t, rec))
	f.notices.Flush()
	var mids []string
	for _, d := range f.box.take() {
		mids = append(mids, d.id)
	}
	if len(mids) != 1 {
		t.Fatalf("handed %v", mids)
	}
	if got := f.blockedBy("web"); len(got) != 0 {
		t.Fatalf("blocked %v while the message is in the queue", got)
	}
	f.notices.TurnEnded("web", mids)
	if got := f.blockedBy("web"); !slices.Equal(got, []string{rec.Plan.ID}) {
		t.Fatalf("the turn ended: blocked by %v", got)
	}
	f.box.report(t, f.notices, true)
	if got := f.blockedBy("web"); !slices.Equal(got, []string{rec.Plan.ID}) {
		t.Fatalf("after the late report: blocked by %v", got)
	}
	if f.notices.Waiting("web", rec.Plan.ID) {
		t.Fatal("the late report opened an opportunity")
	}
}

// A session stopped (or crashed) when its plan needs something is blocked
// at once; Koe paused (not available) the same.
func TestBlockAtOnceWhenUnavailable(t *testing.T) {
	for _, sid := range []string{"web", "koe"} {
		f := newBlockFixture(t)
		owner := plans.SessionOwner("web")
		if sid == "koe" {
			owner = plans.KoeOwner
		}
		rec := f.owned(t, owner)
		f.set(f.stopped, sid, true)
		f.runs.DeliverEvent(f.stopTheStep(t, rec))
		if got := f.blockedBy(sid); !slices.Equal(got, []string{rec.Plan.ID}) {
			t.Fatalf("%s unavailable: blocked by %v, want the plan at once", sid, got)
		}
		// Back (resumed, started again), its message waits: no block.
		f.set(f.stopped, sid, false)
		f.runs.RecomputeNeeds()
		if got := f.blockedBy(sid); len(got) != 0 {
			t.Fatalf("%s available with its message waiting: blocked by %v", sid, got)
		}
	}
}

// After a restart nothing remembered decides: the owner is blocked unless
// a message of the plan waits in its queue, with the same since, and the
// unchanged block is not told again.
func TestBlockAfterRestart(t *testing.T) {
	f := newBlockFixture(t)
	rec := f.owned(t, plans.SessionOwner("web"))
	f.runs.DeliverEvent(f.stopTheStep(t, rec))
	f.notices.TurnEnded("web", f.deliver(t))
	f.mu.Lock()
	before := f.since["web"]
	f.mu.Unlock()
	if got := f.blockedBy("web"); len(got) != 1 {
		t.Fatalf("before the restart: %v", got)
	}

	// Restart with a message of the plan queued: no block.
	f.set(f.queued, "web/"+rec.Plan.ID, true)
	f.told = map[string][]string{}
	f.start(t)
	if got := f.blockedBy("web"); len(got) != 0 {
		t.Fatalf("a message of the plan waits in the queue: blocked by %v", got)
	}
	// Restart with none: blocked, since the same as before.
	f.set(f.queued, "web/"+rec.Plan.ID, false)
	f.start(t)
	f.mu.Lock()
	since, calls := f.since["web"], f.calls
	f.mu.Unlock()
	if got := f.blockedBy("web"); len(got) != 1 || since != before {
		t.Fatalf("nothing queued: blocked by %v since %d, want since %d", got, since, before)
	}
	f.runs.RecomputeNeeds()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls != calls {
		t.Fatal("an unchanged block was told again")
	}
}

// When Koe's escalation about its plan closes with the plan still needing
// something, Koe is told again what it needs, and has its opportunity.
func TestBlockEscalationClosedTellsKoe(t *testing.T) {
	f := newBlockFixture(t)
	rec := f.owned(t, plans.KoeOwner)
	f.runs.DeliverEvent(f.stopTheStep(t, rec))
	f.set(f.escalated, rec.Plan.ID, true)
	f.notices.TurnEnded("koe", f.deliver(t))
	if got := f.blockedBy("koe"); len(got) != 0 {
		t.Fatalf("escalated: blocked by %v", got)
	}
	f.set(f.escalated, rec.Plan.ID, false)
	f.runs.RecomputeNeeds()
	if got := f.blockedBy("koe"); len(got) != 0 {
		t.Fatalf("the escalation closed: blocked by %v, want Koe told again", got)
	}
	f.notices.Flush()
	sent := f.box.take()
	if len(sent) != 1 || sent[0].session != "koe" || !strings.Contains(sent[0].digest.Text, "NEEDS NOW") {
		t.Fatalf("Koe told %+v", sent)
	}
}
