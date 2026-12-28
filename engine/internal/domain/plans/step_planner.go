// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// stepPlanner is the planner of the plans made of steps (planner.go): each
// step an agent does gets one agent, in the working copy of its nearest
// step with one of its own or in the plan's, and a step that holds others
// is closed once they are settled. What it decides it reads from the plan's
// record (step_run.go), in the Store: it keeps nothing of its own, so it
// has no state to guard and nothing to lose in a restart. Of the run
// service it uses the lock, the launch of an agent and its holds, the hold
// of a working copy while git works in it, the merge of a lane and the
// events (runHost).
//
// The working copies (workspace.go) are the plan's worktree, on the plan
// branch, and a lane off it for every step with `workspace`. One writer
// per copy: a copy with a live agent, or with git at work, starts nothing
// (the pass's admission), and the tree itself keeps two steps of one copy
// from being ready at once, since only the children of a parallel step are
// and each of them has its own. A lane is brought up to date with the plan
// branch before each agent that starts in it, and merged into the plan
// branch when its step is done. The user's checkout is only read.
type stepPlanner struct {
	// stepModel are the readings of a plan made of steps.
	stepModel
	run      runHost
	store    *Store
	projects Projects
	log      *slog.Logger
	// settings are the engine's settings of the plans' agents: their time
	// limit.
	settings Settings
	// noAttribution adds the «no AI attribution» rule to the agents'
	// system prompt (nil: never).
	noAttribution func() bool
	// stepAgents checks the agent and the model of the steps an agent
	// adds, as the service does those of whoever plans
	// (Service.checkStepAgents).
	stepAgents func(r *Record, steps []string) error
}

var _ planner = (*stepPlanner)(nil)

// newStepPlanner is the step planner of the run service rs.
func newStepPlanner(rs *RunService) *stepPlanner {
	return &stepPlanner{
		run: rs, store: rs.svc.store, projects: rs.svc.projects, log: rs.log,
		settings: rs.cfg.Settings, noAttribution: rs.cfg.DisableCommitAttribution,
		stepAgents: rs.svc.checkStepAgents,
	}
}

// stepJob is what the step planner keeps of a live agent from its launch
// (runJob.kept).
type stepJob struct {
	// conflicts are the files left in conflict when the plan branch was
	// brought into its lane.
	conflicts []string
	// again: it is not the step's first agent, and what the ones before it
	// did is in its working copy.
	again bool
	// closed: the agent before it closed the step, and left the handoff the
	// step has (StepPrivate.Closed, which this launch drops, so the agent
	// after this one does not read it of this one).
	closed bool
	// stopped: the agent before it stopped the step for its owner
	// (StepPrivate.Stopped, which this launch drops as it does Closed).
	stopped bool
}

// launchIssue: a plan made of steps is launched while it is being defined
// and uses nothing this engine cannot run yet, which is a step that plans
// others; its contracts must be ones it can run against
// (contractLaunchIssue), and its review steps ones that have a contract to
// judge (reviewLaunchIssue).
func (sp *stepPlanner) launchIssue(p *koewire.Plan) *rpc.Error {
	if p.Status != koewire.PlanStatusDrafting {
		return rpc.New(koewire.RPCErrorCodeConflict,
			"plan "+itoa(p.Number)+" is "+AppStatus(p.Status)+"; only a plan being defined can be started")
	}
	return stepsIssue(p)
}

// launched: the contracts the plan was given written are frozen from its
// launch.
func (sp *stepPlanner) launched(r *Record) { r.freezeWritten() }

// projectFolder is the folder a plan made of steps works in: the root of
// its project.
func projectFolder(project koewire.Project) (string, *rpc.Error) {
	if project.RootDirectory == nil || *project.RootDirectory == "" {
		return "", rpc.New(koewire.RPCErrorCodeInvalidParams, "project '"+project.Name+"' has no root folder: a plan made of steps works in it")
	}
	dir := platform.ExpandHome(*project.RootDirectory)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", rpc.New(koewire.RPCErrorCodeNotFound, "folder '"+dir+"' of project '"+project.Name+"' does not exist")
	}
	return dir, nil
}

