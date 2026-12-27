// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"slices"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/wire/koewire"
)

// FoldersOverlap: equal, or one inside the other.
func FoldersOverlap(a, b string) bool {
	return a == b || platform.Within(b, a) || platform.Within(a, b)
}

// Folders are the folders the plan works in, by what it is made of
// (planModel.folders), resolved like the agents' working directory, symlinks
// resolved. A plan whose project is gone has none.
func (s *Service) Folders(p *koewire.Plan) []string {
	project, ok := s.projects.Project(p.ProjectID)
	if !ok {
		return nil
	}
	var out []string
	for _, dir := range (stepModel{}).folders(p, project) {
		out = append(out, folderkey.Resolved(dir))
	}
	return out
}

// Overlaps are the other plans of the project that include admits and work
// in folders overlapping r's, each with its overlapping folders, once each
// and sorted, newest plan first.
func (s *Service) Overlaps(r *Record, include func(*koewire.Plan) bool) []koewire.PlanFolderOverlap {
	mine := s.Folders(&r.Plan)
	out := []koewire.PlanFolderOverlap{}
	if len(mine) == 0 {
		return out
	}
	for _, other := range s.store.List(r.Plan.ProjectID) {
		o := &other.Plan
		if o.ID == r.Plan.ID || !include(o) {
			continue
		}
		var shared []string
		for _, theirs := range s.Folders(o) {
			if !slices.Contains(shared, theirs) && slices.ContainsFunc(mine, func(m string) bool { return FoldersOverlap(m, theirs) }) {
				shared = append(shared, theirs)
			}
		}
		if len(shared) == 0 {
			continue
		}
		slices.Sort(shared)
		out = append(out, koewire.PlanFolderOverlap{PlanID: o.ID, Number: o.Number, Title: o.Title, Status: o.Status, Folders: shared})
	}
	return out
}
