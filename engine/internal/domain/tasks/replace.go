// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tasks

import (
	"slices"

	"koecode.ai/engine/internal/wire/koewire"
)

// Dir is the store's folder.
func (s *Store) Dir() string { return s.cfg.Dir }

// ScopeOfFile is the scope a list file holds: <UUID>.json for a project's,
// session-<UUID>.json for a session's; false for any other name.
func ScopeOfFile(name string) (Scope, bool) { return scopeOfFile(name) }

// Count is how many tasks sc's list has.
func (s *Store) Count(sc Scope) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.tasksLocked(sc))
}

// AppendNew puts tasks at the end of sc's list, skipping those whose id
// the store already has (in any scope, or earlier in tasks), and says how
// many it added. A connected client sees each newly imported task.
func (s *Store) AppendNew(sc Scope, tasks []koewire.Task) (int, error) {
	sc, err := sc.valid()
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	have := map[string]bool{}
	for _, f := range s.scopes {
		f.View(func(v *fileFormat) {
			for _, t := range v.Tasks {
				have[t.ID] = true
			}
		})
	}
	var add []koewire.Task
	for _, t := range tasks {
		if have[t.ID] {
			continue
		}
		have[t.ID] = true
		add = append(add, t)
	}
	if len(add) == 0 {
		return 0, nil
	}
	list := append(s.tasksLocked(sc), add...)
	if err := s.saveLocked(sc, list); err != nil {
		return 0, err
	}
	for _, task := range add {
		s.publishUpsert(sc, list, task)
	}
	return len(add), nil
}

// MoveToProject puts the tasks of session sessionID's own list, the one of a
// session without a project, at the end of project projectID's, and says how
// many. Those without an area get area, the session's. The project's list is
// saved first: cut short, a repeat finishes it without doubling a task.
func (s *Store) MoveToProject(sessionID, projectID string, area *string) (int, error) {
	from, err := SessionScope(sessionID).valid()
	if err != nil {
		return 0, err
	}
	to, err := ProjectScope(projectID).valid()
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	moving := s.tasksLocked(from)
	if len(moving) == 0 {
		return 0, nil
	}
	list := s.tasksLocked(to)
	have := map[string]bool{}
	for _, t := range list {
		have[t.ID] = true
	}
	var added []koewire.Task
	gone := make([]string, 0, len(moving))
	for _, t := range moving {
		gone = append(gone, t.ID)
		if have[t.ID] {
			continue
		}
		if t.Area == nil {
			t.Area = area
		}
		added = append(added, t)
	}
	list = append(list, added...)
	if err := s.saveLocked(to, list); err != nil {
		return 0, err
	}
	if err := s.saveLocked(from, []koewire.Task{}); err != nil {
		return 0, err
	}
	s.publish(from, &koewire.TaskRemoved{Scope: from.Kind, ScopeID: from.ID, TaskIDs: gone, Finished: finishedByArea(nil)})
	for _, t := range added {
		s.publishUpsert(to, list, t)
	}
	return len(added), nil
}

// ReplaceList makes tasks sc's list (without those another scope, or an
// earlier one of tasks, has the id of), publishes what changed for a
// reader of the old list (task.removed, task.upsert, task.reordered),
// and says how many the list has.
func (s *Store) ReplaceList(sc Scope, tasks []koewire.Task) (int, error) {
	sc, err := sc.valid()
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	elsewhere := map[string]bool{}
	for other, f := range s.scopes {
		if other == sc {
			continue
		}
		f.View(func(v *fileFormat) {
			for _, t := range v.Tasks {
				elsewhere[t.ID] = true
			}
		})
	}
	list := make([]koewire.Task, 0, len(tasks))
	seen := map[string]bool{}
	for _, t := range tasks {
		if elsewhere[t.ID] || seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		list = append(list, t)
	}
	old := s.tasksLocked(sc)
	if slices.EqualFunc(old, list, equalTask) {
		return len(list), nil
	}
	if err := s.saveLocked(sc, list); err != nil {
		return 0, err
	}
	before := map[string]koewire.Task{}
	removed := []string{}
	for _, t := range old {
		before[t.ID] = t
		if !seen[t.ID] {
			removed = append(removed, t.ID)
		}
	}
	if len(removed) > 0 {
		s.publish(sc, &koewire.TaskRemoved{Scope: sc.Kind, ScopeID: sc.ID, TaskIDs: removed, Finished: finishedByArea(list)})
	}
	for _, t := range list {
		if prev, had := before[t.ID]; !had || !equalTask(prev, t) {
			s.publishUpsert(sc, list, t)
		}
	}
	if !slices.Equal(openIDs(list), openIDs(old)) {
		s.publishOrder(sc, list)
	}
	return len(list), nil
}