// layout is the plan's worktree in the repository of its project's folder,
// and a lane for every step with a working copy of its own. The plan's own
// copy goes by the plan's id and a step's by the step's.
func (sp *stepPlanner) layout(p *koewire.Plan, project koewire.Project, root string) (WorkspaceLayout, error) {
	dir, issue := projectFolder(project)
	if issue != nil {
		return WorkspaceLayout{}, issue
	}
	what := "project '" + project.Name + "' (" + dir + ")"
	if _, ok := gitToplevel(dir); !ok {
		return WorkspaceLayout{}, rpc.New(koewire.RPCErrorCodeInvalidParams,
			"the folder of "+what+" is not in a git repository: a plan made of steps works in one")
	}
	if issue := UncommittedFolder(what, dir); issue != nil {
		return WorkspaceLayout{}, issue
	}
	layout := NewWorkspaceLayout(p, map[string]string{p.ID: dir}, root)
	layout.Lanes = map[string]bool{}
	for i := range p.Steps {
		if s := &p.Steps[i]; s.Workspace {
			layout.stepLane(s, dir, "step-"+itoa(s.Number))
		}
	}
	return layout, nil
}

// stepLane gives the step s a working copy of its own in the layout: a
// lane of the project's folder dir, with that slug.
func (layout *WorkspaceLayout) stepLane(s *koewire.PlanStep, dir, slug string) {
	layout.Directories[s.ID] = dir
	layout.Lanes[s.ID] = true
	layout.LaneSlugs[s.ID] = slug
}

// provideLanes makes the working copies of the steps that have none yet:
// those a change of the launched plan gave one (a step its agent or its
// owner added, or changed). git runs outside the lock, and the plan counts
// as moving meanwhile; nothing starts in a copy that is not made (schedule).
// A copy that cannot be made stops its step with the reason, and the answer
// to that stop tries again. What an agent added and may still go when its
// step gets a fresh agent (plannedAgain) gets no copy yet: it waits for
// that agent's step anyway, and a copy made for it would be left behind,
// with its branch, each time that agent is launched again. The caller holds
// the run lock.
func (sp *stepPlanner) provideLanes(rec *Record) {
	p := &rec.Plan
	planID := p.ID
	t := TreeOf(p)
	var missing []*koewire.PlanStep
	for i := range p.Steps {
		s := &p.Steps[i]
		if s.Workspace && s.Stop == nil && !stepSettled(s) && p.Run.ComponentWorktrees[s.ID] == "" && t.plannedAgain(s) == nil {
			missing = append(missing, s)
		}
	}
	if len(missing) == 0 || sp.run.extending(planID) {
		return
	}
	failed := func(err error) {
		for _, s := range missing {
			sp.stop(planID, s.ID, stopCopyNotMade(err))
		}
	}
	project, ok := sp.projects.Project(p.ProjectID)
	if !ok {
		failed(errors.New("the plan's project no longer exists"))
		return
	}
	dir, issue := projectFolder(project)
	if issue != nil {
		failed(issue)
		return
	}
	layout := NewWorkspaceLayout(p, map[string]string{}, "")
	layout.Base, layout.Lanes = workspaceBase(p.Run), map[string]bool{}
	for _, s := range missing {
		slug := "step-" + itoa(s.Number)
		// The number of a step that was removed is given again, and its
		// lane, when it had one, is still there.
		for _, l := range p.Run.Lanes {
			if l.Branch == p.Run.Branch+"-"+slug {
				slug += "-" + s.ID[:min(8, len(s.ID))]
			}
		}
		layout.stepLane(s, dir, slug)
	}
	sp.run.extendWorkspace(planID, p.Run, layout, failed)
}

// copyUnit is the id the working copy of the step s goes by in the plan's
// workspace: that of its nearest step with a copy of its own, itself
// included, or the plan's.
func copyUnit(p *koewire.Plan, t StepTree, s *koewire.PlanStep) string {
	for ; s != nil; s = t.byID[parentOf(s)] {
		if s.Workspace {
			return s.ID
		}
	}
	return p.ID
}

// stepLane is the lane of the step with a working copy of its own, nil for
// any other.
func stepLane(run *koewire.PlanRunInfo, s *koewire.PlanStep) *koewire.PlanLane {
	if !s.Workspace {
		return nil
	}
	for i := range run.Lanes {
		if run.Lanes[i].ComponentID == s.ID {
			return &run.Lanes[i]
		}
	}
	return nil
}

// stepRole is the role of the agent of the step s: a reviewer in a review
// step, which judges and writes nothing, and a worker in any other.
func stepRole(s *koewire.PlanStep) AgentRole {
	if s.Kind == koewire.PlanStepKindReview {
		return AgentReviewer
	}
	return AgentWorker
}

// stepAgent is the catalogue id of the agent that does the step: its own,
// or def, the default agent of the plan's project (defaultAgent).
func stepAgent(s *koewire.PlanStep, def string) string {
	if s != nil && s.Agent != nil && *s.Agent != "" {
		return *s.Agent
	}
	return def
}

