// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"testing"

	"koecode.ai/engine/internal/gitexec"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// UseGit makes the plans run the git at path for the rest of the test,
// in place of the one the engine finds.
func UseGit(t testing.TB, path string) {
	old := gitRunner
	gitRunner = gitexec.New(gitexec.Options{LookPath: func() (string, error) { return path, nil }})
	t.Cleanup(func() { gitRunner = old })
}

// ChooseAgentsWith gives the service the agent catalogue and the agent
// settings the engine gives it, for a fixture that made it without them.
func (s *Service) ChooseAgentsWith(c provider.AgentCatalog, settings AgentSettings) {
	s.catalog, s.settings = c, settings
	s.store.chooseWith(s.agentChooser)
}

// The git helpers the tests of package plans_test use.
var (
	GitAddWorktree    = gitAddWorktree
	GitBranchExists   = gitBranchExists
	GitBringIn        = gitBringIn
	GitCommitAll      = gitCommitAll
	CommitLeftWork    = commitLeftWork
	GitConflicts      = gitConflicts
	GitCurrentBranch  = gitCurrentBranch
	GitDiscardChanges = gitDiscardChanges
	GitHasChanges     = gitHasChanges
	GitHead           = gitHead
	GitMergeLane      = gitMergeLane
	GitPark           = gitPark
	GitToplevel       = gitToplevel
)

// GitMerge is the merge of a lane into the plan branch (gitMergeLane), for
// the tests that read only whether it failed.
func GitMerge(branch, worktree, into string) error {
	_, err := gitMergeLane(branch, worktree, into)
	return err
}

// CopyBranch is the branch of the plan's working copy at a path.
var CopyBranch = copyBranch

// GitKilled is what a git that FailGit fails says.
const GitKilled = "killed past its deadline"

// MaxSaid and MaxFilesTold are the limits of what a text gives of what
// someone said and of the files it names.
const (
	MaxSaid      = maxSaid
	MaxFilesTold = maxFilesTold
)

var errGitKilled = errors.New(GitKilled)

// FailGit makes each git command of the plans for which fails answers
// true fail, as one past its deadline would, until restore runs or the
// test ends. Tests that use it must not run in parallel.
func FailGit(t testing.TB, fails func(dir string, args []string) bool) (restore func()) {
	t.Helper()
	fault := func(dir string, args []string) error {
		if fails(dir, args) {
			return errGitKilled
		}
		return nil
	}
	gitFault.Store(&fault)
	restore = func() { gitFault.Store(nil) }
	t.Cleanup(restore)
	return restore
}

// DeliverEvent hands ev to the plan's routing as the scheduler does once
// its lock is released (emit).
func (rs *RunService) DeliverEvent(ev RunEvent) { rs.deliverEvent(ev) }

// BeginLaunch records planID, of projectID, as being launched, as
// RunService.Start does between its checks and the plan saved running.
func (s *Service) BeginLaunch(planID, projectID string) (end func(), err error) {
	return s.beginLaunch(planID, projectID)
}

// SaveOwnerEvent saves fn's change to the plan and emits ev under the
// scheduler's lock, as a builder's report does, then delivers it; between
// (nil: nothing) runs after the save and before emit, under the lock.
func (rs *RunService) SaveOwnerEvent(planID string, fn func(*Record) error, between func(), ev RunEvent) error {
	rs.lock()
	_, err := rs.svc.store.Update(planID, fn)
	if err == nil {
		if between != nil {
			between()
		}
		rs.emit(ev)
	}
	rs.unlock()
	return err
}

// StepsIssue is why the steps of the plan p cannot be run as they are, nil
// when they can: what a launch and every change of a launched plan check
// (stepsIssue).
func StepsIssue(p *koewire.Plan) error {
	if issue := stepsIssue(p); issue != nil {
		return issue
	}
	return nil
}

// DecisionLines is the decision d as the plan's document gives it
// (decisionLines).
func DecisionLines(d Decision) []string { return decisionLines(d) }

// Numbered is the one form of a unit's name.
func Numbered(number int64, title string) string { return numbered(number, title) }

// CopiesOnBranch is the rule of a completed plan's working copies and
// their branches, as its integration asks it.
func CopiesOnBranch(run *koewire.PlanRunInfo) error { return copiesOnBranch(run) }

var MarkStarting = (*RunService).setStarting
