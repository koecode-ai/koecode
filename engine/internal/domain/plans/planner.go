// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// The seam between the run service and a model of plans.
//
// RunService is what any launched plan needs, whatever it is made of: its
// working copies (run_copies.go, workspace.go, git.go), the launch and the
// end of its agents (run_agents.go, launcher.go, jobs.go), the scheduling
// loop with its agent slots and its guards of disk and load
// (run_schedule.go, disk.go, load.go), the holds of the agents that cannot
// work (held.go, usagehold.go), the plan's lifecycle (run.go, lifecycle.go,
// integrate.go) and its owner, with what the plan needs of them and their
// notices (owner.go, needs.go, blocks.go, notices.go, sleep.go).
//
// What only reads a plan is not a planner's but its model's (planModel):
// what it needs of someone, the wording of its events and its status. A
// model is a value without state, so those readings need no lock and no
// run service: plan_status, the alerts and the notices read a
// plan through it. A planner carries its model's readings too.
//
// Locks, and what each one guards:
//
//   - RunService.mu, the run lock (lock, unlock). It guards the service's
//     scheduling state: runs, busy, preparing, providing, merging and
//     mergeLocks (the map; each merge takes its own mutex outside the run
//     lock). The planner has
//     no lock of its own. Every method of planner is called with it held,
//     but the four that say otherwise, launchIssue, layout, launched and
//     printJob, called without it: they read the plan
//     they are given, or the Store, and never what the planner keeps
//     (launched changes the record it is given, inside the save of the
//     launch). The readings of a
//     model (planModel) are called with or without it: a model keeps
//     nothing, and reads only the record it is given, which is its
//     caller's own copy (Store.Get).
//     So must be every method of runHost but lock, unlock, async,
//     pumpLater and the four that read no state of the service (now,
//     planAgent, resolveAgent, agentJob). Whoever enters a planner from
//     outside (a report of an agent, an answer of the user) takes it
//     first, through runHost.lock.
//     git and the agents never run under it: runHost.async and
//     runHost.mergeLane take the work outside and come back with the lock.
//     unlock also delivers what was posted under the lock (emit).
//   - The store's lock (Store.Update, Store.Get) is taken under the run
//     lock, never the other way round: what a planner changes in a plan it
//     changes inside Store.Update, from under the run lock.
//   - RunService.startMu guards integrating, alone, and starting, which
//     is written under the run lock too and read under either. It is taken
//     under the store's lock (Starting, Integrating), so it is always the
//     last one taken.
//   - RunService.outboxMu guards outbox and is held only to read or change
//     it, never while taking another lock or running a posted call.
//     deliverMu makes one goroutine at a time deliver the outbox, and it
//     is held while the posted calls run: they are made outside the run
//     lock (unlock releases it first) and may take it themselves, as
//     RecomputeNeeds does after an owner's event. That cannot deadlock:
//     deliverMu is only ever taken with TryLock, so nobody waits for it,
//     with the run lock or without.
//   - What RecomputeNeeds keeps has its own mutex (blockState.mu), held
//     for the whole of it, the run lock taken inside to read the plans: so
//     RecomputeNeeds is never called under the run lock.
//   - The job table, the launcher's executors, the recent events, the
//     growths' file and the agents' ends have each their own mutex
//     (JobTable, agentLauncher, recentEvents, growthStore, agentEnds),
//     which guards nothing else.