// schedule is what the plan can do now, within the pass's admission:
// setting aside what a skipped step left, closing the steps whose work is
// done, and launching the agent of every step that can start or that lost
// its own. The pass ends when it paused the plan for lack of disk. The
// caller holds the run lock.
func (sp *stepPlanner) schedule(rec *Record, adm *admission) {
	p, run := &rec.Plan, rec.Plan.Run
	planID := p.ID
	t := TreeOf(p)
	sp.provideLanes(rec)
	work := stepWorkOf(rec, t)
	idle := func(s *koewire.PlanStep) bool { return len(sp.run.jobsOf(planID, s.ID)) == 0 }
	// A copy with what a skipped step left starts nothing: the next commit
	// there would take it.
	for _, s := range work.leftovers {
		wt := run.ComponentWorktrees[copyUnit(p, t, s)]
		free := adm.free(wt)
		adm.take(wt)
		if free && s.Stop == nil && idle(s) {
			sp.setAside(rec, s, wt)
		}
	}
	for _, s := range work.closing {
		wt := run.ComponentWorktrees[copyUnit(p, t, s)]
		lane := stepLane(run, s)
		if !adm.free(wt) || (lane != nil && !adm.free(lane.IntegrationPath)) || !idle(s) {
			continue
		}
		adm.take(wt)
		if lane != nil {
			adm.take(lane.IntegrationPath)
		}
		sp.closeStep(planID, s.ID, wt, t.agentStep(s), lane)
	}
	for _, s := range work.launch {
		wt := run.ComponentWorktrees[copyUnit(p, t, s)]
		wait := func(reason koewire.PlanReadyReason) {
			if s.StartedAt == nil {
				adm.reasons[s.ID] = reason
			}
		}
		if wt == "" {
			wait(koewire.PlanReadyReasonPreparing)
			continue
		}
		if !idle(s) || !adm.free(wt) {
			wait(koewire.PlanReadyReasonBusy)
			continue
		}
		if !adm.slot() {
			wait(adm.limit)
			continue
		}
		if agent := stepAgent(s, sp.run.planAgent(rec.Plan.ProjectID)); sp.run.waitsFor(agent) {
			switch sp.run.showHold(planID, s.ID, agent) {
			case koewire.PlanHoldCauseNetwork:
				wait(koewire.PlanReadyReasonNetwork)
			case koewire.PlanHoldCauseUsageLimit:
				wait(koewire.PlanReadyReasonQuota)
			case koewire.PlanHoldCauseService:
				wait(koewire.PlanReadyReasonService)
			case koewire.PlanHoldCauseCredentials:
				wait(koewire.PlanReadyReasonCredentials)
			default:
				wait(koewire.PlanReadyReasonUnavailable)
			}
			continue
		}
		if adm.overloaded() {
			wait(koewire.PlanReadyReasonLoad)
			continue
		}
		if !adm.fits(wt, stepRole(s)) {
			if adm.paused() {
				return
			}
			wait(koewire.PlanReadyReasonDisk)
			continue
		}
		adm.take(wt)
		adm.useSlot()
		sp.start(rec, s, wt, laneAt(run, wt))
	}
}

