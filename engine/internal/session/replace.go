// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"slices"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// ErrReplaceConflict is ReplaceProject's error when the replacement would
// take the engine's orchestrator: a session given has its id.
var ErrReplaceConflict = errors.New("session: a replacing session is the engine's orchestrator")

// ReplaceProject makes p and sessions the engine's copy of a project (the
// Mac app's, which appimport brings): the project is saved as p (inserted
// or replaced whole, but for an agent and a model of its own, which it keeps
// unless p brings them), every saved session of the project that is not among
// sessions is deleted, and sessions are saved as given, each in p (one with
// the same id elsewhere moves here). They are stopped; each keeps its
// AgentSessionID, so its first start resumes that conversation. An
// orchestrator among sessions is left out: a replacement never makes one.
//
// It changes nothing and returns ErrRunning when one of the project's
// sessions, or of sessions, is running, and ErrReplaceConflict when one of
// sessions has the engine's orchestrator's id. The registry is written once,
// so a failure leaves it as it was. Then it publishes project.upsert,
// session.removed for the deleted sessions and session.upsert for the rest.
// It returns the ids deleted. It stays here, not in appimport, because the
// check and the write hold the live table's lock.
func (m *Manager) ReplaceProject(p koewire.Project, sessions []Record) (removed []string, err error) {
	p.ID = ids.Norm(p.ID)
	p.Rev = 0
	if p.ID == "" {
		return nil, errors.New("session: project without id")
	}
	if p.MainSessionID != nil {
		p.MainSessionID = new(ids.Norm(*p.MainSessionID))
	}
	recs := m.importedRecords(sessions)
	keep := map[string]bool{}
	for i, r := range recs {
		recs[i].Session.ProjectID = new(p.ID)
		keep[r.ID()] = true
	}

	// No session of the project may start while the registry changes: the
	// check and the write hold the live table's lock (start takes it to
	// enter a session).
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrManagerClosed
	}
	err = m.store.Update(func(reg *Registry) error {
		removed = removed[:0]
		var kept []Record
		for _, r := range reg.Sessions {
			id := ids.Norm(r.ID())
			ofProject := r.Session.ProjectID != nil && sameID(*r.Session.ProjectID, p.ID)
			if !ofProject && !keep[id] {
				kept = append(kept, r)
				continue
			}
			if m.live[id] != nil {
				return ErrRunning
			}
			if !ofProject && reg.isMain(id) {
				return ErrMainSession
			}
			if keep[id] && r.Session.IsOrchestrator {
				return ErrReplaceConflict
			}
			if !keep[id] {
				removed = append(removed, id)
			}
		}
		for _, r := range recs {
			if m.live[r.ID()] != nil {
				return ErrRunning
			}
		}
		reg.Sessions = append(kept, recs...)
		if p.Agent == nil && p.Model == nil {
			// Set in the engine: what brings the project does not know them.
			for _, was := range reg.Projects {
				if sameID(was.ID, p.ID) {
					p.Agent, p.Model = was.Agent, was.Model
				}
			}
		}
		created, err := m.ensureMain(reg, &p)
		if err != nil {
			return err
		}
		if created != "" {
			recs = append(recs, reg.Sessions[len(reg.Sessions)-1])
		}
		reg.putProject(p)
		return nil
	})
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}

	if _, err := m.publishProject(p.ID); err != nil {
		return removed, err
	}
	for _, id := range removed {
		m.forgetSession(id)
		if err := m.koeMarks.forget(id); err != nil {
			m.cfg.Log.Warn("koe delivery marks not deleted", "session", id, "err", err)
		}
		m.removeSession(id)
	}
	m.publishImported(recs)
	return removed, nil
}

// AddImported saves new projects, each with the main session it names among
// sessions, and sessions, stopped, each in the project it brings, one of
// projects or one the engine has. The registry is written once: all of it or
// nothing, as with ErrNotFound for a project nobody has and ErrSessionExists.
// Then it publishes them. Like ReplaceProject it is appimport's.
func (m *Manager) AddImported(projects []koewire.Project, sessions []Record) error {
	recs := m.importedRecords(sessions)
	err := m.store.Update(func(reg *Registry) error {
		for _, p := range projects {
			reg.putProject(p)
		}
		for _, r := range recs {
			if !slices.ContainsFunc(reg.Projects, func(p koewire.Project) bool { return sameID(p.ID, *r.Session.ProjectID) }) {
				return ErrNotFound
			}
			if err := reg.putSession(r, r.UpdatedAt); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range projects {
		if _, err := m.publishProject(p.ID); err != nil {
			return err
		}
	}
	m.publishImported(recs)
	return nil
}

// importedRecords are sessions as the engine saves them: each once, none of them Koe, with what the app did not know.
func (m *Manager) importedRecords(sessions []Record) []Record {
	seen := map[string]bool{}
	recs := make([]Record, 0, len(sessions))
	for _, r := range sessions {
		if r.Session.IsOrchestrator {
			continue
		}
		r.Session.ID = ids.Norm(r.Session.ID)
		if r.Session.ID == "" || seen[r.Session.ID] {
			continue
		}
		seen[r.Session.ID] = true
		r.Session.Role = nil
		if r.Session.Kind == "" {
			r.Session.Kind = koewire.SessionKindAgent
		}
		if r.Session.Provider != nil && r.Session.ProviderCapabilities == nil {
			if prv, ok := m.providers[*r.Session.Provider]; ok {
				r.Session.ProviderCapabilities = slices.Clone(prv.Capabilities())
			}
		}
		if r.CreatedAt.IsZero() {
			r.CreatedAt = m.cfg.Now().UTC()
		}
		r.UpdatedAt = m.cfg.Now().UTC()
		recs = append(recs, r)
	}
	return recs
}

// publishImported sends session.upsert for the sessions just saved.
func (m *Manager) publishImported(recs []Record) {
	for _, r := range recs {
		// A replaced session's chat is the new conversation's.
		m.forgetSession(r.ID())
		saved, ok := m.store.Session(r.ID())
		if !ok {
			continue
		}
		m.upsertSession(recordSession(saved, m.planNeedsOf(saved.ID())))
	}
}

// forgetSession drops what the manager keeps in memory of a session that is
// gone or replaced: its prompts' provenance, what was typed and its chat.
func (m *Manager) forgetSession(id string) {
	m.prov.Forget(id)
	m.forgetTyped(id)
	m.chat.forget(id)
	m.forgetImages(id)
}
