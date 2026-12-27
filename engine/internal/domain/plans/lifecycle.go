// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// The lifecycle of a launched plan: pause, resume, abort and the detection of
// its integration.

// Pause pauses a running plan: agents already running finish their step and
// nothing new starts.
func (rs *RunService) Pause(planID string) (Record, error) {
	rs.lock()
	defer rs.unlock()
	planID = ids.Norm(planID)
	rec, err := rs.svc.store.Update(planID, func(r *Record) error {
		if s := r.Plan.Status; s != koewire.PlanStatusRunning && s != koewire.PlanStatusNeedsAttention {
			return rpc.New(koewire.RPCErrorCodeConflict, "only a running plan can be paused")
		}
		r.Plan.Status = koewire.PlanStatusPaused
		return nil
	})
	if err == nil {
		rs.forgetLoad(planID)
	}
	return rec, err
}

// ResumePlan resumes a paused plan.
func (rs *RunService) ResumePlan(planID string) (Record, error) {
	return rs.ResumeAs(planID, Actor{})
}

// ResumeAs is ResumePlan by actor, who closes the plan's low-disk item.
// A plan held by a usage limit has the limit checked again
// (retryUsageHolds), running or paused.
func (rs *RunService) ResumeAs(planID string, actor Actor) (Record, error) {
	rs.lock()
	defer rs.unlock()
	planID = ids.Norm(planID)
	if rec, retried := rs.retryUsageHolds(planID); retried {
		return rs.svc.store.latest(planID, rec), nil
	}
	saved, err := rs.svc.store.Update(planID, func(r *Record) error {
		if r.Plan.Status != koewire.PlanStatusPaused {
			return rpc.New(koewire.RPCErrorCodeConflict, "only a paused plan can be resumed")
		}
		r.Plan.Status = koewire.PlanStatusRunning
		r.DiskPausedAt = 0
		return nil
	})
	if err != nil {
		return Record{}, err
	}
	rs.steps.resumed(&saved)
	rs.pumpIfRunning(planID)
	return rs.svc.store.latest(planID, saved), nil
}

// Abort closes a launched plan: its agents are stopped (SIGTERM to their
// process groups and their descendants', SIGKILL 10 s later) and the branch
// and worktrees stay for the user to inspect.
func (rs *RunService) Abort(planID string) (Record, error) {
	return rs.AbortAs(planID, Actor{})
}

// AbortAs is Abort by actor, who closes every inbox item of the plan.
func (rs *RunService) AbortAs(planID string, actor Actor) (Record, error) {
	rs.lock()
	defer rs.unlock()
	planID = ids.Norm(planID)
	rs.waitMerges(planID)
	saved, err := rs.svc.store.Update(planID, func(r *Record) error {
		switch r.Plan.Status {
		case koewire.PlanStatusRunning, koewire.PlanStatusPaused, koewire.PlanStatusNeedsAttention:
		default:
			return rpc.New(koewire.RPCErrorCodeConflict, "only a launched plan can be aborted")
		}
		r.Plan.Status = koewire.PlanStatusAborted
		r.Plan.FinishedAt = new(rs.now())
		r.DiskPausedAt = 0
		return nil
	})
	if err != nil {
		return Record{}, err
	}
	for id, j := range rs.runs {
		if j.job.PlanID == planID {
			rs.cancel(id)
		}
	}
	rs.log.Info("plan aborted", "plan", planID)
	rs.dropBuildsWhenIdle(planID)
	rs.aborted(&saved)
	return saved, nil
}

// markIntegrated marks the plan merged, how it came to be so with it, and
// removes its workspace: it returns once the workspace is gone, with what
// the removal left kept in the plan (removeWorkspace), so whoever
// integrated it is answered what was removed and what was not. Its callers
// have checked, outside the lock, that every working copy of the plan is
// on the plan branch (copiesOnBranch).
func (rs *RunService) markIntegrated(planID string, how Integrated) (Record, error) {
	saved, err := rs.saveIntegrated(planID, how)
	if err != nil {
		return Record{}, err
	}
	rs.log.Info("plan integrated", "plan", planID, "number", saved.Plan.Number, "how", how.How)
	return rs.removeWorkspace(saved), nil
}

// saveIntegrated saves the completed plan as merged, with how it came to
// be so.
func (rs *RunService) saveIntegrated(planID string, how Integrated) (Record, error) {
	rs.lock()
	defer rs.unlock()
	return rs.svc.store.Update(planID, func(r *Record) error {
		if r.Plan.Status != koewire.PlanStatusCompleted {
			return errNotCompleted()
		}
		r.Plan.Status = koewire.PlanStatusMerged
		how.At = rs.now()
		r.Integrated = &how
		return nil
	})
}

// retired: the plan was archived or deleted by actor (Service.Archive,
// Delete); its workspace goes, as on integration, in the background.
func (rs *RunService) retired(rec Record, actor Actor) {
	rs.async(func() { rs.removeWorkspace(rec) })
}