// start launches the agent of the step s in the copy at wt, which it
// reserves meanwhile. Nothing starts in a copy that is not on its branch
// (gitOnBranch): the step stops, for whatever its agent committed there
// would not be on the branch. What an earlier agent of the step left there
// (again) is dealt with first: a reviewer's is discarded and the copy put
// back on its branch (gitRestore), so each one judges the copy as the first
// found it, and in a lane any other's is
// committed (commitLeftWork), so the merge that follows never meets changes
// it would overwrite and a merge that agent had resolved is concluded with
// what it resolved; one it left in conflict stays as it is, for the next
// one. A lane is then brought up to date with the plan branch, and what
// could not be merged is the agent's to resolve; but a reviewer resolves
// nothing, so for it that merge is undone: it judges the copy without what
// the plan branch has since, and the conflict is met when the copy is
// delivered. git runs outside the lock. The caller holds the run lock.
func (sp *stepPlanner) start(rec *Record, s *koewire.PlanStep, wt string, lane *koewire.PlanLane) {
	planID, stepID, project, branch, own := rec.Plan.ID, s.ID, rec.Plan.ProjectID, rec.Plan.Run.Branch, copyBranch(rec.Plan.Run, wt)
	private := rec.stepPrivate(s.ID)
	again, closed, stopped, role, begun := s.StartedAt != nil, private.Closed, private.Stopped, stepRole(s), deref(s.StartCommit)
	unfinished := fmt.Sprintf("Plan %d #%d: %s (unfinished: its agent ended before closing the step)", rec.Plan.Number, s.Number, s.Title)
	sp.run.reserve(wt, project)
	sp.run.async(func() {
		var conflicts []string
		var err error
		switch {
		case again && role == AgentReviewer:
			err = gitRestore(wt, own, begun)
		case again && lane != nil:
			_, _, err = commitLeftWork(wt, own, unfinished)
		default:
			err = gitOnBranch(wt, own)
		}
		if err == nil && lane != nil {
			conflicts, err = gitBringIn(branch, wt, own)
			if err == nil && len(conflicts) > 0 && role == AgentReviewer {
				conflicts, err = nil, gitAbortMerge(wt)
			}
		}
		head := ""
		if err == nil {
			head, err = gitHead(wt)
		}
		sp.run.lock()
		defer sp.run.unlock()
		sp.run.unreserve(wt)
		if err != nil {
			sp.stop(planID, stepID, stopGit(wt, err))
			sp.run.pump(planID)
			return
		}
		begin := func(r *Record) error {
			s := r.Step(stepID)
			if s == nil {
				return errStepGone()
			}
			return r.beginStep(stepID, sp.run.now(), head, stepLaunch(sp.run, rec.Plan.ProjectID, s))
		}
		if _, err := sp.store.Update(planID, begin); err != nil {
			// Skipped, stopped or aborted meanwhile: nothing starts.
			sp.run.pump(planID)
			return
		}
		sp.run.launch(&runJob{
			job:     AgentJob{ID: sp.store.NewID(), Role: role, PlanID: planID, WorkStepID: stepID},
			planner: sp, projectID: project, worktree: wt, kept: stepJob{conflicts: conflicts, again: again, closed: closed, stopped: stopped},
		})
	})
}

// stop stops the step for reason and tells the plan's owner. A step that
// is settled or stopped already, or whose plan no longer runs, is left as
// it is. The caller holds the run lock.
func (sp *stepPlanner) stop(planID, stepID string, cause stopCause) {
	saved, err := sp.store.Update(planID, func(r *Record) error { return r.stopStep(stepID, cause, sp.run.now()) })
	if err != nil {
		sp.log.Info("step not stopped: it is no longer running", "plan", planID, "step", stepID, "reason", cause.reason, "err", err)
		return
	}
	sp.log.Info("step stopped", "plan", planID, "step", stepID, "reason", cause.reason)
	sp.tellStopped(&saved, stepID)
}

// tellStopped tells the plan's owner that the step of the saved plan
// stopped (stoppedEvent). The caller holds the run lock.
func (sp *stepPlanner) tellStopped(saved *Record, stepID string) {
	sp.run.emit(stoppedEvent(saved, stepID))
}

