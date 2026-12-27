// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
)

// completeOneStep runs to its end a plan of one step, titled title, whose
// agent writes app/core.go in the plan's worktree: a completed plan, and
// that worktree.
func (f *buildFixture) completeOneStep(t *testing.T, title string) (plans.Record, string) {
	t.Helper()
	started := f.start(t, f.launchableSteps(t, title, "app").Plan.ID)
	wt := started.Plan.Run.Worktrees[0].Path
	f.do(t, 1, filepath.Join("app", "core.go"))
	return f.completed(t, started.Plan.ID), wt
}
