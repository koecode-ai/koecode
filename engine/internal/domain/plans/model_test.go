// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestAddUsage(t *testing.T) {
	a := koewire.AgentUsage{WallClockMs: 1000, Turns: 2, InputTokens: 10, OutputTokens: 5, Models: []string{"opus"}}
	b := koewire.AgentUsage{WallClockMs: 500, Turns: 1, InputTokens: 1, OutputTokens: 1, CostMicroUsd: ptr[int64](30), Models: []string{"opus", "sonnet"}}
	got := plans.AddUsage(a, b)
	if got.WallClockMs != 1500 || got.Turns != 3 || got.InputTokens != 11 || got.OutputTokens != 6 ||
		got.CostMicroUsd == nil || *got.CostMicroUsd != 30 || len(got.Models) != 2 || got.Models[1] != "sonnet" {
		t.Errorf("got %+v", got)
	}
	if c := plans.AddUsage(b, b).CostMicroUsd; *c != 60 {
		t.Errorf("cost %d", *c)
	}
	if plans.AddUsage(koewire.AgentUsage{}, koewire.AgentUsage{}).Models != nil {
		t.Error("no models is nil")
	}
}
