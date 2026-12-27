// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"slices"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/internal/wire/koewire"
)

// What keeps the engine from being idle, the condition for applying an
// update or restarting on its own: the sessions by the
// session layer's busy rule (session.Manager.Busy: a turn running, a
// permission or question open), the plans running and the live plan
// agents. A session at a dialog of its agent (the folder's trust) waits
// for the user, maybe for days, and does not count: it is reopened in the
// same wait.

// busyFrom is what keeps the engine busy, from its sessions' busy rule, its
// plans and its live plan agents. A plan needing attention does not
// count: it waits for the user, possibly for days, and the agents it
// still runs count on their own.
func busyFrom(sessions session.Busy, records []plans.Record, agents int) updater.Holders {
	h := updater.Holders{Turns: sessions.Turns, Requests: sessions.Requests, PlanAgents: agents}
	for _, r := range records {
		if r.Plan.Status == koewire.PlanStatusRunning {
			h.Plans = append(h.Plans, r.Plan.ID)
		}
	}
	slices.Sort(h.Plans)
	return h
}

// holdersLog is h for the engine log.
func holdersLog(h updater.Holders) []any {
	return []any{"turns", h.Turns, "requests", h.Requests, "plans", h.Plans, "plan_agents", h.PlanAgents}
}

// busy is what keeps this engine busy now.
func (e *engine) busy() updater.Holders {
	return busyFrom(e.mgr.Busy(), e.planSvc.Store().All(), len(e.jobs.Live()))
}
