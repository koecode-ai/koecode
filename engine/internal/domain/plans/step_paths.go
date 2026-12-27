// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"slices"

	"koecode.ai/engine/internal/wire/koewire"
)

// A step's own files: the steps of
// a parallel step work at the same time, each in its working copy, and
// each may declare the paths that are its own (PlanStep.paths), which no
// other of them declares (workspaceIssue). When one of them is closed, what
// its copy changed is compared with what the others declared: a file of
// another's stops it (`ownership`) before its copy is delivered, for the
// plan's owner to decide. A step that declares nothing owns nothing, and
// what nobody declared is anybody's to change.

// stepPaths are the paths a step declares as its own.
type stepPaths struct {
	Number int64
	Title  string
	Paths  []string
}

// pathsBeside are the paths the steps that run in parallel with s declare
// as their own; none for a step that is not a parallel step's.
func (t StepTree) pathsBeside(s *koewire.PlanStep) []stepPaths {
	parent := t.byID[parentOf(s)]
	if parent == nil || parent.Mode != koewire.PlanStepModeParallel {
		return nil
	}
	var out []stepPaths
	for _, k := range t.kids[parent.ID] {
		if k.ID != s.ID && len(k.Paths) > 0 {
			out = append(out, stepPaths{Number: k.Number, Title: k.Title, Paths: k.Paths})
		}
	}
	return out
}

// othersFiles is what a step whose working copy changed those files is
// stopped with when some of them are another step's (others), nil when
// none is. agent says an agent did the step, so a fresh one can undo them.
func othersFiles(changed []string, others []stepPaths, agent bool) *stopCause {
	var theirs []othersChanged
	for _, o := range others {
		var files []string
		for _, f := range changed {
			if slices.ContainsFunc(o.Paths, func(p string) bool { return pathsOverlap(f, p) }) {
				files = append(files, f)
			}
		}
		if len(files) > 0 {
			theirs = append(theirs, othersChanged{Owner: o, Files: files})
		}
	}
	if len(theirs) == 0 {
		return nil
	}
	return new(stopOthersFiles(theirs, agent))
}
