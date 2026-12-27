// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"errors"
	"slices"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// jobReporter is what the agents' tools need of Deps.Jobs to take a job's
// one report (*plans.JobTable).
type jobReporter interface {
	Report(id string, fn func(plans.AgentJob) error) error
}

func (t *Tools) addAgentTools() {
	t.addAgentTool(plans.AgentWorker, (*Tools).finishStep, plans.AgentReviewer)
}

// addAgentTool registers one agent tool for the caller's live job, when it plays
// role or one of also: anyone else gets the refusal ("<tool> failed:
// <text>").
func (t *Tools) addAgentTool(role plans.AgentRole, fn func(*Tools, plans.AgentJob, jobReporter, Args) (map[string]any, error), also ...plans.AgentRole) {
	name := role.DeliveryTool()
	t.funcs[name] = jsonTool(name, nil, nil, func(c Call, args Args) (map[string]any, error) {
		var job plans.AgentJob
		ok := false
		if c.Job != "" && t.deps.Jobs != nil {
			job, ok = t.deps.Jobs.Job(c.Job)
		}
		if !ok || (job.Role != role && !slices.Contains(also, job.Role)) {
			return nil, toolFailure("finish_step is only for the agent of a running step")
		}
		reporter, isReporter := t.deps.Jobs.(jobReporter)
		if t.deps.Plans == nil || !isReporter || t.deps.Steps == nil {
			return nil, toolFailure("plans are not available")
		}
		return fn(t, job, reporter, args)
	})
}

// The answers to the agent of a step that closes it, by outcome.
var stepReplies = map[plans.StepOutcome]string{
	plans.StepDone:     "Closed: your handoff goes to the steps after yours. Your work is done; end now.",
	plans.StepSplit:    "Closed: the steps you added start now, with your handoff. Your work is done; end now.",
	plans.StepQuestion: "Recorded: the step waits for the answer of the plan's owner, which a fresh agent gets. End now.",
	plans.StepCannot:   "Recorded: the plan's owner decides what to do with the step. End now.",
}

// finishStep is finish_step: the one report of the agent of a step. What
// its outcome must say is the run service's to check (plans.StepReport),
// and a report it refuses is not the job's one report: the agent goes on
// and calls it again.
func (t *Tools) finishStep(job plans.AgentJob, r jobReporter, args Args) (map[string]any, error) {
	outcome := plans.StepOutcome(args.str("outcome"))
	if _, ok := stepReplies[outcome]; !ok {
		return nil, toolFailure("`outcome` must be done, split, question or cannot")
	}
	rep := plans.StepReport{Outcome: outcome, Reason: args.str("reason"), Handoff: koewire.PlanHandoff{
		Done: args.str("done"), Deviations: args.str("deviations"), Doubts: args.str("doubts"), Next: args.str("next"),
	}}
	// `contract` is a contract step's and `verdict` a review step's: the
	// run service refuses each of any other.
	if raw := args["contract"]; raw != nil {
		c, err := contractArg(raw)
		if err != nil {
			return nil, err
		}
		rep.Contract = c
	}
	if raw := args["verdict"]; raw != nil {
		v, err := verdictArg(raw)
		if err != nil {
			return nil, err
		}
		rep.Verdict = v
	}
	err := r.Report(job.ID, func(job plans.AgentJob) error { return t.deps.Steps.FinishStep(job, rep) })
	if err != nil {
		return nil, agentReportError(err, "only the agent of a running step can close it, once")
	}
	note := stepReplies[outcome]
	if job.Role == plans.AgentReviewer && outcome == plans.StepDone {
		note = "Closed: your verdict goes to the plan's owner, and its blocking findings to the agent that corrects them. Your work is done; end now."
	}
	return map[string]any{"success": true, "note": note}, nil
}

// agentReportError is the error a refused report shows the agent: once, for a
// report taken already or a job no longer alive; otherwise the service's.
func agentReportError(err error, once string) error {
	if errors.Is(err, plans.ErrJobReported) || errors.Is(err, plans.ErrJobGone) {
		return toolFailure(once)
	}
	return err
}
