// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/testutil/datamarktest"
	"koecode.ai/engine/internal/wire/koewire"
)

// What a step's agents wrote — a stopped step's question, why its agent
// was held — reaches Koe's wakes and the owner's notices only inside the
// data mark, whatever it tries.
func TestRunEventLineMarksAgentText(t *testing.T) {
	rec := plans.Record{Plan: koewire.Plan{ID: "p", Number: 25, Steps: []koewire.PlanStep{{ID: "s3", Number: 3, Title: "API",
		Kind: koewire.PlanStepKindWork, Mode: koewire.PlanStepModeSerial, DependsOn: []string{}}}}}
	src := "step #3 of plan 25"
	for _, ev := range []plans.RunEvent{
		{Kind: plans.RunBlocked, PlanID: "p", WorkStepID: "s3", Question: datamarktest.Injection},
		{Kind: plans.RunHeld, PlanID: "p", WorkStepID: "s3", Reason: datamarktest.Injection,
			Hold: &koewire.PlanAgentHold{Agent: "codex", Cause: koewire.PlanHoldCauseUsageLimit}, Until: time.Now().Add(time.Hour)},
	} {
		datamarktest.Check(t, plans.RunEventLine(&rec, ev), src)
	}
	// Without its step, the source is the plan.
	datamarktest.Check(t, plans.RunEventLine(&rec, plans.RunEvent{Kind: plans.RunBlocked, PlanID: "p", Question: datamarktest.Injection}), "plan 25")
}
