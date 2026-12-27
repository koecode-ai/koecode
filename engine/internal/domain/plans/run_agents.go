// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"context"
	"errors"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// runJob is a live plan agent. The run service keeps its job, its planner,
// its project, its worktree, what the disk guard counts for it, whether its
// report was taken and whether it was cancelled. What its planner keeps of it
// is in kept, which the service never reads.
type runJob struct {
	job AgentJob
	// planner is the planner of its plan, which launched it: it gives its
	// brief and hears how it went.
	planner   planner
	projectID string
	// worktree is the root the agent works in; one job per worktree.
	worktree string
	// The disk guard's (disk.go): what the scheduler claimed for it, its
	// build folder, and its worktree's footprint at its start (beforeOK
	// once known).
	claim    diskClaim
	claimed  bool
	buildDir string
	before   uint64
	beforeOK bool
	// kept is what its planner keeps of it from its launch (stepJob).
	kept stepJob
	// reported: its planner took its report.
	reported bool
	// cancelled: it was stopped, maybe before its process started.
	cancelled bool
}

// async runs fn, git work between two agents, outside the lock.
func (rs *RunService) async(fn func()) {
	rs.wg.Add(1)
	go func() {
		defer rs.wg.Done()
		fn()
	}()
}

// Wait waits for the git work in flight between two agents (tests).
func (rs *RunService) Wait() { rs.wg.Wait() }

// WaitAgentEnds waits, after the engine stopped the plan agents, until the
// end of each one has run (it records the agent's usage in the plan), or
// ctx ends. False when ctx ended first.
func (rs *RunService) WaitAgentEnds(ctx context.Context) bool { return rs.ends.wait(ctx) }

// Stop is the engine's shutdown, called before it kills the plan agents:
// from then on nothing is launched and an agent's end is only unregistered
// with its usage. The next start recovers the step. Stop waits for git work in flight.
func (rs *RunService) Stop() {
	rs.lock()
	rs.stopping = true
	rs.stopHold()
	rs.stopLoad()
	rs.stopDisk()
	rs.unlock()
	// A launch the turn gate holds goes no further.
	rs.endLife()
	rs.wg.Wait()
}

func (rs *RunService) now() int64 { return rs.cfg.Now().UnixMilli() }

// launch starts the job's agent. Its job is alive from just before the
// launch, so its first MCP call is admitted, and it takes its slot and its
// worktree at once; the brief is built (planner.printJob) and the process
// spawned outside the lock. Its planner (runJob.planner) hears of one that
// cannot be launched (planner.launchFailed). The caller holds rs.mu.
func (rs *RunService) launch(j *runJob) {
	if rs.stopping {
		rs.log.Info("plan agent not launched: the engine is stopping", "role", j.job.Role, "plan", j.job.PlanID, "unit", j.job.Unit())
		return
	}
	if err := rs.agents.jobs.Add(j.job); err != nil {
		j.planner.launchFailed(j, err)
		return
	}
	id := j.job.ID
	rs.runs[id] = j
	measure := rs.diskStart(j)
	rs.async(func() {
		if measure {
			// What the run will have left is measured from here.
			rs.measureStart(j)
		}
		var pj provider.PrintJob
		err := rs.agents.ready()
		if err == nil {
			pj, err = j.planner.printJob(j)
		}
		// The agent of its role, resolved by printJob from the plan as it is
		// now: one that cannot run plan agents fails before it starts.
		var runner provider.PrintRunner
		if err == nil {
			runner, err = rs.agents.runner(pj.Kind)
		}
		rs.lock()
		if err == nil {
			j.job.Agent, j.job.AgentID = pj.Kind, agentIDOf(pj)
		}
		cancelled := j.cancelled || rs.stopping
		rs.unlock()
		if err == nil && cancelled {
			// Skipped, aborted or shut down before it started: it ends
			// here as a cancelled agent.
			rs.exited(id, provider.PrintExit{Failure: provider.FailureCancelled})
			return
		}
		if err == nil {
			rs.ends.add()
			err = rs.agents.launch(runner, pj, func(exit provider.PrintExit) {
				defer rs.ends.done()
				rs.exited(id, exit)
			})
			if err != nil {
				rs.ends.done() // no onExit comes for an agent not launched
			}
		}
		if errors.Is(err, errNotAdmitted) {
			// Held by the turn gate until the engine's shutdown: it ends
			// here as a cancelled agent, as one shut down before it
			// started.
			rs.exited(id, provider.PrintExit{Failure: provider.FailureCancelled})
			return
		}
		rs.lock()
		defer rs.unlock()
		if err != nil {
			if rs.runs[id] == j {
				delete(rs.runs, id)
				rs.agents.jobs.Remove(id)
			}
			rs.removeJobTemp(id)
			j.planner.launchFailed(j, err)
			return
		}
		rs.log.Info("plan agent launched", "role", j.job.Role, "plan", j.job.PlanID, "unit", j.job.Unit(),
			"job", id)
		if j.cancelled {
			rs.agents.cancel(id)
		}
	})
}

