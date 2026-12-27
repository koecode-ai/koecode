// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package voicevocab

import (
	"cmp"
	"slices"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// KoeNames is the most names of sessions and projects Koe's session gets:
// each hotword also pulls ordinary speech towards it, and a few dozen names
// cover what one says to Koe.
const KoeNames = 60

// ForProject is the vocabulary of the sessions of project: its name, its
// sessions' names (those of sessions whose project it is, in the order
// given), the folders of its root folder, its knowledge and its context.
// Every session of a project has the same one: the rule does not use a
// session's own name. A project the engine does not know is passed with
// only its id, and gives the vocabulary of its sessions without its name.
func ForProject(project koewire.Project, sessions []koewire.Session, folders []string, knowledge []koewire.KnowledgeEntry) Vocabulary {
	src := Sources{ProjectName: project.Name, RepoNames: folders}
	for _, s := range sessions {
		if s.ProjectID != nil && *s.ProjectID == project.ID {
			src.SessionNames = append(src.SessionNames, s.Name)
		}
	}
	for _, e := range knowledge {
		src.Knowledge = append(src.Knowledge, Knowledge{Title: e.Title, Description: e.Description, Tags: e.Tags})
	}
	if project.Context != nil {
		src.Context = *project.Context
	}
	return Compute(src)
}

// ForKoe is the vocabulary of Koe's session, which works across the
// engine: the names of what it opens and hands work to («abre la sesión
// Motor», «pásale a Escritorio»), the engine's sessions in the sidebar's
// order (sort_order, ties in the order given) without Koe's own, and then
// the projects in the order given, at most KoeNames names in all. No
// folders, knowledge or context: Koe works across projects.
func ForKoe(sessions []koewire.Session, projects []koewire.Project) Vocabulary {
	others := slices.DeleteFunc(slices.Clone(sessions), session.IsKoe)
	slices.SortStableFunc(others, func(a, b koewire.Session) int { return cmp.Compare(a.SortOrder, b.SortOrder) })
	src := Sources{}
	for _, s := range others {
		if len(src.SessionNames) == KoeNames {
			break
		}
		src.SessionNames = append(src.SessionNames, s.Name)
	}
	for _, p := range projects {
		if len(src.SessionNames)+len(src.ProjectNames) == KoeNames {
			break
		}
		src.ProjectNames = append(src.ProjectNames, p.Name)
	}
	return Compute(src)
}

// NoProject is the vocabulary of a session outside any project that is not
// Koe's: only the names said in any session, «Koe» and «KoeCode». Never
// empty: the user's first test with Koe heard «coe code».
func NoProject() Vocabulary { return Compute(Sources{}) }

// Folders are the folder names among the root folder's entries, as the
// vocabulary takes them.
func Folders(entries []koewire.FileEntry) []string {
	var names []string
	for _, e := range entries {
		if e.IsDir {
			names = append(names, e.Name)
		}
	}
	return names
}

// Equal reports whether a and b are the same vocabulary, spelling
// included.
func Equal(a, b Vocabulary) bool {
	return slices.Equal(a.Terms, b.Terms) && slices.Equal(a.Boosted, b.Boosted)
}
