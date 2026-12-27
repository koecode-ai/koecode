// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"log/slog"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Deps is what Register needs from the engine's assembly.
type Deps struct {
	// Dir is the store's folder: <data>/plans (DirName).
	Dir string
	// Publisher gets plan.upsert and plan.removed (the session Manager).
	Publisher session.Publisher
	// Projects finds a plan's project (the session Manager).
	Projects Projects
	// Catalog is the agent catalogue of the steps' agents;
	// nil: only the default agent.
	Catalog provider.AgentCatalog
	// AgentSettings are the user's agent settings (ServiceDeps).
	AgentSettings AgentSettings
	// Log gets the files set aside.
	Log *slog.Logger
}

// Register opens the store in d.Dir and serves the plan.* methods of the
// plan definition on reg (RunService.Register serves the run's).
// Every call is an operation of the user: Actor{user} with the caller's
// device. It returns the service, which the MCP tools share.
func Register(reg *rpc.Registry, d Deps) (*Service, error) {
	store, err := Open(Config{Dir: d.Dir, Publisher: d.Publisher, Log: d.Log})
	if err != nil {
		return nil, err
	}
	svc, err := NewService(ServiceDeps{Store: store, Projects: d.Projects, Catalog: d.Catalog,
		AgentSettings: d.AgentSettings})
	if err != nil {
		return nil, err
	}
	svc.register(reg)
	return svc, nil
}

// UserActor is the user calling through KoeWire: the device of the connection
// (a paired device) and the name its client gave in hello (also the cli's
// and the mac_app's).
func UserActor(p *rpc.Principal) Actor {
	a := Actor{Kind: ActorUser}
	if p != nil {
		a.DeviceID = p.DeviceID
		a.DeviceName = p.Client.DeviceName
	}
	return a
}

// uuidParam checks that the param name is a UUID: KoeWire passes ids, never the
// numbers or titles the MCP tools resolve.
func uuidParam(name, v string) error {
	if !ids.IsUUID(v) {
		return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "`%s` is not a UUID: %q", name, v)
	}
	return nil
}

// uuidParams checks every pair (name, value) with uuidParam.
func uuidParams(pairs ...string) error {
	for i := 0; i+1 < len(pairs); i += 2 {
		if err := uuidParam(pairs[i], pairs[i+1]); err != nil {
			return err
		}
	}
	return nil
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func (s *Service) register(reg *rpc.Registry) {
	// Reading.
	s.registerSteps(reg)
	rpc.Handle(reg, koewire.RPCPlanList, func(_ rpc.Call, p *koewire.PlanListParams) (*koewire.PlanListResult, error) {
		if err := uuidParam("project_id", p.ProjectID); err != nil {
			return nil, err
		}
		list := s.List(p.ProjectID)
		out := make([]koewire.PlanSummary, len(list))
		for i := range list {
			out[i] = Summary(&list[i])
		}
		return &koewire.PlanListResult{Plans: out}, nil
	})
	rpc.Handle(reg, koewire.RPCPlanGet, func(_ rpc.Call, p *koewire.PlanGetParams) (*koewire.PlanGetResult, error) {
		if err := uuidParam("plan_id", p.PlanID); err != nil {
			return nil, err
		}
		rec, overlaps, err := s.Get(p.PlanID)
		if err != nil {
			return nil, err
		}
		if overlaps == nil {
			overlaps = []koewire.PlanFolderOverlap{}
		}
		return &koewire.PlanGetResult{Plan: board(&rec, s.store.launches(&rec)), Overlaps: overlaps}, nil
	})
	rpc.Handle(reg, koewire.RPCPlanArchive, func(c rpc.Call, p *koewire.PlanArchiveParams) (*koewire.PlanArchiveResult, error) {
		if err := uuidParam("plan_id", p.PlanID); err != nil {
			return nil, err
		}
		rec, err := s.Archive(UserActor(c.Principal), p.PlanID)
		if err != nil {
			return nil, err
		}
		return &koewire.PlanArchiveResult{Plan: Summary(&rec)}, nil
	})
	rpc.Handle(reg, koewire.RPCPlanDelete, func(c rpc.Call, p *koewire.PlanDeleteParams) (*koewire.PlanDeleteResult, error) {
		if err := uuidParam("plan_id", p.PlanID); err != nil {
			return nil, err
		}
		rec, err := s.Delete(UserActor(c.Principal), p.PlanID)
		if err != nil {
			return nil, err
		}
		return &koewire.PlanDeleteResult{PlanID: rec.Plan.ID}, nil
	})
}
