// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"fmt"
	"slices"
	"sync"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/wire/koewire"
)

// The block of a session by its plans: one rule, worked out again on every
// signal and never by time. The session R that answers for a need of plan
// P (NeedsOf: the plan's owner session, Koe's session for Koe and for the
// disk) is blocked by P when
//
//  1. P needs something R answers for;
//  2. R has no opportunity for P open: R is available (Config.Available:
//     for Koe the one definition of Koe being available, for any other
//     session not stopped) and a message of P waits for it (in the
//     notices: pending, in its queue or delivered in a turn that has not
//     ended; in its queue, also one queued before a restart; or an owner's
//     event of P on its way to the notices);
//  3. when R is Koe, none of Koe's escalations about P is open.
//
// RecomputeNeeds works it out for every plan and tells SetPlanNeeds only
// what changed. The user's plans block no session: the engine's alerts
// show them (the plans' source of the alerts).

// blockState is what RecomputeNeeds keeps between two runs, in memory
// only: a restart works it out again from the plans and the queues.
type blockState struct {
	// flightMu guards flying, the events of each plan on their way to
	// their notices: the owner's events between emit and their notices
	// (emit counts them under the scheduler's lock, under which
	// RecomputeNeeds reads the plans).
	flightMu sync.Mutex
	flying   map[string]int

	// mu serialises RecomputeNeeds and guards the rest.
	mu sync.Mutex
	// started: StartNeeds ran; before it, RecomputeNeeds does nothing.
	started bool
	// told is what SetPlanNeeds was last told, by session.
	told map[string]sessionBlock
	// escalated are the plans with one of Koe's escalations open at the
	// last run: when it closes with the plan still needing Koe, Koe is
	// told again what the plan needs.
	escalated map[string]bool
}

// sessionBlock is a session's plans that block it, and since when.
type sessionBlock struct {
	plans []string
	since int64
}

func (b *blockState) departing(planID string) {
	b.flightMu.Lock()
	defer b.flightMu.Unlock()
	if b.flying == nil {
		b.flying = map[string]int{}
	}
	b.flying[planID]++
}

func (b *blockState) arrived(planID string) {
	b.flightMu.Lock()
	defer b.flightMu.Unlock()
	if b.flying[planID] <= 1 {
		delete(b.flying, planID)
		return
	}
	b.flying[planID]--
}

// flyingNow is the plans with an event on its way now.
func (b *blockState) flyingNow() map[string]bool {
	b.flightMu.Lock()
	defer b.flightMu.Unlock()
	flying := make(map[string]bool, len(b.flying))
	for planID, n := range b.flying {
		flying[planID] = n > 0
	}
	return flying
}

// Blocked is the rule's answer for a need of a plan: whether the session
// that answers for it (Koe when koe) is blocked by it, given whether it is
// available, whether a message of the plan waits for it, and whether one
// of Koe's escalations about the plan is open.
func Blocked(koe, available, waiting, escalated bool) bool {
	if koe && escalated {
		return false
	}
	return !available || !waiting
}

// RecomputeNeeds works out again which sessions are blocked by their
// plans, and tells SetPlanNeeds of each session whose plans or since
// changed (also to none). It is idempotent: the engine calls it on every
// signal that may change it (a change of a plan, a session or an
// escalation; a turn that ended; the queue's report of a plan's message;
// a change of Koe's availability; the start). When one of Koe's
// escalations about a plan closes with the plan still needing Koe, Koe is
// told again what it needs, and has its opportunity.
func (rs *RunService) RecomputeNeeds() {
	if rs.cfg.SetPlanNeeds == nil {
		return
	}
	koe := rs.koeSession()
	b := &rs.blocks
	b.mu.Lock()
	if !b.started {
		b.mu.Unlock()
		return
	}
	// The plans, then the events on their way, read under the scheduler's
	// lock: whatever saved an owner's event under it counted it in the same
	// hold (emit), so a need read here is either counted on its way
	// or has its message posted.
	rs.mu.Lock()
	recs := rs.svc.store.All()
	flying := b.flyingNow()
	rs.mu.Unlock()
	escalated := map[string]bool{}
	blocks := map[string]sessionBlock{}
	var tell []string
	for _, rec := range recs {
		needs := rs.Needs(&rec).Needs
		if len(needs) == 0 {
			continue
		}
		planID := rec.Plan.ID
		esc := rs.cfg.Escalated != nil && rs.cfg.Escalated(planID)
		if esc {
			escalated[planID] = true
		}
		// An escalation closed with the plan still needing Koe: Koe is told
		// what it needs now, so this is its opportunity.
		retell := b.escalated[planID] && !esc && koe != "" &&
			slices.ContainsFunc(needs, func(n Need) bool { return rs.recipient(n.Responsible) == koe })
		if retell {
			tell = append(tell, planID)
		}
		inFlight := flying[planID]
		for _, n := range needs {
			sid := rs.recipient(n.Responsible)
			if sid == "" {
				continue
			}
			isKoe := sid == koe
			waiting := inFlight || (isKoe && retell) || rs.waiting(sid, planID)
			if !Blocked(isKoe, rs.available(sid), waiting, isKoe && esc) {
				continue
			}
			sb := blocks[sid]
			if !slices.Contains(sb.plans, planID) {
				sb.plans = append(sb.plans, planID)
			}
			if sb.since == 0 || n.Since < sb.since {
				sb.since = n.Since
			}
			blocks[sid] = sb
		}
	}
	b.escalated = escalated
	var calls []func()
	for sid, sb := range blocks {
		slices.Sort(sb.plans)
		blocks[sid] = sb
		if old, ok := b.told[sid]; !ok || !slices.Equal(old.plans, sb.plans) || old.since != sb.since {
			calls = append(calls, func() { rs.cfg.SetPlanNeeds(sid, sb.plans, sb.since) })
		}
	}
	for sid := range b.told {
		if _, ok := blocks[sid]; !ok {
			calls = append(calls, func() { rs.cfg.SetPlanNeeds(sid, nil, 0) })
		}
	}
	b.told = blocks
	for _, call := range calls {
		call()
	}
	b.mu.Unlock()
	for _, planID := range tell {
		rs.TellNeeds(planID, KoeOwner)
	}
}

