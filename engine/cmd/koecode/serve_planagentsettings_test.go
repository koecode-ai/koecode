// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/rpc"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	cxprovider "koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

func TestServePlanAgentNotAllowedInPlans(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	opts, _ := cxprovider.Options(t, "")
	r := startServeAt(t, data, cwd, script.Script{}, nil, []provider.Provider{codex.New(opts)}...)
	c := r.dialKoeWire(t)
	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)

	create := func() (plans.Record, error) {
		rec, _, err := r.engine.planSvc.CreatePlan(plans.Actor{}, proj.ID, plans.PlanFields{Title: ptr("Quota"), Steps: []plans.StepInput{{Title: "Work", Agent: "codex"}}})
		return rec, err
	}
	off, on := false, true
	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: "codex", Plans: &off}},
	}))
	var failure *rpc.Error
	if _, err := create(); !errors.As(err, &failure) || failure.Code != koewire.RPCErrorCodeInvalidParams || failure.Detail == nil || failure.Detail.Code != texts.CodePlanAgentNotAllowed {
		t.Fatalf("Codex refused: %v", err)
	}

	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: "codex", Plans: &on}},
	}))
	if got, err := create(); err != nil || got.Plan.Steps[0].Agent == nil || *got.Plan.Steps[0].Agent != "codex" {
		t.Fatalf("Codex allowed again: %+v %v", got, err)
	}
}
