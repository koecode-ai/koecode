// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"path/filepath"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/wire/koewire"
)

var ErrMainSession = errors.New("session: choose another main session before deleting or moving this one")

func (reg *Registry) isMain(id string) bool {
	for _, p := range reg.Projects {
		if p.MainSessionID != nil && sameID(*p.MainSessionID, id) {
			return true
		}
	}
	return false
}

// A legacy project may have no pointer, or one pointing outside the project.
// Only an unambiguous match at the root can take the role automatically.
func (m *Manager) ensureMain(reg *Registry, p *koewire.Project) (created string, err error) {
	root := ""
	if p.RootDirectory != nil {
		root = *p.RootDirectory
	}
	var matches []string
	for _, r := range reg.Sessions {
		s := r.Session
		if s.ProjectID == nil || !sameID(*s.ProjectID, p.ID) || s.IsOrchestrator {
			continue
		}
		if root == "" {
			root = s.FullPath
			if root != "" {
				p.RootDirectory = new(root)
			}
		}
		if p.MainSessionID != nil && sameID(*p.MainSessionID, s.ID) {
			return "", nil
		}
		if s.Name == p.Name && filepath.Clean(s.FullPath) == filepath.Clean(root) && (s.Kind == "" || s.Kind == koewire.SessionKindAgent) {
			matches = append(matches, s.ID)
		}
	}
	p.MainSessionID = nil
	if root == "" {
		return "", nil
	}
	if len(matches) == 1 {
		p.MainSessionID = &matches[0]
		return "", nil
	}
	if err := isDir(root); err != nil {
		m.cfg.Log.Warn("cannot restore main session", "project", p.ID, "err", err)
		return "", nil
	}
	rec, err := m.mainRecord(m.life, CreateRequest{Name: p.Name, Cwd: root, ProjectID: p.ID, NoStart: true}, projectDefaultOf(*p))
	if err != nil {
		return "", err
	}
	if err := reg.putSession(rec, m.cfg.Now().UTC()); err != nil {
		return "", err
	}
	p.MainSessionID = new(rec.ID())
	return rec.ID(), nil
}

func (m *Manager) restoreMains() error {
	return m.store.Update(func(reg *Registry) error {
		changed := false
		for i := range reg.Projects {
			p := &reg.Projects[i]
			before := *p
			if _, err := m.ensureMain(reg, p); err != nil {
				m.cfg.Log.Warn("cannot restore main session", "project", p.ID, "err", err)
			}
			changed = changed || !equalJSON(before, *p)
		}
		if !changed {
			return jsonfile.ErrUnchanged
		}
		return nil
	})
}

// The first session of a rootless project supplies its folder.
func (m *Manager) firstFolder(projectID, path string) error {
	if projectID == "" || path == "" {
		return nil
	}
	p, ok := m.Project(projectID)
	if !ok || p.RootDirectory != nil && *p.RootDirectory != "" {
		return nil
	}
	return m.UpdateProject(projectID, func(p *koewire.Project) {
		if p.RootDirectory == nil || *p.RootDirectory == "" {
			p.RootDirectory = &path
		}
	})
}
