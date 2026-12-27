// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// The routing of a launched plan's events: only a step stopped, a block
// delivered, the plan finished, an agent held and a pause for lack of disk
// reach the owner session. Routine progress and the waits for the
// machine's load or for disk, however long, reach nobody; a notice the
// owner cannot get goes nowhere else.

// routeFixture is the owner fixture with the notices recorded, on a clock
// the test moves.
type routeFixture struct {
	*ownerFixture
	box     *inbox
	notices *plans.Notices

	mu  sync.Mutex
	now time.Time
}

func newRouteFixture(t *testing.T, answers ...plans.Delivery) *routeFixture {
	t.Helper()
	f := &routeFixture{
		ownerFixture: &ownerFixture{svcFixture: newService(t), sessions: map[string]string{"web": projA, "api": projA, "koe": projA}},
		box:          newInbox(answers...),
		now:          time.UnixMilli(1_800_000_000_000),
	}
	f.notices = manual(f.box, f.clock)
	var err error
	f.runs, err = plans.NewRunService(plans.RunConfig{
		Service: f.svc, Settings: plans.Settings{WorktreeRoot: t.TempDir()}, Now: f.clock,
		Notices:        f.notices,
		IsOrchestrator: func(id string) bool { return id == "koe" },
		KoeSession:     func() string { return "koe" },
		SessionProject: func(id string) (string, bool) { p, ok := f.sessions[id]; return p, ok },
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *routeFixture) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// routine are 20 events of a plan's routine progress.
func routine(planID string) []plans.RunEvent {
	kinds := []plans.RunEventKind{plans.RunStepDone, plans.RunStepRelaunched, plans.RunStepCorrection, plans.RunStepsAdded, plans.RunDiskWait, plans.RunSlept}
	var out []plans.RunEvent
	for i := range 20 {
		out = append(out, plans.RunEvent{Kind: kinds[i%len(kinds)], PlanID: planID, Reason: "the build broke", Slept: time.Hour})
	}
	return out
}

// 20 routine events and one stopped step of «web»'s plan are one notice
// to «web», with only the stopped step, which says it is the owner, what
// it gets and where the rest is.
func TestPlanRoutineReachesOnlyTheOwnersEvents(t *testing.T) {
	f := newRouteFixture(t)
	web := f.launched(t, "web")
	for _, ev := range append(routine(web.Plan.ID), stoppedEvent(web)) {
		f.runs.DeliverEvent(ev)
	}
	f.notices.Flush()
	sent := f.box.take()
	if len(sent) != 1 || sent[0].session != "web" {
		t.Fatalf("notices %+v, want one for web", sent)
	}
	text := sent[0].digest.Text
	if strings.Count(text, "\n- ") != 1 || !strings.Contains(text, "STOPPED") || !strings.Contains(text, plans.StepOwnerFooter) {
		t.Fatalf("web's notice: %q", text)
	}
	for _, want := range []string{"You are the owner of this plan", "stopped steps", "delivered to the plan branch", "completed, needs attention or aborted", "held", "lack of disk", "plan_status"} {
		if !strings.Contains(text, want) {
			t.Errorf("the owner's notice lacks %q", want)
		}
	}
}

// The owner's events reach the owner, an abort too.
func TestPlanOwnerEvents(t *testing.T) {
	f := newRouteFixture(t)
	web := f.launched(t, "web")
	until := f.clock().Add(2 * time.Hour)
	for _, ev := range []plans.RunEvent{
		stoppedEvent(web),
		{Kind: plans.RunDelivered, PlanID: web.Plan.ID, WorkStepID: web.Plan.Steps[0].ID},
		{Kind: plans.RunFinished, PlanID: web.Plan.ID, Status: koewire.PlanStatusCompleted},
		{Kind: plans.RunFinished, PlanID: web.Plan.ID, Status: koewire.PlanStatusNeedsAttention},
		{Kind: plans.RunHeld, PlanID: web.Plan.ID, Reason: "limit", Until: until,
			Hold: &koewire.PlanAgentHold{Agent: "Codex", Cause: koewire.PlanHoldCauseUsageLimit}},
	} {
		f.runs.DeliverEvent(ev)
	}
	f.notices.Flush()
	sent := f.box.take()
	if len(sent) != 1 || sent[0].session != "web" || strings.Count(sent[0].digest.Text, "\n- ") != 5 {
		t.Fatalf("web's notices %+v", sent)
	}
	for _, want := range []string{"v1 or v2?", "delivered", "plan completed", "plan needs attention", "Codex reached its usage limit"} {
		if !strings.Contains(sent[0].digest.Text, want) {
			t.Errorf("web's notice lacks %q", want)
		}
	}
	if _, err := f.runs.Abort(web.Plan.ID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	f.notices.Flush()
	if sent := f.box.take(); len(sent) != 1 || !strings.Contains(sent[0].digest.Text, "plan aborted") {
		t.Fatalf("web's abort notice %+v", sent)
	}
}

// The waits reach nobody, however long they last: the machine's load and
// its end, a step ready waiting for disk; nor does a subscription close to
// its limit (the alerts tell the user of it).
func TestPlanWaitsReachNobody(t *testing.T) {
	f := newRouteFixture(t)
	web := f.launched(t, "web")
	for range 3 {
		for _, ev := range []plans.RunEvent{
			{Kind: plans.RunLoadWait, PlanID: web.Plan.ID, Reason: "load 30"},
			{Kind: plans.RunDiskWait, PlanID: web.Plan.ID, Reason: "2 GB free"},
			{Kind: plans.RunLoadResumed, PlanID: web.Plan.ID},
			{Kind: plans.RunUsageWarning, PlanID: web.Plan.ID, Warning: &koewire.SubscriptionWarning{Message: koewire.Text{Text: "90% of the week"}}},
		} {
			f.runs.DeliverEvent(ev)
		}
		f.mu.Lock()
		f.now = f.now.Add(2 * time.Hour)
		f.mu.Unlock()
	}
	f.notices.Flush()
	if sent := f.box.take(); len(sent) != 0 {
		t.Fatalf("a wait reached the owner: %+v", sent)
	}
}

// A notice its owner's queue drops (the owner stopped) is forgotten: it
// goes to no other session, and a later report of it changes nothing.
func TestPlanDroppedNoticeGoesNowhere(t *testing.T) {
	f := newRouteFixture(t, plans.Drop, plans.Queued)
	web := f.launched(t, "web")
	f.runs.DeliverEvent(stoppedEvent(web))
	f.notices.Flush()
	if sent := f.box.take(); len(sent) != 1 || sent[0].session != "web" {
		t.Fatalf("a dropped notice: %+v, want the one hand-over to web", sent)
	}
	f.notices.Flush()
	if sent := f.box.take(); len(sent) != 0 {
		t.Fatalf("a dropped notice was handed on: %+v", sent)
	}
	f.runs.DeliverEvent(plans.RunEvent{Kind: plans.RunFinished, PlanID: web.Plan.ID, Status: koewire.PlanStatusCompleted})
	f.notices.Flush()
	if sent := f.box.take(); len(sent) != 1 || sent[0].session != "web" {
		t.Fatalf("queued notice %+v", sent)
	}
	f.box.report(t, f.notices, false)
	f.notices.Flush()
	if sent := f.box.take(); len(sent) != 0 {
		t.Fatalf("the queue's drop was handed on: %+v", sent)
	}
}

// Reassigning the owner: what the old owner had not received of the plan
// leaves its queue, and the new owner session or Koe gets what the plan needs
// now; the user gets no message.
func TestPlanReassignHandsOverNotices(t *testing.T) {
	f := newBlockFixture(t)
	web := f.launched(t, "web")
	f.runs.DeliverEvent(f.stopTheStep(t, web))
	if _, err := f.runs.ReassignOwner(web.Plan.ID, plans.SessionOwner("api"), plans.Actor{Kind: plans.ActorUser}); err != nil {
		t.Fatal(err)
	}
	f.notices.Flush()
	if sent := f.box.take(); len(sent) != 1 || sent[0].session != "api" || !strings.Contains(sent[0].digest.Text, "NEEDS NOW") ||
		!strings.Contains(sent[0].digest.Text, "STOPPED") {
		t.Fatalf("after the reassign: %+v", sent)
	}
	f.box.report(t, f.notices, true)

	for _, c := range []struct {
		to   plans.PlanOwner
		want string
	}{{plans.KoeOwner, "koe"}, {plans.UserOwner, ""}} {
		f.runs.DeliverEvent(f.stopTheStep(t, f.get(t, web.Plan.ID)))
		if _, err := f.runs.ReassignOwner(web.Plan.ID, c.to, plans.Actor{Kind: plans.ActorUser}); err != nil {
			t.Fatal(err)
		}
		f.notices.Flush()
		sent := f.box.take()
		for _, d := range sent {
			if d.session != c.want {
				t.Fatalf("to %s: %+v", c.to, d)
			}
		}
		if (c.want != "") != (len(sent) == 1) {
			t.Fatalf("to %s: %+v", c.to, sent)
		}
		if _, err := f.runs.ReassignOwner(web.Plan.ID, plans.SessionOwner("api"), plans.Actor{Kind: plans.ActorUser}); err != nil {
			t.Fatal(err)
		}
		f.notices.Flush()
		f.box.take()
	}
}

// pausedForDisk is the plan saved as paused for lack of disk, as
// pauseForDisk leaves it.
func (f *routeFixture) pausedForDisk(t *testing.T, rec plans.Record) plans.RunEvent {
	t.Helper()
	if _, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error {
		r.Plan.Status = koewire.PlanStatusPaused
		r.DiskPausedAt = f.clock().UnixMilli()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return plans.RunEvent{Kind: plans.RunLowDisk, PlanID: rec.Plan.ID, Reason: "1.0 GB free on /Volumes/Work"}
}

// An owner's event goes to the owner session, to Koe's session when Koe
// owns the plan, as to any owner, and to no session when the user owns it.
func TestPlanMessagesByOwnerKind(t *testing.T) {
	for _, c := range []struct {
		owner plans.PlanOwner
		want  string
	}{
		{plans.SessionOwner("web"), "web"},
		{plans.KoeOwner, "koe"},
		{plans.UserOwner, ""},
	} {
		f := newRouteFixture(t)
		rec := f.owned(t, c.owner)
		f.runs.DeliverEvent(stoppedEvent(rec))
		f.notices.Flush()
		sent := f.box.take()
		if c.want == "" {
			if len(sent) != 0 {
				t.Fatalf("a plan of the user's sent %+v", sent)
			}
			continue
		}
		if len(sent) != 1 || sent[0].session != c.want || !strings.Contains(sent[0].digest.Text, plans.StepOwnerFooter) {
			t.Fatalf("owner %s: %+v, want one notice to %s", c.owner, sent, c.want)
		}
		if d := sent[0].digest; d.PlanID != rec.Plan.ID || len(d.PlanIDs) != 1 || d.PlanIDs[0] != rec.Plan.ID {
			t.Fatalf("owner %s: digest's plans %q %v", c.owner, d.PlanID, d.PlanIDs)
		}
	}
}

// A pause for lack of disk reaches Koe whoever owns the plan, naming the
// plan, its project and why; an owner session also gets it, as news that
// asks nothing of it; the user owner gets no message.
func TestPlanLowDiskReachesKoeWithEveryOwner(t *testing.T) {
	for _, owner := range []plans.PlanOwner{plans.SessionOwner("web"), plans.KoeOwner, plans.UserOwner} {
		f := newRouteFixture(t)
		rec := f.owned(t, owner)
		f.runs.DeliverEvent(f.pausedForDisk(t, rec))
		f.notices.Flush()
		got := map[string]string{}
		for _, d := range f.box.take() {
			got[d.session] += d.digest.Text
		}
		koe := got["koe"]
		for _, want := range []string{"Plan 1 «Owned»", "PAUSED for lack of disk space", "1.0 GB free on /Volumes/Work", "resume_plan", plans.KoeDiskFooter} {
			if !strings.Contains(koe, want) {
				t.Fatalf("owner %s: Koe's notice %q lacks %q", owner, koe, want)
			}
		}
		if strings.Contains(koe, plans.StepOwnerFooter) {
			t.Fatalf("owner %s: Koe's disk notice carries the owner's footer", owner)
		}
		wantSessions := 1
		if owner.Kind == koewire.PlanOwnerKindSession {
			wantSessions = 2
			if web := got["web"]; !strings.Contains(web, "Koe takes care of it") || !strings.Contains(web, "nothing for you to do") {
				t.Fatalf("the owner session's news: %q", web)
			}
		}
		if len(got) != wantSessions {
			t.Fatalf("owner %s: notices to %v", owner, got)
		}
	}
}

// Koe's notice of a pause for lack of disk is withdrawn when the plan is
// resumed before it goes out.
func TestPlanLowDiskNoticeLapsesWhenResumed(t *testing.T) {
	f := newRouteFixture(t)
	rec := f.owned(t, plans.SessionOwner("web"))
	f.runs.DeliverEvent(f.pausedForDisk(t, rec))
	if _, err := f.runs.ResumePlan(rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	f.notices.Flush()
	if sent := f.box.take(); len(sent) != 0 {
		t.Fatalf("a lapsed disk notice went out: %+v", sent)
	}
	if got := f.get(t, rec.Plan.ID); got.DiskPausedAt != 0 {
		t.Fatalf("resuming kept the disk-pause mark %d", got.DiskPausedAt)
	}
}

// One digest of several plans' events carries every plan.
func TestPlanDigestCarriesEveryPlan(t *testing.T) {
	f := newRouteFixture(t)
	a, b := f.launched(t, "web"), f.launched(t, "web")
	f.runs.DeliverEvent(stoppedEvent(a))
	f.runs.DeliverEvent(stoppedEvent(b))
	f.notices.Flush()
	sent := f.box.take()
	if len(sent) != 1 {
		t.Fatalf("notices %+v, want one digest", sent)
	}
	if d := sent[0].digest; d.PlanID != "" || len(d.PlanIDs) != 2 || d.PlanIDs[0] != a.Plan.ID || d.PlanIDs[1] != b.Plan.ID {
		t.Fatalf("digest's plans %q %v", d.PlanID, d.PlanIDs)
	}
}