// planModel is what a plan is made of, for whoever only reads it: the
// readings of a plan's record that depend on it. A model keeps no state and
// its methods only read what they are given, so they are called under any
// lock or none.
type planModel interface {
	// needs is what the plan rec needs of someone, given its owner: a pure
	// reading of its saved state.
	needs(rec *Record, owner PlanOwner) PlanNeeds
	// working says something of the launched plan p is underway, with an
	// agent or between two of them: what a sleep of the machine delays.
	working(p *koewire.Plan) bool
	// roleName names the role the job's agent has in its plan, for a
	// notice, and agentOf is the catalogue id of the agent that role
	// resolves to in rec now; def is the default agent of
	// the plan's project (defaultAgent).
	roleName(job AgentJob) string
	agentOf(rec *Record, job AgentJob, def string) string
	// folders are the folders of the user's checkout the plan p works in:
	// plans of a project run at the same time only in separate ones.
	folders(p *koewire.Plan, project koewire.Project) []string

	// words are the model's words in what any plan says.
	words() modelWords
	// about is ev as an event about the unit unitID of a plan of this
	// model, and eventUnit what the event ev of the plan rec is about, with
	// its number and its title; false for an event of the plan itself.
	about(ev RunEvent, unitID string) RunEvent
	eventUnit(rec *Record, ev RunEvent) (number int64, title string, ok bool)
	// eventLine is the owner's line of an event that is the model's own to
	// word: one of its units stopped, and the plan's end. "" for the rest.
	eventLine(rec *Record, ev RunEvent, f eventFacts) string
	// eventBrief is an event of the model's own in a few words, for
	// plan_status; false for one any plan has.
	eventBrief(rec *Record, ev RunEvent, f eventFacts) (string, bool)
	// needLine is the line of a need of the model's own in a «what it
	// needs now» message; false for one any plan has.
	needLine(rec *Record, n Need) (string, bool)
	// status is the model's part of plan_status for the plan rec, whose
	// board is given, and progress its part of the plan's line in the
	// list of plans.
	status(rec *Record, board *koewire.Plan) statusParts
	progress(board *koewire.Plan) string
}

// modelWords are a model's words in what any plan says.
type modelWords struct {
	// unit is what the plan is made of: «step».
	unit string
	// agents are the agents that build in it, as «not even one … fits»
	// names them.
	agents string
	// footer ends an owner's notice: what the owner gets and how it
	// answers.
	footer string
	// news is what whoever launches a plan is told it will hear of it.
	news string
}

// LaunchNote is what whoever launched the plan is told about it
// (start_plan): where it runs, and what they will hear of it.
func LaunchNote() string {
	return "Running unattended in the plan's worktrees; your checkout and branch are untouched. " + (stepModel{}).words().news
}

// planner is a model of plans as the run service runs it: its readings
// (planModel), and what the service asks of it. Unless a method says
// otherwise (the model's readings, launchIssue, layout, launched,
// printJob), its caller holds the run lock.
type planner interface {
	planModel

	// launchIssue is why p cannot be launched, nil when it can. Called
	// without the run lock, and again under the store's lock: it only
	// reads p.
	launchIssue(p *koewire.Plan) *rpc.Error
	// layout is the workspace the plan is launched in, below root: which
	// working copies it needs and where its folders are. An error is a
	// reason not to launch it. Called without the run lock.
	layout(p *koewire.Plan, project koewire.Project, root string) (WorkspaceLayout, error)
	// launched marks in r what its launch settles, inside the Store.Update
	// that saves it running. Called without the run lock: it only changes
	// r.
	launched(r *Record)

	// schedule starts what the plan rec can start now. Each agent it would
	// start passes adm first, and the pass ends when adm paused the plan
	// for lack of disk (admission.paused).
	schedule(rec *Record, adm *admission)
	// printJob is the agent of j: its brief, its tools and its folders,
	// from the plan as it is now. Called without the run lock.
	printJob(j *runJob) (provider.PrintJob, error)
	// launchFailed: the agent of j could not be launched, for err.
	launchFailed(j *runJob, err error)
	// ended: the agent of j ended. Its job, its slot and its disk claim are
	// gone already.
	ended(j *runJob, exit provider.PrintExit)

	// settle closes or reopens the launched plan r, inside Store.Update:
	// active says something of it is still moving (an agent, its workspace
	// being extended), parking that git still works in one of its copies.
	// It reports whether it changed r.
	settle(r *Record, now int64, active, parking bool) bool

	// recover carries the launched plan rec on after the engine started:
	// none of its agents survived.
	recover(rec *Record)
	// resumed: the user resumed the plan rec, saved running.
	resumed(rec *Record)
}

