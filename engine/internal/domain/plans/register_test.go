// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"path/filepath"

	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/busrec"
	"koecode.ai/engine/internal/wire/koewire"
)

// registered is a registry with the plan.* methods, as serve.go makes it.
func registered(t *testing.T) (*rpc.Registry, *busrec.Recorder, *plans.Service) {
	t.Helper()
	reg := rpc.NewRegistry(nil)
	pub := &busrec.Recorder{}
	root := t.TempDir()
	svc, err := plans.Register(reg, plans.Deps{
		Dir: filepath.Join(t.TempDir(), plans.DirName), Publisher: pub,
		Projects: fakeProjects{projA: {ID: projA, Name: "Alpha", RootDirectory: &root}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return reg, pub, svc
}

// The plan.* methods through the registry, each the service's operation of
// the user with its device.
func TestRegisterMethods(t *testing.T) {
	reg, _, svc := registered(t)
	created, _, err := svc.CreatePlan(plans.Actor{}, strings.ToUpper(projA), plans.PlanFields{Title: str(" Motor "), Steps: many(2)})
	if err != nil {
		t.Fatal(err)
	}

	planID := created.Plan.ID
	if created.Plan.ProjectID != projA || created.Plan.Number != 1 || created.Plan.Title != "Motor" || created.Plan.Status != koewire.PlanStatusDrafting {
		t.Fatalf("create_plan %+v", created.Plan)
	}
	got := dispatch[koewire.PlanGetResult](t, reg, koewire.MethodPlanGet, koewire.PlanGetParams{PlanID: strings.ToUpper(planID)})
	if got.Overlaps == nil || len(got.Plan.Steps) != 2 || got.Plan.Steps[0].Status == nil ||
		got.Plan.Title != "Motor" {
		t.Fatalf("plan.get %+v", got)
	}

	list := dispatch[koewire.PlanListResult](t, reg, koewire.MethodPlanList, koewire.PlanListParams{ProjectID: projA})
	if len(list.Plans) != 1 || deref(list.Plans[0].StepCount) != 2 {
		t.Errorf("plan.list %+v", list)
	}
	arch := dispatch[koewire.PlanArchiveResult](t, reg, koewire.MethodPlanArchive, koewire.PlanArchiveParams{PlanID: planID})
	if arch.Plan.Status != koewire.PlanStatusArchived || arch.Plan.FinishedAt == nil {
		t.Errorf("plan.archive %+v", arch.Plan)
	}
	del := dispatch[koewire.PlanDeleteResult](t, reg, koewire.MethodPlanDelete, koewire.PlanDeleteParams{PlanID: planID})
	if del.PlanID != planID {
		t.Errorf("plan.delete %+v", del)
	}
	wantRPCError(t, "plan.get after delete", dispatchRaw(t, reg, koewire.MethodPlanGet, koewire.PlanGetParams{PlanID: planID}), koewire.RPCErrorCodeNotFound, "plan not found")
}

// KoeWire passes ids: a number or a title where the schema says UUID is
// invalid_params, never resolved as the MCP tools do; the refusals' texts
// come through with their codes.
func TestRegisterErrors(t *testing.T) {
	reg, _, _ := registered(t)

	for name, tc := range map[string]struct {
		method string
		params any
		code   koewire.RPCErrorCode
		text   string
	}{
		"plan by number": {koewire.MethodPlanGet, koewire.PlanGetParams{PlanID: "1"}, koewire.RPCErrorCodeInvalidParams, "`plan_id` is not a UUID"},
		"unknown plan":   {koewire.MethodPlanGet, koewire.PlanGetParams{PlanID: ids.UUID()}, koewire.RPCErrorCodeNotFound, "plan not found"},
	} {
		wantRPCError(t, name, dispatchRaw(t, reg, tc.method, tc.params), tc.code, tc.text)
	}
}

// UserActor is the caller's device: a paired device's id and the name its
// client gave; the local cli has only the name.
func TestUserActor(t *testing.T) {
	if got := plans.UserActor(device()); got != (plans.Actor{Kind: plans.ActorUser, DeviceID: "dev-1", DeviceName: "iPad de prueba"}) {
		t.Errorf("device: %+v", got)
	}
	cli := &rpc.Principal{Role: rpc.RoleCLI, Client: koewire.ClientInfo{DeviceName: "mac"}}
	if got := plans.UserActor(cli); got != (plans.Actor{Kind: plans.ActorUser, DeviceName: "mac"}) {
		t.Errorf("cli: %+v", got)
	}
	if got := plans.UserActor(nil); got != (plans.Actor{Kind: plans.ActorUser}) {
		t.Errorf("nil: %+v", got)
	}
}

type restartEngine struct {
	reg *rpc.Registry
	svc *plans.Service
}

func startRestartEngine(t *testing.T, dir, root string, pub *busrec.Recorder) *restartEngine {
	t.Helper()
	e := &restartEngine{reg: rpc.NewRegistry(nil)}
	svc, err := plans.Register(e.reg, plans.Deps{
		Dir: dir, Publisher: pub,
		Projects: fakeProjects{projA: {ID: projA, Name: "Alpha", RootDirectory: &root}},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc
	return e
}

func restartCall[R any](t *testing.T, e *restartEngine, method string, params any) R {
	t.Helper()
	return dispatch[R](t, e.reg, method, params)
}