// removeWorkspace removes the workspace of the plan rec, which is merged,
// archived or deleted, logs what it parked and what it left, and keeps
// what it left in the file of a plan that says how it was integrated
// (Integrated.Left): what the plan says was removed with it is what was. A
// later removal, when the merged plan is archived, keeps what is left
// then. It returns the plan as it is saved after it, and, when that save
// fails, the plan as it was with what was left on it: the answer says what
// stays either way. It runs git and removes folders: outside the service's
// lock.
func (rs *RunService) removeWorkspace(rec Record) Record {
	if rec.Plan.Run == nil {
		return rec
	}
	planID := rec.Plan.ID
	left, parked := RemoveWorkspace(*rec.Plan.Run, rs.cfg.SessionIn, LeftoverRefPrefix(&rec.Plan))
	for _, p := range parked {
		rs.log.Info("plan workspace: uncommitted changes parked", "plan", planID, "path", p.Path, "ref", p.Ref)
	}
	logLeftovers(rs.log, "plan workspace: left in place", left, "plan", planID)
	var stays []LeftFolder
	for _, l := range left {
		stays = append(stays, LeftFolder{Path: l.Path, Why: oneLine(l.Err.Error(), leftWhyLimit)})
	}
	saved, err := rs.svc.store.Update(planID, func(r *Record) error {
		if r.Integrated != nil {
			r.Integrated.Left = stays
		}
		return nil
	})
	if err != nil {
		// It was not kept: a deleted plan has no file to keep it in, and a save
		// can fail. Whoever asked is answered what was left all the same, on
		// the plan as it was read: it is so whether the file says it or not,
		// and without it the answer would say that everything was removed.
		if rec.Integrated != nil {
			how := *rec.Integrated
			how.Left = stays
			rec.Integrated = &how
		}
		return rec
	}
	return saved
}

// planRefs is where the refs of the plan p are, in its repositories: what
// the engine sets aside of it, each under a name of its own.
func planRefs(p *koewire.Plan) string {
	return fmt.Sprintf("refs/koecode/plan-%d-%s/", p.Number, strings.ToLower(id8(p.ID)))
}

// LeftoverRefPrefix is where what a plan's worktrees held uncommitted when
// they were removed is parked, one ref per worktree.
func LeftoverRefPrefix(p *koewire.Plan) string { return planRefs(p) + "leftover-" }

// Parked is a worktree's uncommitted work parked under Ref before the
// worktree at Path was removed.
type Parked struct {
	Path string
	Ref  string
}

// RemoveWorkspace removes a plan's worktrees, lanes, builds and branches
// (integrated, archived or deleted); a branch with work not integrated is
// kept (git branch -d). A worktree an engine session is open in (sessionIn,
// nil: none), whose uncommitted changes cannot be parked, or that git
// cannot remove is kept with its branch; what a worktree removed held
// uncommitted is parked first under parkPrefix + its folder's name. It
// returns each path it left with its reason, and what it parked.
func RemoveWorkspace(run koewire.PlanRunInfo, sessionIn func(dir string) bool, parkPrefix string) (left []Leftover, parked []Parked) {
	remove := func(repo, path string) bool {
		if sessionIn != nil && sessionIn(path) {
			left = append(left, Leftover{Path: path, Err: errors.New("a session is open in it")})
			return false
		}
		if _, err := os.Stat(path); err == nil && parkPrefix != "" {
			ref := parkPrefix + filepath.Base(path)
			sha, err := gitPark(path, ref, "Left uncommitted in "+path+" when the plan's workspace was removed")
			if err != nil {
				left = append(left, Leftover{Path: path, Err: fmt.Errorf("its uncommitted changes could not be parked: %w", err)})
				return false
			}
			if sha != "" {
				parked = append(parked, Parked{Path: path, Ref: ref})
			}
		}
		if err := gitRemoveWorktree(repo, path); err != nil {
			left = append(left, Leftover{Path: path, Err: err})
			return false
		}
		return true
	}
	// Lanes first: their branches are checked against the plan branch.
	whole := true
	for _, l := range run.Lanes {
		if remove(l.RepoRoot, l.Path) {
			gitDeleteBranchIfIntegrated(l.Branch, run.Branch, l.RepoRoot)
		} else {
			whole = false
		}
	}
	for _, w := range run.Worktrees {
		if remove(w.RepoRoot, w.Path) {
			gitDeleteIntegratedBranch(run.Branch, w.RepoRoot)
		} else {
			whole = false
		}
	}
	if run.BuildOutputRoot != nil && *run.BuildOutputRoot != "" {
		// The plan's folder under the worktrees' root holds both; a worktree
		// left stays as git knows it.
		folder := filepath.Dir(*run.BuildOutputRoot)
		if !whole {
			folder = *run.BuildOutputRoot
		}
		left = append(left, RemoveTree(folder)...)
	}
	return left, parked
}

// detectIntegrated marks merged every completed plan whose branch is
// already in its base branch, or gone: the user may integrate it by hand.
// Where the branch is gone the plan keeps that it was, not that its work
// was found in the user's branch (Integrated.Gone). A repository git cannot
// read (a disk not mounted) proves nothing. One with a worktree off the plan
// branch stays completed, with its workspace (copiesOnBranch): whoever
// integrates it is told why.
func (rs *RunService) detectIntegrated() {
	for _, rec := range rs.svc.store.All() {
		if rec.Plan.Status != koewire.PlanStatusCompleted || rec.Plan.Run == nil {
			continue
		}
		planID, run := rec.Plan.ID, *rec.Plan.Run
		rs.async(func() {
			found, gone := runFound(&run)
			if !found {
				return
			}
			// The same mark integrating takes, so archiving or deleting the
			// plan while this removes its workspace waits, and no second
			// removal runs beside it (startIntegrating). Nothing else is
			// integrating at the start, so the mark is free; if it were not,
			// that integration does this.
			ok, done := rs.startIntegrating(planID)
			if !ok {
				return
			}
			defer done()
			if err := copiesOnBranch(&run); err != nil {
				rs.log.Warn("integrated plan not marked merged", "plan", planID, "err", err)
				return
			}
			if _, err := rs.markIntegrated(planID, Integrated{How: IntegratedFound, Gone: gone, Kept: undelivered(&run)}); err != nil {
				rs.log.Warn("integrated plan not marked merged", "plan", planID, "err", err)
			}
		})
	}
}