// closeStep closes a step whose work is done: what its agent left
// uncommitted in the copy at wt is committed (leaf: a step an agent did),
// unless it left the copy off its branch, which stops the step with
// nothing committed or moved (gitOnBranch), or, when it is a reviewer's,
// discarded with whatever it committed, so the copy is on its branch as
// the review found it (gitRestore); a step of a parallel step
// whose copy changed files that are another's stops (othersFiles), unless
// its owner let it go on with them; a review whose blocking findings will
// not be corrected, and a checkpoint, stop for their owner; the lane of a
// step with a copy of its own is merged into the plan branch; and the step
// is done, a review with blocking findings with the steps of their
// correction (doneStep), and its owner is told of a block delivered when
// the step holds others and has a copy of its own (RunDelivered). git runs outside the lock; a git that fails stops
// the step, and so does a merge its agent left in conflict, which is never
// committed (commitLeftWork). The caller holds the run lock.
func (sp *stepPlanner) closeStep(planID, stepID, wt string, leaf bool, lane *koewire.PlanLane) {
	rec, err := sp.store.Get(planID)
	s := rec.Step(stepID)
	if err != nil || s == nil {
		return
	}
	message := fmt.Sprintf("Plan %d #%d: %s", rec.Plan.Number, s.Number, s.Title)
	review, begun := stepRole(s) == AgentReviewer, deref(s.StartCommit)
	// A step its agent split is closed twice: now what that agent left is
	// committed, and the steps it holds start (parting); once they are
	// over, it is closed as a step that holds others, with the checks and
	// the merge of its whole work.
	parting := leaf && len(TreeOf(&rec.Plan).kids[stepID]) > 0
	var beside []stepPaths
	if lane != nil && !parting && !rec.stepPrivate(stepID).Waived {
		beside = TreeOf(&rec.Plan).pathsBeside(s)
	}
	dir, branch, own := rec.Plan.Run.ComponentDirectories[stepID], rec.Plan.Run.Branch, copyBranch(rec.Plan.Run, wt)
	sp.run.hold(wt)
	sp.run.async(func() {
		head := ""
		var conflicts []string
		var err error
		switch {
		case review:
			head, err = begun, gitRestore(wt, own, begun)
		case leaf:
			head, conflicts, err = commitLeftWork(wt, own, message)
		}
		var foreign *stopCause
		if err == nil && len(conflicts) == 0 && len(beside) > 0 {
			var changed []string
			changed, err = gitOwnChanges(dir, branch)
			foreign = othersFiles(changed, beside, leaf)
		}
		sp.run.lock()
		defer sp.run.unlock()
		sp.run.release(wt)
		defer sp.run.pump(planID)
		if err != nil {
			sp.stop(planID, stepID, stopGit(wt, err))
			return
		}
		if len(conflicts) > 0 {
			sp.stop(planID, stepID, stopMergeUnresolved(wt, conflicts))
			return
		}
		if foreign != nil {
			sp.stop(planID, stepID, *foreign)
			return
		}
		stopped, parted := false, false
		saved, err := sp.store.Update(planID, func(r *Record) error {
			var err error
			stopped, parted, err = r.closedStep(stepID, head, sp.run.now())
			return err
		})
		if err != nil {
			return
		}
		if parted {
			sp.log.Info("step split by its agent: its part is closed, and the steps it holds start", "plan", planID, "step", stepID)
			return
		}
		if stopped {
			sp.tellStopped(&saved, stepID)
			return
		}
		delivered := false
		if lane != nil {
			// The plan counts as merging until what the merge decided is
			// saved (recorded): a skip or an abort waits for it.
			recorded, brought, failure := sp.run.mergeLane(planID, stepID, *lane, branch)
			defer recorded()
			delivered = brought
			if failure != nil {
				sp.stop(planID, stepID, stopMergeFailed(lane, leaf, failure))
				return
			}
		}
		var added *correction
		if _, err := sp.store.Update(planID, func(r *Record) error {
			var err error
			added, err = r.doneStep(stepID, sp.run.now(), sp.store.NewID)
			return err
		}); err != nil {
			return
		}
		sp.log.Info("step done", "plan", planID, "step", stepID)
		sp.run.emit(RunEvent{Kind: RunStepDone, PlanID: planID, WorkStepID: stepID})
		// A block delivered: the copy of a step that holds others is in the
		// plan branch, with commits it lacked (git says so before the merge:
		// a block all of whose steps were skipped delivered nothing, and is
		// not told). Its owner hears of it here, where the merge and the
		// step's end are saved, so once per delivery: a step that is done is
		// not closed again, at the engine's next start either.
		if delivered && !leaf {
			sp.run.emit(RunEvent{Kind: RunDelivered, PlanID: planID, WorkStepID: stepID})
		}
		if added != nil {
			sp.log.Info("review with blocking findings: their correction and its review added", "plan", planID, "step", stepID,
				"correction", added.Fix.Number, "review", added.Review.Number)
			sp.run.emit(RunEvent{Kind: RunStepCorrection, PlanID: planID, WorkStepID: stepID, Reason: fmt.Sprintf(
				"blocking findings (%d): step #%d corrects them and step #%d reviews the correction", added.Blocking, added.Fix.Number, added.Review.Number)})
		}
	})
}

// setAside sets aside what the skipped step s left uncommitted in the copy
// at wt, on a ref of its own, and leaves the copy clean; what a reviewer
// left is not kept: the copy goes back to its branch as its review found it
// (gitRestore). A copy any other agent left off its branch is not touched
// (gitOnBranch). A git that fails stops the step: its copy stays out of use
// until its owner answers it, which tries again. The caller holds the run
// lock.
func (sp *stepPlanner) setAside(rec *Record, s *koewire.PlanStep, wt string) {
	planID, stepID := rec.Plan.ID, s.ID
	ref := fmt.Sprintf("%sstep-%d", planRefs(&rec.Plan), s.Number)
	message := fmt.Sprintf("Plan %d #%d: %s (left uncommitted when it was skipped)", rec.Plan.Number, s.Number, s.Title)
	review, begun, own := stepRole(s) == AgentReviewer, deref(s.StartCommit), copyBranch(rec.Plan.Run, wt)
	sp.run.hold(wt)
	sp.run.async(func() {
		parked := ""
		var err error
		if review {
			err = gitRestore(wt, own, begun)
		} else if err = gitOnBranch(wt, own); err == nil {
			parked, err = gitSetAside(wt, ref, message)
		}
		sp.run.lock()
		defer sp.run.unlock()
		sp.run.release(wt)
		var failure *stopCause
		if err != nil {
			failure = new(stopLeftovers(wt, err))
		}
		saved, uerr := sp.store.Update(planID, func(r *Record) error { return r.leftoversAside(stepID, failure, sp.run.now()) })
		switch {
		case uerr != nil:
			sp.log.Error("what a skipped step left not recorded", "plan", planID, "step", stepID, "park_err", err, "err", uerr)
		case err != nil:
			sp.log.Error("what a skipped step left could not be set aside", "plan", planID, "step", stepID, "worktree", wt, "err", err)
			sp.tellStopped(&saved, stepID)
		case parked != "":
			sp.log.Info("set aside what a skipped step left", "plan", planID, "step", stepID, "ref", ref)
		}
		sp.run.pump(planID)
	})
}

