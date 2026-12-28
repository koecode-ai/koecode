// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"cmp"
	"slices"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// Pump starts what can start and settles the launched plans' status.
// Called after every event of planID; cheap and idempotent.
func (rs *RunService) Pump(planID string) {
	if rs.cfg.Runner == nil {
		return
	}
	rs.lock()
	defer rs.unlock()
	rs.pump(ids.Norm(planID))
}

// pump starts what can start now. Each project has its own agent slots under
// a ceiling shared by all of them, so a slot this plan freed may start work
// in another one: every launched plan is scheduled, the one with fewest
// agents working first and planID last among equals, so no plan keeps the
// slots from a plan launched later.
func (rs *RunService) pump(planID string) {
	if rs.stopping {
		return
	}
	launched := rs.svc.store.Launched()
	turn := func(r *Record) (int, int) {
		last := 0
		if r.Plan.ID == planID {
			last = 1
		}
		return rs.agentsOfPlan(r.Plan.ID), last
	}
	slices.SortStableFunc(launched, func(a, b Record) int {
		an, al := turn(&a)
		bn, bl := turn(&b)
		if c := cmp.Compare(an, bn); c != 0 {
			return c
		}
		return cmp.Compare(al, bl)
	})
	for i := range launched {
		rs.schedule(launched[i].Plan.ID)
	}
	for i := range launched {
		rs.settle(launched[i].Plan.ID)
	}
}

func (rs *RunService) agentsOfPlan(planID string) int {
	n := 0
	for _, j := range rs.runs {
		if j.job.PlanID == planID {
			n++
		}
	}
	return n
}

// agentsWorking are the agents working, plus those
// about to start, in the plans of projectID ("" for all).
func (rs *RunService) agentsWorking(projectID string) int {
	n := 0
	for _, j := range rs.runs {
		if projectID == "" || j.projectID == projectID {
			n++
		}
	}
	for _, p := range rs.preparing {
		if projectID == "" || p == projectID {
			n++
		}
	}
	return n
}

// schedule starts what the plan can start now: its model says what
// (planner.schedule), and each launch it proposes passes the pass's
// admission first.
func (rs *RunService) schedule(planID string) {
	rec, err := rs.svc.store.Get(planID)
	if err != nil || rec.Plan.Run == nil {
		return
	}
	// An agent that could not work through no fault of its own gets no
	// job until it may answer again; the others go on (held.go).
	rs.refreshHolds(&rec)
	adm := rs.admit(&rec)
	defer adm.load.done()
	rs.steps.schedule(&rec, adm)
	rs.svc.store.setReadyReasons(planID, adm.reasons)
	if adm.paused() {
		return
	}
	if !adm.load.held {
		// While the load holds the agents back, the disk was not asked:
		// its wait, if any, stays as it was.
		adm.disk.done()
	}
}

// admission is one pass of the scheduler over a launched plan: what the
// plan's model asks before each agent it would start, in the order it
// chooses. It keeps the pass's view of the working copies in use, of the
// agent slots left, of the machine's load and of the disk (the last two
// read once, when the first agent is about to start). Under rs.mu.
type admission struct {
	busy    map[string]bool
	slots   int
	limit   koewire.PlanReadyReason
	reasons map[string]koewire.PlanReadyReason
	// An agent starts only when its build fits on the disk (disk.go): one
	// that does not waits for the agents on that disk, or pauses the plan
	// when none works there.
	disk diskCheck
	load loadCheck
}

// admit opens the pass over the plan rec. The caller holds rs.mu.
func (rs *RunService) admit(rec *Record) *admission {
	busy := map[string]bool{}
	for p := range rs.busy {
		busy[p] = true
	}
	for _, j := range rs.runs {
		busy[j.worktree] = true
	}
	project := rec.Plan.ProjectID
	total := rs.cfg.Settings.MaxAgentsTotal() - rs.agentsWorking("")
	local := rs.cfg.Settings.MaxAgentsPerProject() - rs.agentsWorking(project)
	limit := koewire.PlanReadyReasonProject
	if total < local {
		limit = koewire.PlanReadyReasonTotal
	}
	return &admission{
		busy:    busy,
		slots:   min(total, local),
		limit:   limit,
		reasons: make(map[string]koewire.PlanReadyReason),
		disk:    diskCheck{rs: rs, rec: rec},
		load:    loadCheck{rs: rs, planID: rec.Plan.ID},
	}
}

// free says no agent works, and no git, in the copy at wt, and nothing
// took it in this pass.
func (a *admission) free(wt string) bool { return !a.busy[wt] }

