// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"errors"
	"fmt"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// ErrRunning is ReplaceProject's error when one of the project's processes
// is running: nothing was changed.
var ErrRunning = errors.New("processes: a process of the project is running")

// Running reports whether a process of the project runs (or is stopping,
// or is being started).
func (s *Service) Running(projectID string) bool {
	projectID = ids.Norm(projectID)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busyLocked(projectID)
}

// busyLocked reports whether a process of projectID (normalized) runs, is
// stopping or is being started. s.mu is held.
func (s *Service) busyLocked(projectID string) bool {
	if s.starting[projectID] > 0 {
		return true
	}
	for k, p := range s.procs {
		if k.project != projectID {
			continue
		}
		p.mu.Lock()
		alive := p.alive()
		p.mu.Unlock()
		if alive {
			return true
		}
	}
	return false
}

// HoldProject holds projectID until release is called: its processes can
// no longer be started (a conflict). While one of them runs, is stopping or
// is being started it is a conflict, «a process of project P is running»,
// and nothing is held. One check under the lock a start takes, so a start
// is either seen by the hold or refused by it.
func (s *Service) HoldProject(projectID string) (release func(), err error) {
	key := ids.Norm(projectID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busyLocked(key) {
		return nil, rpc.New(koewire.RPCErrorCodeConflict, "a process of project "+projectID+" is running")
	}
	s.held[key] = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.held, key)
	}, nil
}

// reserveStart records that a process of projectID (normalized) is being
// started, until end is called; while the project is held it is a
// conflict and nothing is recorded.
func (s *Service) reserveStart(projectID string) (end func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held[projectID] {
		return nil, errImporting(projectID)
	}
	s.starting[projectID]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.starting[projectID]--; s.starting[projectID] == 0 {
			delete(s.starting, projectID)
		}
	}, nil
}

// ReplaceProject makes defs the project's processes. A definition whose id
// another project has, or whose id or name an earlier one of defs has, is
// left out. Each process gone
// gets process.removed and each new or changed one process.upsert. When
// one of the project's processes runs it changes nothing (ErrRunning). It
// returns how many processes the project has now.
func (s *Service) ReplaceProject(projectID string, defs []Definition) (int, error) {
	projectID = ids.Norm(projectID)
	if !validID(projectID) {
		return 0, fmt.Errorf("processes: invalid project id %q", projectID)
	}
	if s.Running(projectID) {
		return 0, ErrRunning
	}
	kept, old, err := s.store.Replace(projectID, defs)
	if err != nil {
		return 0, err
	}
	keptByID := map[string]Definition{}
	for _, d := range kept {
		keptByID[d.ID] = d
	}
	for _, d := range old {
		if _, ok := keptByID[d.ID]; ok {
			continue
		}
		s.mu.Lock()
		delete(s.procs, procKey{projectID, d.ID})
		s.mu.Unlock()
		s.publish(projectID, &koewire.ProcessRemoved{ProjectID: projectID, ProcessID: d.ID})
	}
	before := map[string]Definition{}
	for _, d := range old {
		before[d.ID] = d
	}
	for _, d := range kept {
		if prev, ok := before[d.ID]; ok && sameDefinition(prev, d) {
			continue
		}
		p := s.proc(projectID, d.ID)
		p.mu.Lock()
		s.publishLocked(d, p)
		p.mu.Unlock()
	}
	return len(kept), nil
}

// sameDefinition reports whether a and b define the same process.
func sameDefinition(a, b Definition) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Command == b.Command && a.Folder == b.Folder &&
		a.URL == b.URL && a.CreatedAt.Equal(b.CreatedAt)
}
