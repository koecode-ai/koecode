// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"strings"

	"koecode.ai/engine/internal/wire/koewire"
)

// How a plan came to be merged, as its file keeps it (Record.Integrated),
// and the one place that says it in words.

// IntegratedHow is how a plan came to be merged.
type IntegratedHow string

const (
	// IntegratedByEngine: the engine brought the plan branch into the user's
	// branches (integrate_plan, plan.integrate).
	IntegratedByEngine IntegratedHow = "engine"
	// IntegratedByHand: someone marked it integrated (integrate_plan's
	// by_hand). The engine integrated nothing of it and did not look where
	// its work is.
	IntegratedByHand IntegratedHow = "by_hand"
	// IntegratedFound: the engine found, at its start, the plan branch in
	// every base branch, or gone (Integrated.Gone).
	IntegratedFound IntegratedHow = "found"
)

// Integrated is how a merged plan came to be so. A plan merged by an engine
// that did not keep it has none.
type Integrated struct {
	// At is when, in milliseconds since 1970-01-01 UTC.
	At  int64         `json:"at"`
	How IntegratedHow `json:"how"`
	// By is who asked for it, when whoever called said who they are; never
	// of a plan the engine found integrated.
	By *Decider `json:"by,omitempty"`
	// Kept are the branches of the plan's working copies that stay in the
	// repository once its workspace is removed (undelivered).
	Kept []string `json:"kept,omitempty"`
	// Gone are the repositories that had no plan branch any more when the plan
	// was integrated or taken for integrated: when the engine integrated it
	// (IntegratedByEngine) or found it integrated at its start
	// (IntegratedFound). The engine brought none of the work there into the
	// user's branch and did not see it there: a branch deleted before it was
	// merged takes its work with it.
	Gone []string `json:"gone,omitempty"`
	// Left is what stayed of the plan's workspace when it was removed, each
	// with why (RunService.removeWorkspace): a worktree an engine session is
	// open in, one git could not remove. None when it all went.
	Left []LeftFolder `json:"left,omitempty"`
}

// LeftFolder is a folder of a plan's workspace that its removal left, and
// why, on one line.
type LeftFolder struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// leftWhyLimit is how much of the reason a folder was left is kept: git's
// own words, which may run long.
const leftWhyLimit = 300

// undelivered are the branches of the run's working copies whose commits
// are not in the plan branch: the work of a step that was skipped
// after something was committed in its copy, which was never delivered.
// Removing the plan's workspace keeps them, by the same question to git
// (RemoveWorkspace, gitIsIntegrated): work nobody delivered is not the
// engine's to delete. It is read before the workspace goes, to say it.
func undelivered(run *koewire.PlanRunInfo) []string {
	var out []string
	for _, l := range run.Lanes {
		if gitBranchExists(l.Branch, l.RepoRoot) && !gitIsIntegrated(l.Branch, run.Branch, l.RepoRoot) {
			out = append(out, l.Branch)
		}
	}
	return out
}

// keptWords says which branches of the plan's working copies stayed, and
// why; "" when none did.
func keptWords(kept []string) string {
	const why = " never merged into the plan branch (the work of a step that was skipped), so it is not in the user's branch, " +
		"and the engine does not delete work that was not delivered. "
	switch len(kept) {
	case 0:
		return ""
	case 1:
		return " The branch " + kept[0] + ", of one of its working copies, stays in the repository: what was committed on it was" + why +
			"Delete it when it is not wanted."
	}
	return " These branches of its working copies stay in the repository: " + strings.Join(kept, ", ") + ". What was committed on them was" + why +
		"Delete them when they are not wanted."
}

// IntegratedNote is what whoever integrated the plan, or marked it
// integrated, is answered: how it is integrated, what was removed and what
// stays (integratedWords), the words the plan's document gives too.
func (r *Record) IntegratedNote() string { return r.integratedWords() }

// integratedWords says of the merged plan r how it came to be integrated,
// what was removed with it and what stays: the one wording of it, for a
// plan of any model. Only a plan the engine integrated, or found
// integrated, is said to have its work in the user's branch; of one marked
// by hand the engine knows only who marked it, and of one whose branch was
// gone when the engine started, only that it was gone, and from where.
// What the removal of its workspace left is said in place of that it all
// went (leftWords), and a branch of a working copy that stays is named,
// with why (keptWords).
func (r *Record) integratedWords() string {
	const (
		copies  = "its worktree, its working copies and its builds"
		removed = "its worktree, its working copies, its builds and its branch"
	)
	how := r.Integrated
	if how == nil {
		return "It is integrated, and " + copies + " were removed."
	}
	// went ends the sentence with whole, which says that all of the
	// workspace went, or, when its removal left something, with what stays
	// of all, the workspace as that sentence names it.
	went := func(whole, all, rest string) string {
		if len(how.Left) == 0 {
			return whole + rest + "."
		}
		return leftWords(all, how.Left, rest)
	}
	// Where the plan branch was gone the engine brought in nothing of its work
	// and did not see it in the user's branch, whether it integrated the plan
	// (IntegratedByEngine) or found it integrated at its start (IntegratedFound):
	// the one wording of that, which does not claim work the engine did not
	// bring in. A branch deleted before it was merged takes its work with it.
	if len(how.Gone) > 0 && how.How != IntegratedByHand {
		return "It is taken for integrated: the plan branch was no longer in " + strings.Join(how.Gone, ", ") +
			", so the engine brought none of the work there into the user's branch and cannot tell whether it reached it: " +
			"a branch deleted before it was merged takes its work with it. " +
			"In any other repository of the plan, the branch was in the user's branch" +
			went(". "+upFirst(copies)+" were removed", copies, ", and the plan branch wherever it was left") +
			keptWords(how.Kept)
	}
	words := "It is integrated: its work is in the user's branch"
	switch how.How {
	case IntegratedByHand:
		who := "It was marked"
		if how.By != nil {
			who = how.By.subject() + " marked it"
		}
		words = who + " as integrated by hand: the engine integrated nothing of it and does not know where its work is" +
			went(". "+upFirst(copies)+" were removed", copies, ", and its branch stays wherever its commits are not in the user's branch")
	case IntegratedFound:
		words = "It is integrated: the engine found its branch in the user's branch when it started" + went(", and "+removed+" were removed", removed, "")
	default:
		words += went(", and "+removed+" were removed", removed, "")
	}
	return words + keptWords(how.Kept)
}

// upFirst is s with its first letter in upper case, to start a sentence.
func upFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// leftWords ends the sentence that says how the plan was integrated and
// says that not all of its workspace, named as all, went: which folders
// stay and why, that the rest was removed (with rest, what else is true of
// it), and how what stays is removed.
func leftWords(all string, left []LeftFolder, rest string) string {
	stays := make([]string, len(left))
	for i, l := range left {
		stays[i] = l.Path + " (" + l.Why + ")"
	}
	return ". Not all of " + all + " could be removed. This stays: " + strings.Join(stays, "; ") +
		". The rest was removed" + rest + ". A worktree that stays keeps the branch checked out in it: remove it with git once nothing holds it " +
		"(git worktree remove, then git branch -d for its branch)."
}