// runHost is the run service as a planner uses it. *RunService is its only
// implementation; a planner holds this interface, so it cannot reach what
// the service keeps. The plan itself is not here: a planner reads and
// changes it in the Store, whose Update is the one point of change.
type runHost interface {
	// lock and unlock take and release the run lock. A planner takes it
	// when it is entered from outside the service, and inside async.
	lock()
	unlock()
	// async runs fn outside the run lock: the git between two agents. It
	// may be called with or without the lock; fn takes it to come back.
	async(fn func())
	// now is the time, in Unix milliseconds. No lock needed.
	now() int64
	// isStopping says the engine is shutting down: nothing is launched and
	// nothing is decided on an agent's end; the next start takes it up.
	isStopping() bool
	// sleptSince is how long the machine slept since start (Unix ms).
	sleptSince(start int64) time.Duration

	// pump schedules and settles every launched plan, planID's last among
	// equals; pumpIfRunning does so only when the service runs agents.
	// pumpLater pumps in the loop's next turn, for whoever is inside one;
	// it takes the lock itself.
	pump(planID string)
	pumpIfRunning(planID string)
	pumpLater(planID string)
	// settle settles the plan now (planner.settle), telling its end.
	settle(planID string)
	// agentEnded is the plan of an agent that ended, with what it spent
	// added to it by add (one stopped before its process started spent
	// nothing: add is not called). ok is false when nothing of the plan
	// goes on from that end: it was aborted, archived or deleted, and its
	// build folder goes once it is idle, or the engine is shutting down,
	// and the next start takes it up.
	agentEnded(planID string, usage koewire.AgentUsage, add func(r *Record)) (rec Record, ok bool)
	// emit hands an event of a plan to the clients and, when it is one of
	// the owner's, to the plan's owner; it runs once the lock is released.
	emit(ev RunEvent)

	// launch starts the agent of j in its working copy, which it takes,
	// with an agent slot, until it ends: its planner (runJob.planner)
	// gives its brief (printJob) and hears how it went (launchFailed,
	// ended).
	launch(j *runJob)
	// cancel stops the agent of a job, also one still being launched.
	cancel(jobID string)
	// job is the live job with that id, nil when there is none; jobsOf are
	// the ids of the live jobs of a unit of a plan (AgentJob.Unit), and
	// agentsOfPlan how many the plan has.
	job(jobID string) *runJob
	jobsOf(planID, unitID string) []string
	agentsOfPlan(planID string) int
	// planAgent is the default agent of the plans of the project now;
	// resolveAgent is the agent with catalogue id id, with model ("": the
	// project's, when it is the project's agent) when it takes it: an error
	// when the catalogue no longer has it or the user does not allow it in
	// plans. No lock needed.
	planAgent(projectID string) string
	resolveAgent(projectID, id, model string) (agentPick, error)
	// agentJob is the print job of the agent spec describes, in its
	// environment: buildOutput and a TMPDIR of its own. No lock needed.
	agentJob(spec agentSpec, buildOutput string) (provider.PrintJob, error)

	// waitsFor says no job may be launched on agent now; showHold shows
	// in the plan's state that it waits for it, told once per episode.
	waitsFor(agent string) bool
	showHold(planID, unitID, agent string) koewire.PlanHoldCause
	// holdExternal and holdUnavailable hold the agent of j, which ended
	// (exit, for reason) or could not be launched (err) through no fault
	// of its own: nothing of it may be counted against its plan.
	holdExternal(j *runJob, exit provider.PrintExit, reason koewire.Text)
	holdUnavailable(j *runJob, err error) koewire.Text

	// hold and release mark working copies as having git work in flight;
	// copyHeld says one has. reserve holds a copy for an agent of a
	// project about to start in it, which takes its slot from then;
	// unreserve ends that.
	hold(paths ...string)
	release(paths ...string)
	copyHeld(path string) bool
	reserve(wt, projectID string)
	unreserve(wt string)
	// mergeLane merges a lane into its plan worktree, outside the lock;
	// the plan counts as merging until recorded runs, and waitMerges waits
	// until none of the plan's merges is left.
	mergeLane(planID, unitID string, lane koewire.PlanLane, into string) (recorded func(), brought bool, failure error)
	waitMerges(planID string)
	// extendWorkspace makes the working copies layout adds to the plan's
	// workspace and records them; extending says it is doing so.
	extendWorkspace(planID string, run *koewire.PlanRunInfo, layout WorkspaceLayout, failed func(error))
	extending(planID string) bool
}

var _ runHost = (*RunService)(nil)
