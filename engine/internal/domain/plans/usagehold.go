// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// A usage limit holds the agent until the reset its message gave
// (holdAgent), and nothing else ended it: after a /login with another
// account, or once the user bought more, the plan kept waiting for days.
// Now resuming a plan held by a usage limit asks the agent's usage of its
// vendor again (RunConfig.RecheckUsage, the engine's subscription.Poller,
// which also asks on its own when the account changes), and UsageChecked
// releases the hold when the account has margin, or moves it to the reset
// the vendor gives. A resumed plan whose agent still has no margin keeps
// waiting with the new time; a released agent that fails again on the
// limit is held again by its own failure.

// retryUsageHolds: the user resumed planID. Each agent it waits for, held
// by a usage limit, has its usage asked again when the engine can
// (RecheckUsage). It reports whether the plan is running and waits for such
// an agent, with its record: resuming it is then a retry, not a conflict.
// The caller holds rs.mu.
func (rs *RunService) retryUsageHolds(planID string) (Record, bool) {
	rec, err := rs.svc.store.Get(planID)
	if err != nil || rec.Plan.Run == nil {
		return Record{}, false
	}
	asked := false
	for _, x := range rec.Plan.Run.Holds {
		h := rs.held.agents[x.Agent]
		if h == nil || h.cause != koewire.PlanHoldCauseUsageLimit || !rs.heldAgent(x.Agent) {
			continue
		}
		if rs.cfg.RecheckUsage != nil && rs.cfg.RecheckUsage(x.Agent) {
			rs.log.Info("plan resumed: the usage limit hold is checked again", "plan", planID, "agent", x.Agent)
			asked = true
		}
	}
	switch rec.Plan.Status {
	case koewire.PlanStatusRunning, koewire.PlanStatusNeedsAttention:
		return rec, asked
	}
	return rec, false
}

// UsageChecked: the agent's usage was just asked of its vendor (after a
// resume or a change of account). limitedUntil is until when its account
// has no margin left (subscription.Meter.Limited), zero when it has. A
// hold of the agent by a usage limit ends now when there is margin, or
// waits for the vendor's reset when there is none.
func (rs *RunService) UsageChecked(agent string, limitedUntil time.Time) {
	rs.lock()
	h := rs.held.agents[agent]
	if h == nil || h.cause != koewire.PlanHoldCauseUsageLimit || !rs.heldAgent(agent) || rs.stopping {
		rs.unlock()
		return
	}
	now := rs.cfg.Now()
	if !limitedUntil.IsZero() {
		if limitedUntil.Equal(h.resetsAt) {
			rs.unlock()
			return
		}
		h.resetsAt, h.until = limitedUntil, limitedUntil.Add(heldMargin)
		if h.timer != nil {
			h.timer.Stop()
		}
		h.timer = time.AfterFunc(h.until.Sub(now)+time.Second, func() { rs.holdOver(agent) })
		rs.log.Info("plan agent still held: its account has no margin", "agent", agent, "until", h.until)
		for p := range h.plans {
			rs.showHold(p, "", agent)
		}
		rs.unlock()
		return
	}
	// A new failure is a new episode, told again.
	h.until, h.resetsAt, h.backoff = now, time.Time{}, 0
	clear(h.told)
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	rs.log.Info("plan agent released: its account has margin", "agent", agent)
	rs.unlock()
	rs.holdOver(agent)
}