// agentEnded is the plan of an agent that ended, with what it spent added
// to it by add (runHost.agentEnded): the first thing a planner does with
// the end of an agent that builds. The caller holds rs.mu.
func (rs *RunService) agentEnded(planID string, usage koewire.AgentUsage, add func(r *Record)) (Record, bool) {
	var rec Record
	var err error
	if usageZero(usage) {
		// Stopped before its process started: nothing spent.
		rec, err = rs.svc.store.Get(planID)
	} else {
		rec, err = rs.svc.store.Update(planID, func(r *Record) error {
			add(r)
			return nil
		})
	}
	// Aborted, archived or deleted: no git work in its copies any more.
	// Killed by the engine's shutdown: the next start takes it up.
	if err != nil || !HoldsFolders(rec.Plan.Status) || rs.stopping {
		if err == nil && !rs.stopping {
			rs.dropBuildsWhenIdle(planID)
		}
		return rec, false
	}
	return rec, true
}

// agentJob is the print job of the agent spec describes, in its
// environment: its worktree's build folder (buildOutput) and a TMPDIR of
// its own, as readable to it as its build folder.
func (rs *RunService) agentJob(spec agentSpec, buildOutput string) (provider.PrintJob, error) {
	env, tmp, err := agentEnv(rs.cfg.AgentTemp, spec.job.ID, buildOutput)
	if err != nil {
		return provider.PrintJob{}, err
	}
	spec.env = env
	if tmp != "" {
		spec.addDirs = append(spec.addDirs, tmp)
		spec.allowed = append(spec.allowed, readRules(tmp)...)
	}
	return rs.agents.printJob(spec)
}

// job is the live job with that id, nil when there is none. The caller
// holds rs.mu.
func (rs *RunService) job(id string) *runJob { return rs.runs[id] }

// jobsOf are the ids of the live jobs of the unit unitID of the plan
// (AgentJob.Unit). The caller holds rs.mu.
func (rs *RunService) jobsOf(planID, unitID string) []string {
	var out []string
	for id, j := range rs.runs {
		if j.job.PlanID == planID && j.job.Unit() == unitID {
			out = append(out, id)
		}
	}
	return out
}

// isStopping says the engine is shutting down (Stop). The caller holds
// rs.mu.
func (rs *RunService) isStopping() bool { return rs.stopping }

// planAgent is the default agent of the plans of the project now
// (agentLauncher.planAgent).
func (rs *RunService) planAgent(projectID string) string { return rs.agents.planAgent(projectID) }

// resolveAgent is the agent with catalogue id id, with model when it takes
// it (agentLauncher.resolveAgent).
func (rs *RunService) resolveAgent(projectID, id, model string) (agentPick, error) {
	return rs.agents.resolveAgent(projectID, id, model)
}

// errJobGone: what the job worked on, its plan or its working copy no
// longer exists.
var errJobGone = errors.New("what it worked on, its plan or its working copy no longer exists")

// cancel stops the job's agent, also one still being launched. The caller
// holds rs.mu.
func (rs *RunService) cancel(id string) {
	if j := rs.runs[id]; j != nil {
		j.cancelled = true
	}
	rs.agents.cancel(id)
}

// exited is the end of a plan agent: its job, its slot and its disk claim go,
// and its planner decides what follows (planner.ended).
func (rs *RunService) exited(id string, exit provider.PrintExit) {
	rs.lock()
	defer rs.unlock()
	j := rs.runs[id]
	delete(rs.runs, id)
	rs.agents.jobs.Remove(id)
	rs.removeJobTemp(id)
	if j == nil {
		return
	}
	// A cancelled agent that spent nothing never started its process.
	rs.diskEnded(j, exit.Failure != provider.FailureCancelled || !usageZero(exit.Usage))
	planID := j.job.PlanID
	rs.log.Info("plan agent ended", "role", j.job.Role, "plan", planID, "unit", j.job.Unit(), "reported", j.reported,
		"failure", exit.Failure, "external", exit.External)
	rs.agentWorked(rs.jobAgent(j), exit)
	rs.measureDisk(planID)
	j.planner.ended(j, exit)
}

// usageZero: the usage of an agent shows nothing spent: its process never
// started.
func usageZero(u koewire.AgentUsage) bool {
	return u.WallClockMs == 0 && u.Turns == 0 && u.InputTokens == 0 && u.OutputTokens == 0 &&
		u.CostMicroUsd == nil && len(u.Models) == 0
}
