// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/plans"
)

// logPlanOwner writes a change of a plan's owner in the autonomy log: who
// changed it, from which owner to which (with the sessions' names then),
// and when.
func (e *engine) logPlanOwner(c plans.OwnerChange) {
	e.autonomy.LogPlanOwnerChange(c.At, planOwnerEntry(c, e.sessionName))
}

// sessionName is the name of a saved session, "" when there is none.
func (e *engine) sessionName(id string) string {
	if s, ok := e.mgr.Session(id); ok {
		return s.Name
	}
	return ""
}

// planOwnerEntry is c as the autonomy log writes it, the sessions named by
// name.
func planOwnerEntry(c plans.OwnerChange, name func(id string) string) autonomy.LogPlanOwnerChange {
	entry := autonomy.LogPlanOwnerChange{
		PlanID: c.PlanID, Plan: autonomy.PlanLabel(c.Number, c.Title),
		FromKind: string(c.From.Kind), From: c.From.Session(),
		ToKind: string(c.To.Kind), To: c.To.Session(),
		Cause: string(c.Cause),
	}
	if entry.From != "" {
		entry.FromName = name(entry.From)
	}
	if entry.To != "" {
		entry.ToName = name(entry.To)
	}
	switch c.By.Kind {
	case plans.ActorUser:
		entry.By, entry.ByDevice = autonomy.PlanOwnerByUser, c.By.DeviceName
	case plans.ActorOrchestrator:
		entry.By = autonomy.PlanOwnerByKoe
	case plans.ActorSession:
		entry.By, entry.BySession = autonomy.PlanOwnerBySession, c.By.SessionID
	default:
		entry.By = autonomy.PlanOwnerByEngine
	}
	return entry
}