// take keeps the copy at wt from anything else in this pass.
func (a *admission) take(wt string) { a.busy[wt] = true }

// slot says an agent slot is left, of the plan's project and of the
// engine.
func (a *admission) slot() bool { return a.slots > 0 }

// useSlot takes a slot for the agent about to start.
func (a *admission) useSlot() { a.slots-- }

// overloaded says the agent about to start must wait for the machine's
// load (load.go).
func (a *admission) overloaded() bool { return a.load.busy() }

// fits says the build of an agent of role fits on the disk of the copy at
// wt (disk.go); what it is expected to write is claimed for it then. When
// it does not fit and no agent works on that disk, the plan is paused
// (paused), and the pass ends.
func (a *admission) fits(wt string, role AgentRole) bool { return a.disk.fits(wt, role) }

// paused says the pass paused the plan for lack of disk.
func (a *admission) paused() bool { return a.disk.paused }

// settle marks the plan completed or needing attention when nothing moves any
// more.
func (rs *RunService) settle(planID string) {
	rec, err := rs.svc.store.Get(planID)
	if err != nil || rec.Plan.Run == nil {
		return
	}
	active := rs.agentsOfPlan(planID) > 0 || rs.providing[planID]
	parking := false
	for _, p := range allWorktreePaths(rec.Plan.Run) {
		if rs.busy[p] > 0 {
			parking = true
		}
	}
	changed := false
	saved, err := rs.svc.store.Update(planID, func(r *Record) error {
		changed = rs.steps.settle(r, rs.now(), active, parking)
		return nil
	})
	if err != nil || !changed {
		return
	}
	if st := saved.Plan.Status; st == koewire.PlanStatusCompleted || st == koewire.PlanStatusNeedsAttention {
		rs.emit(RunEvent{Kind: RunFinished, PlanID: planID, Status: st})
	}
	rs.dropBuildsWhenIdle(planID)
}

func launchedPlan(r *Record) bool {
	return r.Plan.Status == koewire.PlanStatusRunning || r.Plan.Status == koewire.PlanStatusNeedsAttention
}

func laneAt(run *koewire.PlanRunInfo, path string) *koewire.PlanLane {
	for i := range run.Lanes {
		if run.Lanes[i].Path == path {
			return &run.Lanes[i]
		}
	}
	return nil
}

// copyBranch is the branch of the plan's working copy at path: its lane's,
// or the plan branch in a plan worktree; "" for a plan that is not launched.
func copyBranch(run *koewire.PlanRunInfo, path string) string {
	if run == nil {
		return ""
	}
	if lane := laneAt(run, path); lane != nil {
		return lane.Branch
	}
	return run.Branch
}

// allWorktreePaths are every working copy of the plan: plan worktrees and
// lanes.
func allWorktreePaths(run *koewire.PlanRunInfo) []string {
	var out []string
	for _, w := range run.Worktrees {
		out = append(out, w.Path)
	}
	for _, l := range run.Lanes {
		out = append(out, l.Path)
	}
	return out
}

// pumpIfRunning pumps when the service runs agents.
func (rs *RunService) pumpIfRunning(planID string) {
	if rs.cfg.Runner != nil {
		rs.pump(planID)
	}
}

// pumpLater pumps in the loop's next turn, not recursively from inside
// pump.
func (rs *RunService) pumpLater(planID string) {
	rs.async(func() { rs.Pump(planID) })
}

// ResumeAfterStart carries the launched plans on after the engine
// started: agents do not survive a restart, and each plan's model takes up
// what its own left (planner.recover). A completed plan already integrated by
// hand becomes merged.
func (rs *RunService) ResumeAfterStart() {
	rs.detectIntegrated()
	if rs.cfg.Runner == nil {
		return
	}
	// No agent of this engine runs yet: what their TMPDIRs held when it
	// stopped goes.
	rs.sweepAgentTemps()
	rs.lock()
	defer rs.unlock()
	// Every plan is recovered before the loop schedules anything: pump
	// serves all the launched plans, and one not recovered yet would have
	// its reviewer launched again before what the stopped one left is
	// discarded, and its worktree wiped under it afterwards.
	var recovered []string
	for _, rec := range rs.svc.store.All() {
		switch rec.Plan.Status {
		case koewire.PlanStatusRunning, koewire.PlanStatusNeedsAttention, koewire.PlanStatusPaused:
		default:
			continue
		}
		if rec.Plan.Run == nil {
			continue
		}
		rs.steps.recover(&rec)
		recovered = append(recovered, rec.Plan.ID)
	}
	if len(recovered) > 0 {
		rs.pump(recovered[len(recovered)-1])
	}
}