// StartNeeds runs the first RecomputeNeeds, once what it reads is loaded
// (the plans, with the owners of deleted sessions handed to Koe; the
// sessions; the queues; the escalations): before, RecomputeNeeds does
// nothing, so no session shows a block of a half-loaded engine. Nothing
// remembered decides it: a restart works every block out again.
func (rs *RunService) StartNeeds() {
	rs.blocks.mu.Lock()
	rs.blocks.started = true
	rs.blocks.mu.Unlock()
	rs.RecomputeNeeds()
}

// StopNeeds freezes the blocks as they are, for the engine's stop: the
// sessions it stops are not stopped by anyone, so they block no one and
// tell the user nothing. RecomputeNeeds does nothing after it; the next
// start works every block out again.
func (rs *RunService) StopNeeds() {
	rs.blocks.mu.Lock()
	rs.blocks.started = false
	rs.blocks.mu.Unlock()
}

// available reports whether session id can take a plan's message now.
func (rs *RunService) available(id string) bool {
	return rs.cfg.Available == nil || rs.cfg.Available(id)
}

// waiting reports whether a message of plan planID waits for session id:
// in the notices, or in its queue.
func (rs *RunService) waiting(id, planID string) bool {
	if rs.cfg.Notices != nil && rs.cfg.Notices.Waiting(id, planID) {
		return true
	}
	return rs.cfg.QueueHolds != nil && rs.cfg.QueueHolds(id, planID)
}

// TellNeeds sends whoever o is (a session, or Koe's session for Koe) a
// message with what plan planID needs now that o answers for: one line per
// need, each relevant while the plan still needs it. The user gets none
// (the engine's alerts show the user's plans). Used when a plan changes
// owner and when one of Koe's escalations about it closes with the plan
// still needing Koe.
func (rs *RunService) TellNeeds(planID string, o PlanOwner) {
	to := rs.recipient(o)
	if to == "" || rs.cfg.Notices == nil {
		return
	}
	rec, err := rs.svc.store.Get(planID)
	if err != nil {
		return
	}
	for _, n := range rs.Needs(&rec).Needs {
		if rs.recipient(n.Responsible) != to {
			continue
		}
		rs.cfg.Notices.Post(to, rs.needNotice(&rec, n))
	}
}

// needNotice is the notice of what the plan rec needs now (n), relevant
// while it still needs it.
func (rs *RunService) needNotice(rec *Record, n Need) Notice {
	ev := RunEvent{PlanID: rec.Plan.ID}
	notice := rs.ownerNotice(rec, ev, "NEEDS NOW — "+needLine(rec, n))
	switch n.Kind {
	case NeedDiskPaused:
		notice.Footer = KoeDiskFooter
	}
	planID, key := rec.Plan.ID, n.Key
	notice.Relevant = func() bool {
		cur, err := rs.svc.store.Get(planID)
		if err != nil {
			return false
		}
		return slices.ContainsFunc(rs.Needs(&cur).Needs, func(x Need) bool { return slices.Equal(x.Key, key) })
	}
	return notice
}

// needLine is the line of a need in a «what it needs now» message: an
// agent held and a pause for lack of disk for any plan, the rest by the
// plan's model (planModel.needLine).
func needLine(rec *Record, n Need) string {
	if line, ok := (stepModel{}).needLine(rec, n); ok {
		return line
	}
	switch n.Kind {
	case NeedAgentHeld:
		why := "it is not signed in or its session expired: the user must sign in to it"
		if n.Hold == koewire.PlanHoldCauseUnavailable {
			why = "it is not allowed in plans: the user allows it again or gives its role another agent"
		}
		for _, h := range rec.Plan.Run.Holds {
			if h.Agent == n.Agent && h.Text.Text != "" {
				why += " — " + provenance.Data(fmt.Sprintf("plan %d", rec.Plan.Number), oneLine(h.Text.Text, 300))
			}
		}
		return n.Agent + " is held (" + why + "). Tell the user."
	case NeedDiskPaused:
		return "plan PAUSED for lack of disk space (plan_status shows the disk and what is free)."
	}
	return string(n.Kind)
}
