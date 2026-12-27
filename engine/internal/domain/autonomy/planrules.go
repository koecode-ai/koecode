// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"slices"
	"strings"
)

// The rules of Koe's plan actions in a turn the user did not open. In a
// turn the user opened both are accepted (the MCP tools do not ask).
// Neither depends on anything but the plan and, for integrate_plan, on
// whether the call accepts changes that no review covers.

// IntegrateRefusal applies the plan’s review rule. Only the user may accept unreviewed changes.
func IntegrateRefusal(paused bool, f PlanActionFacts) string {
	if paused {
		return "the user paused Koe"
	}
	return stepsIntegrateRefusal(f.Steps, f.AcceptUnreviewed)
}

// stepsIntegrateRefusal is IntegrateRefusal of a plan made of steps: what
// the plan does not meet of the rule goes with it, for Koe and for the
// user's log.
func stepsIntegrateRefusal(steps StepsFacts, acceptUnreviewed bool) string {
	switch {
	case !steps.Meets:
		why := "only a completed plan made of steps with no step skipped, no review taken with its blocking findings, answered " +
			"with a text by its owner or judged before its contract was changed, and every change " +
			"covered by a review, what parallel steps changed together too, can be integrated on your own"
		if steps.Unmet != "" {
			why += " (of this one: " + steps.Unmet + ")"
		}
		return why
	case acceptUnreviewed:
		return "accepting changes that no review covers (`accept_unreviewed`) is the user's, never yours on your own"
	}
	return ""
}

// StartRefusal is why Koe may not call start_plan on its own: only the
// next of a series the user approved, once the one before it is
// integrated.
func StartRefusal(paused bool, plan string, approvedSeries [][]string, isMerged func(plan string) bool) string {
	if paused {
		return "the user paused Koe"
	}
	for _, series := range approvedSeries {
		i := slices.IndexFunc(series, func(id string) bool { return strings.EqualFold(id, plan) })
		if i < 0 {
			continue
		}
		if i > 0 && !isMerged(series[i-1]) {
			return "the previous plan of the approved series is not integrated yet"
		}
		return ""
	}
	return "this plan is not in a series the user approved. Ask them with post_decision and `plan_series`"
}
