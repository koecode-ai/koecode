// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// What the plans have for the user (UserItems), the plans' source of the
// engine's alerts: a plan of the user's reaches the user only through it,
// never as a message to a session nor as a block; a plan of a session or of
// Koe never does, except its news while the session that would take it
// cannot.

// userItems are the user's items of the plan planID.
func (f *blockFixture) userItems(planID string) []plans.UserItem {
	var out []plans.UserItem
	for _, it := range f.runs.UserItems() {
		if it.Plan.Plan.ID == planID {
			out = append(out, it)
		}
	}
	return out
}

// finish saves the plan completed at at.
func (f *blockFixture) finish(t *testing.T, planID string, at int64) {
	t.Helper()
	if _, err := f.s.Update(planID, func(r *plans.Record) error {
		r.Plan.Status, r.Plan.FinishedAt = koewire.PlanStatusCompleted, &at
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.runs.RecomputeNeeds()
}

// A plan of the user's: its stopped step is the user's need, with the key
// and start of the view; no session gets a message and none is blocked.
// Answered, it goes; completed, it is news for the user.
func TestUserItemsOfTheUsersPlan(t *testing.T) {
	f := newBlockFixture(t)
	rec := f.owned(t, plans.UserOwner)
	f.runs.DeliverEvent(f.stopTheStep(t, rec))
	f.notices.Flush()
	if sent := f.box.take(); len(sent) != 0 {
		t.Fatalf("a plan of the user's sent %+v", sent)
	}
	if b := append(f.blockedBy("web"), f.blockedBy("koe")...); len(b) != 0 {
		t.Fatalf("a plan of the user's blocks %v", b)
	}
	items := f.userItems(rec.Plan.ID)
	if len(items) != 1 || items[0].Need == nil || items[0].Info != nil {
		t.Fatalf("items %+v, want the stopped step", items)
	}
	n := items[0].Need
	cur, _ := f.s.Get(rec.Plan.ID)
	want := plans.NeedsOf(&cur, plans.UserOwner).Needs
	if n.Kind != plans.NeedStepStopped || n.WorkStepID != rec.Plan.Steps[0].ID || len(want) != 1 || n.Since != want[0].Since ||
		len(n.Key) == 0 || n.Responsible != plans.UserOwner {
		t.Fatalf("need %+v, want %+v", n, want)
	}

	f.resolve(t, rec.Plan.ID)
	if got := f.userItems(rec.Plan.ID); len(got) != 0 {
		t.Fatalf("an answered step still has items: %+v", got)
	}

	f.finish(t, rec.Plan.ID, 9_000)
	items = f.userItems(rec.Plan.ID)
	if len(items) != 1 || items[0].Info == nil || items[0].Info.Kind != plans.InfoCompleted || items[0].Info.Since != 9_000 {
		t.Fatalf("items %+v, want the plan completed", items)
	}
	f.notices.Flush()
	if sent := f.box.take(); len(sent) != 0 {
		t.Fatalf("a plan of the user's sent %+v", sent)
	}
}

// A plan of a session or of Koe has no user's item for a need: the need
// blocks the session that answers for it. A pause for disk is Koe's
// whoever the owner is, also the user's plan.
func TestUserItemsNeverANeedOfASessionOrKoe(t *testing.T) {
	for _, c := range []struct {
		owner plans.PlanOwner
		sid   string
	}{{plans.SessionOwner("web"), "web"}, {plans.KoeOwner, "koe"}} {
		t.Run(c.owner.String(), func(t *testing.T) {
			f := newBlockFixture(t)
			rec := f.owned(t, c.owner)
			f.runs.DeliverEvent(f.stopTheStep(t, rec))
			f.set(f.stopped, c.sid, true)
			f.runs.RecomputeNeeds()
			if got := f.userItems(rec.Plan.ID); len(got) != 0 {
				t.Fatalf("items %+v of a plan of %s", got, c.owner)
			}
			if b := f.blockedBy(c.sid); len(b) != 1 {
				t.Fatalf("%s not blocked by its plan: %v", c.sid, b)
			}
		})
	}

	f := newBlockFixture(t)
	rec := f.owned(t, plans.UserOwner)
	if _, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error {
		r.Plan.Status, r.DiskPausedAt = koewire.PlanStatusPaused, 5_000
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.runs.RecomputeNeeds()
	if got := f.userItems(rec.Plan.ID); len(got) != 0 {
		t.Fatalf("a pause for disk reached the user while Koe answers for it: %+v", got)
	}
}

// News of a plan of a session or of Koe is the user's while that session
// cannot take it (stopped; Koe not available), and goes once it can.
func TestUserItemsNewsWhileTheSessionIsStopped(t *testing.T) {
	for _, c := range []struct {
		owner plans.PlanOwner
		sid   string
	}{{plans.SessionOwner("web"), "web"}, {plans.KoeOwner, "koe"}} {
		t.Run(c.owner.String(), func(t *testing.T) {
			f := newBlockFixture(t)
			rec := f.owned(t, c.owner)
			f.finish(t, rec.Plan.ID, 9_000)
			if got := f.userItems(rec.Plan.ID); len(got) != 0 {
				t.Fatalf("news for a session that can take it reached the user: %+v", got)
			}
			f.set(f.stopped, c.sid, true)
			items := f.userItems(rec.Plan.ID)
			if len(items) != 1 || items[0].Info == nil || items[0].Info.Kind != plans.InfoCompleted || items[0].Info.To != c.owner {
				t.Fatalf("items %+v, want the plan completed", items)
			}
			if b := f.blockedBy(c.sid); len(b) != 0 {
				t.Fatalf("news blocks %s: %v", c.sid, b)
			}
			f.set(f.stopped, c.sid, false)
			if got := f.userItems(rec.Plan.ID); len(got) != 0 {
				t.Fatalf("the session is back, the news is still the user's: %+v", got)
			}
		})
	}
}
