// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"strings"
)

// The changes Koe's organisation tools make to saved sessions
// (update_session): a new name and another project. The rules about main
// sessions and Koe's are the tool's (internal/mcp/tools); these only keep the
// stored session and its Session in step.

// ErrOrchestratorProject is a move of Koe, to a project or to none: the
// orchestrator has none.
var ErrOrchestratorProject = errors.New("session: the orchestrator session cannot be assigned to a project")

// ErrOrchestratorName is a new name for Koe: the orchestrator is always Koe.
var ErrOrchestratorName = errors.New("session: Koe cannot be renamed")

// ErrOrchestratorDelete is a delete of Koe: every engine keeps its
// orchestrator. It can be closed, and its context cleared.
var ErrOrchestratorDelete = errors.New("session: Koe cannot be deleted; it can be closed (stop_session) or its context cleared")

// ErrNoSessionName is a blank name for a session.
var ErrNoSessionName = errors.New("session: session without name")

// RenameSession gives the saved session id the name (trimmed), saves it and
// publishes session.patch. Nothing changes when the name is the same.
// ErrNotFound for an unknown id; ErrOrchestratorName for Koe. A running agent keeps the `--name` it was
// launched with until it restarts.
func (m *Manager) RenameSession(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrNoSessionName
	}
	if m.IsOrchestrator(id) {
		return ErrOrchestratorName
	}
	var invalid error
	_, err := m.UpdateSaved(id, func(r *Record) bool {
		if r.Session.Name == name {
			return false
		}
		if invalid = CheckName(name, false); invalid != nil {
			return false
		}
		r.Session.Name = name
		return true
	})
	if err == nil {
		err = invalid
	}
	return err
}

// MoveSession puts the saved session id in the project projectID, or in none
// when projectID is empty, saves it and publishes session.patch. A session
// that joins a project from none and has no task area gets its name as its
// area. ErrNotFound for an unknown session or project; ErrOrchestratorProject
// for Koe; ErrMainSession for a project's main session, which does not leave
// it. The tasks of a session that had no project follow it (OnJoinedProject).
// That is saved after the session: when it fails, the same move again finishes
// it.
func (m *Manager) MoveSession(id, projectID string) error {
	if m.IsOrchestrator(id) {
		return ErrOrchestratorProject
	}
	var target *string
	if projectID != "" {
		p, ok := m.Project(projectID)
		if !ok {
			return ErrNotFound
		}
		target = &p.ID
	}
	_, err := m.UpdateSaved(id, func(r *Record) bool {
		cur := r.Session.ProjectID
		if cur == nil && target == nil || cur != nil && target != nil && sameID(*cur, *target) {
			return false
		}
		if cur == nil && r.Session.TaskArea == nil {
			r.Session.TaskArea = new(r.Session.Name)
		}
		r.Session.ProjectID = clonePtr(target)
		return true
	})
	if err != nil {
		return err
	}
	r, ok := m.store.Session(id)
	if target == nil || !ok {
		return nil
	}
	if fn := m.joinedProject.Load(); fn != nil {
		if err := (*fn)(r.ID(), *target, r.Session.TaskArea); err != nil {
			return err
		}
	}
	return m.firstFolder(*target, r.Session.FullPath)
}

// OnJoinedProject tells the manager what to do when a session is moved to a
// project: the task list it kept while it had none goes to the project's
// (tasks.Store.MoveToProject). It is called on every such move, also one to
// the project the session is in, so fn does nothing when there is no list.
func (m *Manager) OnJoinedProject(fn func(sessionID, projectID string, area *string) error) {
	m.joinedProject.Store(&fn)
}
