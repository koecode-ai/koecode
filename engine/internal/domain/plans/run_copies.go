// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"sync"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/wire/koewire"
)

// The working copies of the launched plans, as the run service keeps them
// for whoever schedules a plan: a copy (a plan worktree or a lane) is held
// while git works in it between two agents, reserved while an agent is
// about to start in it, merged into its plan worktree one at a time, and
// made when the plan's workspace lacks it. git itself is in git.go and
// workspace.go; here is who may touch a copy and when. Everything is under
// rs.mu, and git runs outside it.

// hold marks paths as having git work in flight: nothing else starts there
// until release. Counted, so two holders of one copy do not release each
// other's. The caller holds rs.mu.
func (rs *RunService) hold(paths ...string) {
	for _, p := range paths {
		rs.busy[p]++
	}
}

// release ends a hold of paths. The caller holds rs.mu.
func (rs *RunService) release(paths ...string) {
	for _, p := range paths {
		if rs.busy[p] <= 1 {
			delete(rs.busy, p)
		} else {
			rs.busy[p]--
		}
	}
}

// copyHeld says git works in the copy at path, or an agent is about to start
// there. The caller holds rs.mu.
func (rs *RunService) copyHeld(path string) bool { return rs.busy[path] > 0 }

// reserve holds the copy at wt for an agent of projectID that is about to
// start in it, once the git that prepares it ends: from now it takes an
// agent slot of its project and of the engine, and its build counts on
// its disk. The caller holds rs.mu.
func (rs *RunService) reserve(wt, projectID string) {
	rs.preparing[wt] = projectID
	rs.hold(wt)
}

// unreserve ends reserve: the agent is launched (it holds its copy
// itself, as a running job) or will not be. The caller holds rs.mu.
func (rs *RunService) unreserve(wt string) {
	delete(rs.preparing, wt)
	rs.release(wt)
}

// mergeLane merges the lane's branch into its plan worktree, which is on
// the plan branch into, for unitID, the unit of the plan whose work it
// delivers (AgentJob.Unit). git runs outside
// the lock, which the caller holds and gets back, one merge at a time per
// plan worktree, with the lane and the plan worktree held meanwhile. The
// plan counts as merging until the caller
// runs recorded, once what the merge decided is saved: a skip or an abort
// that comes meanwhile waits for it (waitMerges), so it never closes the
// unit, or the plan, behind a merge already made. brought says the merge
// brought commits the plan branch lacked (gitMergeLane).
func (rs *RunService) mergeLane(planID, unitID string, lane koewire.PlanLane, into string) (recorded func(), brought bool, failure error) {
	rs.merging[unitID] = planID
	recorded = func() {
		delete(rs.merging, unitID)
		rs.mergeDone.Broadcast()
	}
	rs.hold(lane.Path, lane.IntegrationPath)
	mu := rs.mergeLocks[lane.IntegrationPath]
	if mu == nil {
		mu = &sync.Mutex{}
		rs.mergeLocks[lane.IntegrationPath] = mu
	}
	rs.unlock()
	mu.Lock()
	brought, failure = gitMergeLane(lane.Branch, lane.IntegrationPath, into)
	mu.Unlock()
	rs.lock()
	rs.release(lane.Path, lane.IntegrationPath)
	return recorded, brought, failure
}

// waitMerges waits, under rs.mu, until no lane of the plan is being merged
// into its plan branch.
func (rs *RunService) waitMerges(planID string) {
	for rs.mergingIn(planID) {
		rs.mergeDone.Wait()
	}
}

func (rs *RunService) mergingIn(planID string) bool {
	for _, p := range rs.merging {
		if p == planID {
			return true
		}
	}
	return false
}

// extending says the plan's workspace is being extended (extendWorkspace).
// The caller holds rs.mu.
func (rs *RunService) extending(planID string) bool { return rs.providing[planID] }

// extendWorkspace makes the working copies layout adds to the plan's
// workspace run, and records them in the plan. git runs outside the lock,
// and the plan counts as moving meanwhile (settle). When they cannot be
// made, failed hears why, under the lock; when the plan was aborted,
// archived or deleted meanwhile, what was made is undone. The loop moves on
// either way. The caller holds rs.mu.
func (rs *RunService) extendWorkspace(planID string, run *koewire.PlanRunInfo, layout WorkspaceLayout, failed func(error)) {
	extended := jsonfile.Clone(*run)
	rs.providing[planID] = true
	rs.async(func() {
		added, err := ExtendWorkspace(&extended, layout, rs.log.With("plan", planID))
		rs.lock()
		defer rs.unlock()
		delete(rs.providing, planID)
		defer rs.pump(planID)
		if err != nil {
			rs.log.Warn("plan working copies not made", "plan", planID, "err", err)
			failed(err)
			return
		}
		if _, err := rs.svc.store.Update(planID, func(r *Record) error {
			if r.Plan.Run == nil || !HoldsFolders(r.Plan.Status) {
				return errJobGone
			}
			for id := range added.ComponentWorktrees {
				if r.Plan.Run.ComponentWorktrees[id] != "" {
					return errJobGone
				}
			}
			AddWorkspace(r.Plan.Run, added)
			return nil
		}); err != nil {
			// Aborted, archived or deleted meanwhile: what was made goes.
			rs.log.Info("plan working copies not recorded", "plan", planID, "err", err)
			logLeftovers(rs.log, "unrecorded working copies: left in place", UndoWorkspace(added), "plan", planID)
			return
		}
		rs.log.Info("plan working copies made", "plan", planID, "copies", len(added.ComponentWorktrees))
	})
}
