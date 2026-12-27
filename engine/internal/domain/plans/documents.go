// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"fmt"
	"os"
	"path/filepath"
)

// Documents is where a plan's documents live, next to its JSON file and never
// in the project:
//
//	<root>/<plan-id>/PLAN.md                            the document of a plan made of steps (step_document.go)
//	<root>/<plan-id>/step-<NNN>/logs/                   raw output of the agents of a step
type Documents struct {
	Root string
}

// PlanFolder is the folder of the plan's documents.
func (d Documents) PlanFolder(planID string) string {
	return filepath.Join(d.Root, planID)
}

// StepLogsFolder is the logs of the agents of a step, in a plan made of
// steps: named by the step's number, which never changes.
func (d Documents) StepLogsFolder(planID string, number int64) string {
	return filepath.Join(d.PlanFolder(planID), fmt.Sprintf("step-%03d", number), "logs")
}

// DeletePlanFolder removes every document of the plan.
func (d Documents) DeletePlanFolder(planID string) error {
	return os.RemoveAll(d.PlanFolder(planID))
}
