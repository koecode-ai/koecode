// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"sync"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// projectHolds orders the launches of a project's plans with whatever
// replaces the project (the app's import): while a project is held no plan
// of it is launched, and it is only held while none of its plans is active
// or being launched. One check under one lock, so a launch is either seen
// by the hold or refused by it.
type projectHolds struct {
	mu sync.Mutex
	// held are the projects held, by id.
	held map[string]bool
	// launching are the plans being launched (RunService.Start, from its
	// checks until the plan is saved running or the start failed), by
	// project id.
	launching map[string]map[string]bool
}

// HoldProject holds projectID until release is called: plans of it can
// no longer be launched. It is a conflict, «plan N of project P is
// active», while a plan of the project is active or being launched;
// nothing is held then.
func (s *Service) HoldProject(projectID string) (release func(), err error) {
	key := ids.Norm(projectID)
	h := &s.holds
	h.mu.Lock()
	defer h.mu.Unlock()
	for planID := range h.launching[key] {
		if r, err := s.store.Get(planID); err == nil {
			return nil, errPlanActive(r.Plan.Number, projectID)
		}
	}
	for _, r := range s.store.List(key) {
		if HoldsFolders(r.Plan.Status) {
			return nil, errPlanActive(r.Plan.Number, projectID)
		}
	}
	if h.held == nil {
		h.held = map[string]bool{}
	}
	h.held[key] = true
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.held, key)
	}, nil
}

// beginLaunch records that planID, of projectID, is being launched, until
// end is called; while projectID is held it is a conflict and nothing is
// recorded.
func (s *Service) beginLaunch(planID, projectID string) (end func(), err error) {
	projectID = ids.Norm(projectID)
	h := &s.holds
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.held[projectID] {
		return nil, rpc.New(koewire.RPCErrorCodeConflict, "project "+projectID+" is being imported from the app; launch the plan once the import is done")
	}
	if h.launching == nil {
		h.launching = map[string]map[string]bool{}
	}
	if h.launching[projectID] == nil {
		h.launching[projectID] = map[string]bool{}
	}
	h.launching[projectID][planID] = true
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.launching[projectID], planID)
		if len(h.launching[projectID]) == 0 {
			delete(h.launching, projectID)
		}
	}, nil
}

// errPlanActive is the hold's conflict.
func errPlanActive(number int64, projectID string) *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeConflict, "plan "+itoa(number)+" of project "+projectID+" is active")
}
