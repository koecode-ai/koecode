// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// What no edit of the service can write, a save refuses all the same: a
// plan's file changed by hand, or a later edit with a mistake, never
// leaves a tree the engine cannot walk.
func TestBrokenStepTreesAreRefused(t *testing.T) {
	const (
		a = "aaaaaaaa-0000-4000-8000-000000000001"
		b = "aaaaaaaa-0000-4000-8000-000000000002"
		c = "aaaaaaaa-0000-4000-8000-000000000003"
	)
	step := func(id string, number int64, parent string, deps ...string) koewire.PlanStep {
		s := koewire.PlanStep{ID: id, Number: number, Title: "Step", Kind: koewire.PlanStepKindWork, Mode: koewire.PlanStepModeSerial, DependsOn: deps}
		if parent != "" {
			s.ParentID = &parent
		}
		return s
	}
	tests := []struct {
		name  string
		steps []koewire.PlanStep
		want  string
	}{
		{"two steps with one id", []koewire.PlanStep{step(a, 1, ""), step(a, 2, "")},
			"invalid plan: two steps have the same id"},
		{"two steps with one number", []koewire.PlanStep{step(a, 1, ""), step(b, 1, "")},
			"invalid plan: two steps are #1"},
		{"a step inside one the plan does not have", []koewire.PlanStep{step(a, 1, c)},
			"invalid plan: step #1 is inside " + c + ", which the plan does not have"},
		{"a step inside itself", []koewire.PlanStep{step(a, 1, b), step(b, 2, a)},
			"invalid plan: step #1 is inside itself"},
		{"a dependency on a step the plan does not have", []koewire.PlanStep{step(a, 1, "", c)},
			"invalid plan: step #1 depends on " + c + ", which the plan does not have"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &Record{Plan: koewire.Plan{ID: c, Number: 1, Status: koewire.PlanStatusDrafting, Steps: tt.steps}}
			rec.normalize()
			err := validate(rec)
			re, ok := errors.AsType[*rpc.Error](err)
			if !ok || re.Code != koewire.RPCErrorCodeInvalidParams || re.Message != tt.want {
				t.Fatalf("err = %v,\nwant %s %q", err, koewire.RPCErrorCodeInvalidParams, tt.want)
			}
		})
	}
}
