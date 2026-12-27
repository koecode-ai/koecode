// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"strings"
	"unicode"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// The engine's one resolver of a message's recipient, shared by the
// messages between sessions, Koe's following and the MCP tools.

// RecipientProjects gives a project by id: the name of a session's project, for
// the form project/name.
type RecipientProjects interface {
	Project(id string) (koewire.Project, bool)
}

// RecipientCandidate is one of the sessions an ambiguous recipient names.
type RecipientCandidate struct {
	ID   string
	Name string
	// Project is the name of the session's project ("" outside any).
	Project string
	// Address is how to name it alone: project/name when that names no
	// other session, else its id.
	Address string
}

// RecipientResolution is what a recipient names among the engine's sessions.
type RecipientResolution struct {
	// Session is the one session it names (Found).
	Session koewire.Session
	Found   bool
	// Candidates are the sessions it names when it names more than one:
	// the engine never picks one.
	Candidates []RecipientCandidate
}

// ResolveRecipient is the engine's one resolver of a recipient: a session's id, its
// exact name (case-insensitive), or project/name. A leading "@" is
// ignored. A recipient that names two or more sessions resolves to none,
// with every candidate and the form that names it alone.
func ResolveRecipient(sessions []koewire.Session, projects RecipientProjects, to string) RecipientResolution {
	to = strings.TrimPrefix(strings.TrimSpace(to), "@")
	if to == "" {
		return RecipientResolution{}
	}
	norm := ids.Norm(to)
	for _, s := range sessions {
		if ids.Norm(s.ID) == norm {
			return RecipientResolution{Session: s, Found: true}
		}
	}
	names := projectNames(projects)
	qualified := strings.Contains(to, "/")
	var matches []koewire.Session
	for _, s := range sessions {
		if strings.EqualFold(s.Name, to) || (qualified && strings.EqualFold(names.qualified(s), to)) {
			matches = append(matches, s)
		}
	}
	switch len(matches) {
	case 0:
		return RecipientResolution{}
	case 1:
		return RecipientResolution{Session: matches[0], Found: true}
	}
	counts := countRecipients(sessions, names)
	out := RecipientResolution{Candidates: make([]RecipientCandidate, 0, len(matches))}
	for _, s := range matches {
		c := RecipientCandidate{ID: ids.Norm(s.ID), Name: s.Name, Project: names(s), Address: counts.Address(s)}
		out.Candidates = append(out.Candidates, c)
	}
	return out
}

// projectName gives a session's project name, or "" outside a project.
type projectName func(koewire.Session) string

// Read each distinct project at most once during a resolution.
func projectNames(projects RecipientProjects) projectName {
	names := make(map[string]string)
	return func(s koewire.Session) string {
		if s.ProjectID == nil || projects == nil {
			return ""
		}
		id := *s.ProjectID
		if name, ok := names[id]; ok {
			return name
		}
		name := ""
		if p, ok := projects.Project(id); ok {
			name = p.Name
		}
		names[id] = name
		return name
	}
}

func (name projectName) qualified(s koewire.Session) string {
	if p := name(s); p != "" {
		return p + "/" + s.Name
	}
	return ""
}

// recipientKey uses the same Unicode equivalence classes as strings.EqualFold.
// Lowercasing alone would separate e.g. Greek final sigma from sigma.
func recipientKey(s string) string {
	return strings.Map(func(r rune) rune {
		// SimpleFold visits the class in ascending order, then wraps.
		for {
			next := unicode.SimpleFold(r)
			if next <= r {
				return next
			}
			r = next
		}
	}, s)
}

// RecipientCounts covers one snapshot, including sessions hidden from the caller.
type RecipientCounts struct {
	names  projectName
	counts map[string]int
}

// CountRecipients counts both forms together: a literal name may itself
// be another session's project/name.
func CountRecipients(sessions []koewire.Session, projects RecipientProjects) RecipientCounts {
	return countRecipients(sessions, projectNames(projects))
}

func countRecipients(sessions []koewire.Session, names projectName) RecipientCounts {
	counts := make(map[string]int, 2*len(sessions))
	for _, s := range sessions {
		counts[recipientKey(s.Name)]++
		if q := names.qualified(s); q != "" {
			counts[recipientKey(q)]++
		}
	}
	return RecipientCounts{names, counts}
}

// Address returns the shortest unique form, preserving the original spelling.
func (c RecipientCounts) Address(s koewire.Session) string {
	if c.counts[recipientKey(s.Name)] == 1 {
		return s.Name
	}
	if q := c.names.qualified(s); q != "" && c.counts[recipientKey(q)] == 1 {
		return q
	}
	return ids.Norm(s.ID)
}

// RecipientAddress returns the address for a single target.
func RecipientAddress(sessions []koewire.Session, projects RecipientProjects, s koewire.Session) string {
	return CountRecipients(sessions, projects).Address(s)
}