// launchFailed: the agent of j could not be launched, for err. One that
// cannot run stops the step for its owner; one unavailable (not installed,
// not signed in, not allowed in plans) is held, and the step waits for it
// with nothing counted; any other failure is its agent's, counted as a
// cut-off. The caller holds the run lock.
func (sp *stepPlanner) launchFailed(j *runJob, err error) {
	planID, stepID := j.job.PlanID, j.job.WorkStepID
	sp.log.Error("plan agent not launched", "role", j.job.Role, "plan", planID, "step", stepID, "err", err)
	switch {
	case errors.Is(err, errJobGone):
		// Its plan or its step is gone: nothing to carry on.
	case cannotRun(err):
		sp.stop(planID, stepID, stopAgentCannotRun(err))
	case agentUnavailable(err):
		sp.run.holdUnavailable(j, err)
	default:
		sp.cutOff(planID, stepID, agentNotLaunched(err))
	}
	// Next turn of the loop, not recursively from inside pump.
	sp.run.pumpLater(planID)
}

// cutOff: the step's agent ended without closing it, through its own
// fault. The step is launched again once; the second time it stops. The
// caller holds the run lock.
func (sp *stepPlanner) cutOff(planID, stepID string, why koewire.Text) {
	stopped := false
	saved, err := sp.store.Update(planID, func(r *Record) error {
		var err error
		stopped, err = r.cutOffStep(stepID, why, sp.run.now())
		return err
	})
	if err != nil {
		return
	}
	if stopped {
		sp.log.Info("step stopped: its agent was cut off twice", "plan", planID, "step", stepID)
		sp.tellStopped(&saved, stepID)
		return
	}
	sp.log.Info("step's agent cut off: it is launched again, once", "plan", planID, "step", stepID, "why", why.Text)
	sp.run.emit(RunEvent{Kind: RunStepRelaunched, PlanID: planID, WorkStepID: stepID, Reason: why.Text})
}

// ended is the end of a step's agent, once the run service took its job
// away. One that closed its step leaves the rest to the scheduler; one
// that did not was cut off, unless it could not work through no fault of
// its own. The caller holds the run lock.
func (sp *stepPlanner) ended(j *runJob, exit provider.PrintExit) {
	planID, stepID := j.job.PlanID, j.job.WorkStepID
	// When the engine's shutdown killed it, the next start launches the
	// step's agent again: its record says it started and no agent closed
	// it.
	rec, ok := sp.run.agentEnded(planID, exit.Usage, func(r *Record) { r.addStepSpend(stepID, exit) })
	if !ok {
		return
	}
	defer sp.run.pump(planID)
	s := rec.Step(stepID)
	if s == nil || j.reported || stepSettled(s) || s.Stop != nil {
		// It closed its step, or the step was skipped or stopped under it.
		return
	}
	reason := agentFailure(exit.Failure, agentNotClosed())
	switch {
	case exit.CannotRun != nil:
		sp.stop(planID, stepID, stopAgentCannotRun(exit.CannotRun))
	case exit.External:
		// Not its doing: nothing is counted, and its next agent waits
		// until the service may answer (held.go).
		sp.run.holdExternal(j, exit, reason)
	default:
		sp.cutOff(planID, stepID, reason)
	}
}

func (sp *stepPlanner) settle(r *Record, now int64, active, parking bool) bool {
	return r.settleSteps(now, active, parking)
}

// recover: nothing to take up by hand. A step whose agent the stop killed
// is launched again by the scheduler, which reads that from its record,
// and so is every closing or setting aside the stop cut short.
func (sp *stepPlanner) recover(*Record) {}

