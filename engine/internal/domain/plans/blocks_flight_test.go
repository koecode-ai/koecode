// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
)

// A plan's event is on its way from before it is saved until its message
// is posted: a RecomputeNeeds in between (the bus follower that sees the
// plan saved) blocks nobody, so no alert of a block is shown and taken
// back a moment later.

// everBlocked says whether SetPlanNeeds was ever told that session id is
// blocked, also for a moment.
func (f *blockFixture) everBlocked(id string) func() bool {
	return func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.ever[id]
	}
}

// An owner's event saved under the scheduler's lock: a RecomputeNeeds
// running at the same time (go test -race) never sees the plan's new need
// without its event counted on its way or its message posted.
func TestOwnerEventOnItsWayBlocksNobody(t *testing.T) {
	f := newBlockFixture(t)
	rec := f.owned(t, plans.SessionOwner("web"))
	blocked := f.everBlocked("web")
	// Each RecomputeNeeds takes a while, so one is often half-way while the
	// event is saved.
	f.mu.Lock()
	f.slowKoe = time.Millisecond
	f.mu.Unlock()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				f.runs.RecomputeNeeds()
			}
		}
	})
	for i := range 30 {
		err := f.runs.SaveOwnerEvent(rec.Plan.ID, func(r *plans.Record) error {
			stopStep(r, f.clock().UnixMilli())
			return nil
		}, func() { time.Sleep(2 * time.Millisecond) }, stoppedEvent(rec))
		if err != nil {
			t.Fatal(err)
		}
		if blocked() {
			t.Fatalf("round %d: web blocked by %v while its message waits", i, f.blockedBy("web"))
		}
		// Answered within the turn that takes the message: never blocked.
		f.resolve(t, rec.Plan.ID)
		mids := f.deliver(t)
		f.notices.TurnEnded("web", mids)
		if blocked() {
			t.Fatalf("round %d: web blocked by %v", i, f.blockedBy("web"))
		}
	}
	close(stop)
	wg.Wait()
}
