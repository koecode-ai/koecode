// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import "koecode.ai/engine/internal/wire/koewire"

// reviewCheck caps even an explicit full level on correction reviews,
// including those saved by an older engine. Contract-only stays so.
func reviewCheck(level *koewire.PlanCheckLevel, correction bool) koewire.PlanCheckLevel {
	if correction && (level == nil || *level != koewire.PlanCheckLevelContract) {
		return koewire.PlanCheckLevelQuick
	}
	if level != nil && level.Known() {
		return *level
	}
	return koewire.PlanCheckLevelFull
}

// stepCheck is the level the reviewer of the review step s runs.
func stepCheck(s *koewire.PlanStep) koewire.PlanCheckLevel {
	return reviewCheck(s.CheckLevel, s.ReviewID != nil)
}

// reviewerCheckRule is the reviewer's rule of the project's checks, the
// same in every review: which one it runs is its brief's (reviewCheckText).
const reviewerCheckRule = checkLevels + " Your brief says which of them, if any, this review runs: run that one, once, and beyond it " +
	"only what proves a criterion. A project whose instructions define no check is judged by what its contract says alone."

// reviewCheckText is what the reviewer is told to run of the project's
// checks at level. fix: it judges a correction by its diff, and runs what
// proves what that correction touched.
func reviewCheckText(level koewire.PlanCheckLevel, fix bool) string {
	const head = "The project's checks in this review: "
	const single = " (when its instructions define a single check, that one)"
	switch {
	case level == koewire.PlanCheckLevelContract && fix:
		return head + "none. Run what proves what the correction touched: the checks of the criteria it affects, the way the " +
			"contract says each is checked. Limit tests to changed packages even if a criterion names a wider suite."
	case level == koewire.PlanCheckLevelContract:
		return head + "none. Run what proves each criterion, the way the contract says it is checked, and nothing of the project's " +
			"own checks beyond that."
	case fix:
		return head + "run only the tests of packages changed by the correction and verify affected criteria. " +
			"Use a quick check only if scoped to those packages. Never repeat a whole suite or a project-wide check."
	case level == koewire.PlanCheckLevelQuick:
		return head + "its quick check, once, when the project has one" + single + ". Not the full check."
	default:
		return head + "its full check, once, when the project has one" + single + "."
	}
}

// correctionReviewText keeps the worker's expectations aligned with the reviewer.
func correctionReviewText(level koewire.PlanCheckLevel) string {
	if level == koewire.PlanCheckLevelContract {
		return "and runs what proves the criteria your correction affects"
	}
	return "and tests only the packages you changed and verifies affected criteria"
}