// resumed: the scheduler carries on from the plan's record.
func (sp *stepPlanner) resumed(*Record) {}

// What the step model takes from outside the run service: the report of a
// step's agent, and what the plan's owner decides on a stopped step. Each
// takes the run lock.

// FinishStep takes finish_step from the agent of a step (Runs): done, with
// its handoff or, from a reviewer, its verdict, the engine closes the step
// once the agent ends; a question or a step that cannot be done stops it
// for its owner. A report that lacks what its outcome must say is refused
// (Record.finishStep), and the agent keeps working.
func (sp *stepPlanner) FinishStep(job AgentJob, rep StepReport) error {
	sp.run.lock()
	defer sp.run.unlock()
	j := sp.run.job(job.ID)
	if j == nil || (j.job.Role != AgentWorker && j.job.Role != AgentReviewer) || j.reported {
		return errStepGone()
	}
	planID, stepID := j.job.PlanID, j.job.WorkStepID
	saved, err := sp.store.Update(planID, func(r *Record) error { return r.finishStep(stepID, rep, sp.run.now()) })
	if err != nil {
		return err
	}
	j.reported = true
	sp.log.Info("step closed by its agent", "plan", planID, "step", stepID, "outcome", rep.Outcome)
	if saved.Step(stepID).Stop != nil {
		sp.tellStopped(&saved, stepID)
	}
	return nil
}

// GrowSteps takes add_steps from the agent of a step: the steps of in are
// added where that agent may (Record.growSteps), the whole batch or
// nothing, and a refusal tells the agent why, which keeps working. Steps
// that would go over the plan's limit of added steps stop the agent's step for
// the plan's owner instead (`growth`), and the agent is told to end. The
// job is the caller's live one, a worker's that has not closed its step:
// who adds is never what the call says.
func (sp *stepPlanner) GrowSteps(job AgentJob, parentRef, beforeRef string, in []StepInput) (Record, []string, error) {
	sp.run.lock()
	defer sp.run.unlock()
	j := sp.run.job(job.ID)
	if j == nil || j.job.Role != AgentWorker || j.reported {
		return Record{}, nil, errStepGone()
	}
	planID, stepID := j.job.PlanID, j.job.WorkStepID
	var created []string
	saved, err := sp.store.Update(planID, func(r *Record) error {
		var err error
		if created, err = r.growSteps(sp.store.NewID, stepID, parentRef, beforeRef, in); err != nil {
			return err
		}
		return sp.stepAgents(r, created)
	})
	var over *growthError
	if errors.As(err, &over) {
		sp.stop(planID, stepID, stopGrowth(over))
		j.reported = true
		return Record{}, nil, rpc.New(koewire.RPCErrorCodeConflict, "no step was added: "+saidBy(over)+
			". Your step is stopped for the plan's owner, who decides: a fresh agent carries on with the answer. End now.")
	}
	if err != nil {
		return Record{}, nil, err
	}
	sp.log.Info("steps added by an agent", "plan", planID, "step", stepID, "added", len(created))
	sp.run.emit(RunEvent{Kind: RunStepsAdded, PlanID: planID, WorkStepID: stepID, Reason: strconv.Itoa(len(created))})
	return saved, created, nil
}

// AnswerStep is the owner's answer to a stopped step (answer_step,
// plan.answer_step): without a text it goes on as it is, with one a fresh
// agent does it again and is given the text.
func (sp *stepPlanner) answerStep(planID, stepRef string, answer StepAnswer) (Record, *koewire.PlanStep, error) {
	sp.run.lock()
	defer sp.run.unlock()
	planID = ids.Norm(planID)
	if _, err := sp.store.Get(planID); err != nil {
		return Record{}, nil, errPlanNotFound()
	}
	stepID := ""
	saved, err := sp.store.Update(planID, func(r *Record) error {
		s, err := r.answerStep(stepRef, answer, sp.run.now())
		if err != nil {
			return err
		}
		stepID = s.ID
		return nil
	})
	if err != nil {
		return Record{}, nil, err
	}
	sp.log.Info("stopped step answered", "plan", planID, "step", stepID, "with_text", strings.TrimSpace(answer.Text) != "",
		"another_round", answer.AnotherRound)
	sp.run.pumpIfRunning(planID)
	saved = sp.store.latest(planID, saved)
	return saved, saved.Step(stepID), nil
}

