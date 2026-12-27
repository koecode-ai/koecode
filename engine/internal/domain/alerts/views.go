// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package alerts

import (
	"cmp"
	"slices"

	"koecode.ai/engine/internal/wire/koewire"
)

// Sounds applies the engine switches. Escalations always reach the user.
func Sounds(a koewire.Alert, settings koewire.AlertSettings) bool {
	switch a.Family {
	case koewire.AlertFamilyNeedsYou:
		return settings.NeedsYou
	case koewire.AlertFamilyInformsYou:
		var on *bool
		switch a.Reason {
		case koewire.AlertReasonPlanFinished:
			on = settings.PlanFinished
		case koewire.AlertReasonKoeMessage:
			on = settings.KoeMessage
		case koewire.AlertReasonTurnEnded:
			on = settings.TurnEnded
		}
		if on != nil {
			return *on
		}
		return false
	}
	return true
}

// InForce are the alerts in force: the user's events whose family sounds
// under settings, in the events' order.
func InForce(events []koewire.Alert, settings koewire.AlertSettings) []koewire.Alert {
	out := []koewire.Alert{}
	for _, a := range events {
		if Sounds(a, settings) {
			out = append(out, a)
		}
	}
	return out
}

// Waiting is «What's waiting for you»: the user's events of family «Needs
// you» and the open escalations, whatever the switches (they decide what
// sounds, not what waits), the latest first (since descending, then id).
func Waiting(events []koewire.Alert) []koewire.Alert {
	out := []koewire.Alert{}
	for _, a := range events {
		if a.Family == koewire.AlertFamilyNeedsYou || a.Family == koewire.AlertFamilyEscalation {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(a, b koewire.Alert) int {
		return cmp.Or(cmp.Compare(b.Since, a.Since), cmp.Compare(a.ID, b.ID))
	})
	return out
}
