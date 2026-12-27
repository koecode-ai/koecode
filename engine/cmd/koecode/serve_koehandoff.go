// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/session"
)

// koeHandoffState is Koe's state for the handoff that opens its
// conversation on a new agent (session.Config.KoeHandoffState): its pause
// and its open inbox items from the autonomy store (the sessions with its
// footprint the session manager lists itself), and the plans it owns that are not over (plans.RunService's
// rule of ownership).
func (e *engine) koeHandoffState(context.Context, string) session.KoeHandoffState {
	st := koeAutonomyState(e.autonomy, time.Now())
	st.Plans = koeOwnedPlans(e.runs.KoeOwned())
	return st
}

// koeAutonomyState is Koe's pause and open inbox items
// at now.
func koeAutonomyState(s *autonomy.Store, now time.Time) session.KoeHandoffState {
	st := session.KoeHandoffState{Paused: s.Paused()}
	book := s.Decisions()
	for _, d := range book.Open() {
		st.Inbox = append(st.Inbox, session.KoeHandoffItem{ID: d.ID, Title: d.Title})
	}
	return st
}

// koeOwnedPlans are the handoff's items of Koe's plans, with their state.
func koeOwnedPlans(owned []plans.Record) []session.KoeHandoffItem {
	out := make([]session.KoeHandoffItem, 0, len(owned))
	for _, r := range owned {
		out = append(out, session.KoeHandoffItem{ID: r.Plan.ID, Title: r.Plan.Title, State: string(r.Plan.Status)})
	}
	return out
}