// SkipStep gives a step up, with every step it holds that is not done
// (skip_step, plan.skip_step): their agents are stopped, a late report of
// theirs is refused, the commits they made stay on their branch, what they
// left uncommitted is set aside, and the steps that waited for them carry
// on.
func (sp *stepPlanner) SkipStep(planID, stepRef string) (Record, *koewire.PlanStep, error) {
	sp.run.lock()
	defer sp.run.unlock()
	planID = ids.Norm(planID)
	if _, err := sp.store.Get(planID); err != nil {
		return Record{}, nil, errPlanNotFound()
	}
	// A lane being merged is delivered first: its step is done, not
	// skipped behind the merge.
	sp.run.waitMerges(planID)
	stepID := ""
	var skipped []string
	saved, err := sp.store.Update(planID, func(r *Record) error {
		s, all, err := r.skipStep(stepRef, sp.run.now())
		if err != nil {
			return err
		}
		stepID, skipped = s.ID, all
		return nil
	})
	if err != nil {
		return Record{}, nil, err
	}
	for _, id := range skipped {
		for _, jobID := range sp.run.jobsOf(planID, id) {
			sp.run.cancel(jobID)
		}
	}
	sp.log.Info("step skipped", "plan", planID, "step", stepID, "steps", len(skipped))
	sp.run.pumpIfRunning(planID)
	saved = sp.store.latest(planID, saved)
	return saved, saved.Step(stepID), nil
}

// GrowSteps takes add_steps from the agent of a step (Runs).
func (rs *RunService) GrowSteps(job AgentJob, parentRef, beforeRef string, in []StepInput) (Record, []string, error) {
	return rs.steps.GrowSteps(job, parentRef, beforeRef, in)
}

// stepsEdited carries on a launched plan whose owner changed its steps
// (Service.AddSteps, UpdateStep, RemoveStep): the change, what, is one of
// the plan's events, so it is read in plan_status with what its agents
// did; what it left ready starts, and a plan it left with nothing to wait
// for goes on.
func (rs *RunService) stepsEdited(planID, what string) {
	rs.lock()
	defer rs.unlock()
	rs.emit(RunEvent{Kind: RunStepsEdited, PlanID: planID, Reason: what})
	rs.pumpIfRunning(planID)
}

// FinishStep takes finish_step from the agent of a step (Runs).
func (rs *RunService) FinishStep(job AgentJob, rep StepReport) error {
	return rs.steps.FinishStep(job, rep)
}

// AnswerStep answers the stopped step stepRef names of the plan, so it
// goes on: as it is without answer, with a fresh agent that is given it
// otherwise. It returns the step as it is left.
func (rs *RunService) AnswerStep(planID, stepRef, answer string) (Record, *koewire.PlanStep, error) {
	return rs.steps.answerStep(planID, stepRef, StepAnswer{Text: answer})
}

// AnotherRound gives the review step stepRef names of the plan, stopped
// after its rounds of corrections, one more: its blocking findings are
// corrected again, and that correction reviewed (answer_step with
// `another_round`).
func (rs *RunService) AnotherRound(planID, stepRef string) (Record, *koewire.PlanStep, error) {
	return rs.steps.answerStep(planID, stepRef, StepAnswer{AnotherRound: true})
}

// SkipStep gives up the step stepRef names of the plan, with those it
// holds: the plan goes on without them.
func (rs *RunService) SkipStep(planID, stepRef string) (Record, *koewire.PlanStep, error) {
	return rs.steps.SkipStep(planID, stepRef)
}

// registerSteps serves the step model's methods on reg: the answer to a
// stopped step and its skip, as the user.
func (rs *RunService) registerSteps(reg *rpc.Registry) {
	rpc.Handle(reg, koewire.RPCPlanAnswerStep, func(_ rpc.Call, p *koewire.PlanAnswerStepParams) (*koewire.PlanAnswerStepResult, error) {
		if err := uuidParams("plan_id", p.PlanID, "step_id", p.StepID); err != nil {
			return nil, err
		}
		rec, _, err := rs.AnswerStep(p.PlanID, p.StepID, deref(p.Answer))
		if err != nil {
			return nil, err
		}
		return &koewire.PlanAnswerStepResult{Plan: Summary(&rec)}, nil
	})
	rpc.Handle(reg, koewire.RPCPlanSkipStep, func(_ rpc.Call, p *koewire.PlanSkipStepParams) (*koewire.PlanSkipStepResult, error) {
		if err := uuidParams("plan_id", p.PlanID, "step_id", p.StepID); err != nil {
			return nil, err
		}
		rec, _, err := rs.SkipStep(p.PlanID, p.StepID)
		if err != nil {
			return nil, err
		}
		return &koewire.PlanSkipStepResult{Plan: Summary(&rec)}, nil
	})
}
