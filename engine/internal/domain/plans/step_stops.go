// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Why a step stops. What happened is decided once, where the step stops,
// and a stop has two readers who are told it differently: a person, through
// a client, and the plan's owner, through the tools. The functions of this
// file are the only makers of a stopCause, and each words both from the
// same facts, side by side, so the two never tell of different things.

// stopCause is why a step stops, worded for its two readers.
type stopCause struct {
	reason koewire.PlanStopReason
	// text is what a person reads in a client (PlanStop.text): a code of
	// the catalog with what happened as its arguments, so each client says
	// it in its language. It names no tool and no parameter: what answers
	// the stop is told apart (PlanStop.answers, PlanStop.approval).
	text koewire.Text
	// told is what the plan's owner is told through the tools (the notice
	// of the stop, plan_status, get_plan, the plan's document) and what
	// the step's next agent is told stopped it: the same facts in English,
	// with the tools that answer it.
	told string
}

// stopQuestion: the step's agent asked something that is not its own to
// decide, in its own words.
func stopQuestion(question string) stopCause {
	question = said(question)
	return stopCause{koewire.PlanStopReasonQuestion, texts.PlanStopQuestion(question), question}
}

// stopCannot: the step's agent says it cannot be done as asked, in its own
// words.
func stopCannot(reason string) stopCause {
	reason = said(reason)
	return stopCause{koewire.PlanStopReasonCannot, texts.PlanStopCannot(reason), reason}
}

// stopContractWritten: a contract step is finished, and the contract it
// wrote for holder, the step that holds it, waits for approval. Its owner
// is told the contract and the two ways to answer.
func stopContractWritten(holder *koewire.PlanStep) stopCause {
	criteria := holder.Contract.Criteria
	number := itoa(holder.Number)
	return stopCause{koewire.PlanStopReasonApproval, texts.PlanStopContractWritten(int(holder.Number), holder.Title, len(criteria)),
		"it wrote the contract of " + StepName(holder) + ", which waits for your approval: " +
			strconv.Itoa(len(criteria)) + " criteria (get_plan with `step` " + number + " gives each with how it is checked). " +
			"Answer it without a text to approve it: it is frozen, and the steps of #" + number + " are built against it. " +
			"Answer it with a text to send it back: a fresh agent writes it again with your reason. Criteria: " +
			toldInOneLine(len(criteria), func(i int) string { return criteria[i].Text })}
}

// stopContractChanged: the plan's owner changed the frozen contract of s,
// which waits for approval again.
func stopContractChanged(s *koewire.PlanStep) stopCause {
	criteria := s.Contract.Criteria
	number := itoa(s.Number)
	return stopCause{koewire.PlanStopReasonApproval, texts.PlanStopContractChanged(len(criteria)),
		"its contract was changed by the plan's owner and waits for approval: " + strconv.Itoa(len(criteria)) +
			" criteria (get_plan with `step` " + number + " gives each with how it is checked). Answer it without a text to approve it: it is frozen, " +
			"and what is left of #" + number + " is built and judged against it. What was judged against the contract it replaces is told so, and " +
			"covers nothing. Change it again with update_step (`contract` and `unfreeze`), or skip the step. Criteria: " +
			toldInOneLine(len(criteria), func(i int) string { return criteria[i].Text })}
}

// stopCheckpoint: the step is finished and is a checkpoint.
func stopCheckpoint() stopCause {
	return stopCause{koewire.PlanStopReasonApproval, texts.PlanStopCheckpoint(),
		"it is finished and is a checkpoint: it waits to be accepted before the plan goes on"}
}

// agentNotClosed is why an agent that ended without closing its step, and
// gave no reason of its own, was cut off.
func agentNotClosed() koewire.Text { return texts.PlanStepAgentNotClosed() }

// agentNotLaunched is why an agent that could not be launched for err, a
// failure of its own, was cut off.
func agentNotLaunched(err error) koewire.Text { return texts.PlanStepAgentLaunchFailed(saidBy(err)) }

// stopCutOff: the step's agent was cut off twice, the last time for last
// (the agent's own failure, agentNotClosed or agentNotLaunched). One that
// ended and gave no reason is said so to a person in one sentence, which
// says once that it did not close the step.
func stopCutOff(last koewire.Text) stopCause {
	text := texts.PlanStopCutOff(last)
	if last.Code == texts.CodePlanStepAgentNotClosed {
		text = texts.PlanStopCutOffSilent()
	}
	return stopCause{koewire.PlanStopReasonCutOff, text,
		"its agent was cut off twice without closing the step; the last time: " + last.Text}
}

// stopAgentCannotRun: the step's agent cannot be run at all, for err.
func stopAgentCannotRun(err error) stopCause {
	why := saidBy(err)
	return stopCause{koewire.PlanStopReasonAgent, texts.PlanStopAgentCannotRun(why), "its agent cannot be run: " + why}
}

// stopCopyNotMade: the working copy of the step could not be made, for
// err.
func stopCopyNotMade(err error) stopCause {
	why := saidBy(err)
	return stopCause{koewire.PlanStopReasonGit, texts.PlanStopCopyNotMade(why),
		"its working copy could not be made: " + why + ". Answer it without a text to try again, or skip it"}
}

// offBranchText is the git failure err for a person when it is a working
// copy that is not on its branch and git said where it is (gitOnBranch):
// on another branch, or on a detached HEAD at a commit.
func offBranchText(err error) (koewire.Text, bool) {
	off, ok := errors.AsType[*offBranchError](err)
	switch {
	case !ok:
		return koewire.Text{}, false
	case off.Other != "":
		return texts.PlanCopyOnOtherBranch(off.Dir, off.Branch, off.Other), true
	case off.Commit != "":
		return texts.PlanCopyDetached(off.Dir, off.Branch, off.Commit), true
	}
	return koewire.Text{}, false
}

// offBranchRemedy opens what the plan's owner is told of a step stopped
// for the git failure err when it is a working copy that is not on its
// branch (gitOnBranch), "" for any other: how its owner goes on. It is
// said first and in few words, so that it is read also where a stop's
// text is cut short (plan_status), before the copy's path and its branch.
func offBranchRemedy(err error) string {
	if _, ok := errors.AsType[*offBranchError](err); !ok {
		return ""
	}
	return "its working copy is off its branch: put it back on it and answer without a text (one with a text starts nothing meanwhile). "
}

// stopGit: git failed for err in the working copy of the step, at wt: what
// git said and, for a copy that is not on its branch, where it is and how
// to go on.
func stopGit(wt string, err error) stopCause {
	why := saidBy(err)
	text, off := offBranchText(err)
	if !off {
		text = texts.PlanStopGitFailed(wt, why)
	}
	return stopCause{koewire.PlanStopReasonGit, text, offBranchRemedy(err) + why}
}

// stopMergeUnresolved: the step's agent closed it with a merge still in
// conflict in files of its copy at wt. Each reader is named the first of
// them and how many more (filesNamed).
func stopMergeUnresolved(wt string, files []string) stopCause {
	list, more := filesNamed(files)
	text := texts.PlanStopMergeUnresolved(wt, list)
	if more > 0 {
		text = texts.PlanStopMergeUnresolvedMore(wt, list, more)
	}
	return stopCause{koewire.PlanStopReasonGit, text,
		"its agent closed it with a merge still in conflict in " + wt + ": " + filesTold(files) + ". Nothing was committed over it. " +
			"Answer it with what to keep and a fresh agent resolves them in its working copy, or skip it"}
}

// stopMergeFailed: the lane of the step could not be merged into the plan
// branch, for failure. Of a conflict its owner is told what can be done: a
// step an agent does (leaf) gets a fresh one that resolves it, and one
// that holds others has none.
func stopMergeFailed(lane *koewire.PlanLane, leaf bool, failure error) stopCause {
	conflict, ok := errors.AsType[*MergeConflict](failure)
	if !ok {
		return stopGit(lane.Path, failure)
	}
	what := "its branch " + lane.Branch + " could not be merged into the plan branch: " + conflictsIn(conflict.Files)
	if leaf {
		what += ". Answer it with what to keep and a fresh agent resolves them in its working copy, or skip it"
	} else {
		what += ". It holds other steps, so it has no agent: merge the plan branch into " + lane.Path + " by hand and answer it to try again, or skip it"
	}
	list, more := filesNamed(conflict.Files)
	text := texts.PlanStopMergeConflict(lane.Branch, lane.Path, list)
	if more > 0 {
		text = texts.PlanStopMergeConflictMore(lane.Branch, lane.Path, list, more)
	}
	return stopCause{koewire.PlanStopReasonGit, text, what}
}

// stopLeftovers: what the skipped step left uncommitted in its copy at wt
// could not be set aside, for err, so nothing starts there. Of a copy that
// is not on its branch a person is told that too, and where the copy is.
func stopLeftovers(wt string, err error) stopCause {
	why := saidBy(err)
	text := texts.PlanStopLeftoversNotSetAside(wt, why)
	if place, off := offBranchText(err); off {
		text = texts.PlanStopLeftoversOffBranch(place)
	}
	return stopCause{koewire.PlanStopReasonGit, text,
		offBranchRemedy(err) + "what it left uncommitted in " + wt + " could not be set aside, so nothing starts there: " + why + ". Answer it without a text to try again"}
}

// stopRounds: the review step s still has those blocking findings and the
// engine will not have them corrected: its rounds of corrections are spent,
// or (noRoom) the plan has no room for the steps of one more.
func stopRounds(s *koewire.PlanStep, blocking []koewire.PlanFinding, noRoom bool) stopCause {
	text := texts.PlanStopRoundsSpent(len(blocking), maxCorrectionRounds)
	why := "after " + strconv.Itoa(maxCorrectionRounds) + " rounds of corrections, so nothing more is corrected by itself"
	if noRoom {
		text = texts.PlanStopRoundsNoRoom(len(blocking), MaxSteps)
		why = "and the plan has no room for the steps of their correction (it is limited to " + strconv.Itoa(MaxSteps) + ")"
	}
	return stopCause{koewire.PlanStopReasonRounds, text,
		"its verdict still has blocking findings (" + strconv.Itoa(len(blocking)) + ") " + why +
			" (get_plan with `step` " + itoa(s.Number) + " gives the verdict in full). Answer it without a text to take the work as it is, " +
			"with `another_round` for one more correction of them and its review, with a text for a fresh reviewer to judge it again with " +
			"what you say, which leaves the plan's integration to the user, or skip it. Blocking: " +
			toldInOneLine(len(blocking), func(i int) string { return blocking[i].Text })}
}

// othersChanged are the files a working copy changed that are the step
// Owner's own.
type othersChanged struct {
	Owner stepPaths
	Files []string
}

// stopOthersFiles: the working copy of the step changed files that are
// other steps' own (changed, each with at least one file), so it is not
// delivered. agent says an agent did the step, so a fresh one can put them
// back. Each reader is named the first steps they are of and how many
// more (maxStepsNamed), and of each step its first files and how many
// more (filesWithin). The limit of the names is of the whole text, not of
// each step: all the lines of files share the characters one line has
// (maxSaid), and the steps whose files have no room left are counted with
// the steps that are not named.
func stopOthersFiles(changed []othersChanged, agent bool) stopCause {
	files := 0
	for _, c := range changed {
		files += len(c.Files)
	}
	named, _ := firstOf(changed, maxStepsNamed)
	told := make([]string, 0, len(named))
	owners := make([]koewire.Text, 0, len(named)+1)
	room := maxSaid
	for i, c := range named {
		// The first step is named whatever its files are; another one only
		// when its first file still fits whole.
		if i > 0 && utf8.RuneCountInString(c.Files[0]) > room {
			break
		}
		list, rest := filesWithin(c.Files, room)
		room -= utf8.RuneCountInString(list)
		told = append(told, filesCounted(list, rest)+" (of "+stepName(c.Owner.Number, c.Owner.Title)+")")
		owner := texts.PlanStopFilesOfStep(len(c.Files), int(c.Owner.Number), c.Owner.Title, list)
		if rest > 0 {
			owner = texts.PlanStopFilesOfStepMore(len(c.Files), int(c.Owner.Number), c.Owner.Title, list, rest)
		}
		owners = append(owners, owner)
	}
	more := len(changed) - len(owners)
	others := strings.Join(told, "; ")
	if more > 0 {
		others += "; and those of " + countWords(int64(more), "more step", "more steps")
	}
	undo := ""
	if agent {
		undo = "with a text for a fresh agent to put them back as they were, "
	}
	return stopCause{koewire.PlanStopReasonOwnership, texts.PlanStopOthersFiles(files, andMore(owners, more)),
		"its working copy changed files that are another step's (" + strconv.Itoa(files) + "), so it is not delivered: " +
			others + ". Answer it without a text to deliver it as it is, " + undo + "or skip it"}
}

// stopGrowth: the step's agent asked to add steps past the plan's limit of
// steps added while it runs (e), with the ways out.
func stopGrowth(e *growthError) stopCause {
	return stopCause{koewire.PlanStopReasonGrowth, texts.PlanStopGrowth(e.asked, e.added, e.limit),
		"its agent asked to add " + strconv.Itoa(e.asked) + " steps and " + saidBy(e) +
			". Raise the limit (update_plan with `max_added_steps`) or remove steps that have not started (remove_step), and answer it " +
			"without a text for a fresh agent to plan again; answer it with a text to tell that agent what to do instead; or skip it"}
}

// setStop stops the step s for cause: its stop, which travels with the
// step, and what it tells the plan's owner, which the plan's file keeps
// beside it when the stop's own text does not say it (StepPrivate.Told).
// It is the one place a step gets a stop.
func (r *Record) setStop(s *koewire.PlanStep, cause stopCause, now int64) {
	s.Stop = &koewire.PlanStop{Reason: cause.reason, Text: cause.text, At: now}
	told := cause.told
	if told == cause.text.Text {
		told = ""
	}
	r.setStepPrivate(s.ID, func(sp *StepPrivate) { sp.Told = told })
}

// liftStop takes the stop of the step s away, with what it told: the one
// place a step loses its stop.
func (r *Record) liftStop(s *koewire.PlanStep) {
	s.Stop = nil
	r.setStepPrivate(s.ID, func(sp *StepPrivate) { sp.Told = "" })
}

// stopTold is what the stop of the stopped step s tells the plan's owner
// through the tools, with how it is answered (stopCause.told). A stop an
// earlier engine recorded kept no such words apart: its text was written
// for that reader, and is what it tells.
func (r *Record) stopTold(s *koewire.PlanStep) string {
	if told := r.stepPrivate(s.ID).Told; told != "" {
		return told
	}
	return s.Stop.Text.Text
}

// StopTold is stopTold of the step s of the plan, "" when the plan has no
// such step or it is not stopped: what get_plan and the notice of a stop
// (stoppedEvent) give of it.
func StopTold(r *Record, s *koewire.PlanStep) string {
	if s == nil || s.Stop == nil {
		return ""
	}
	return r.stopTold(s)
}

// stopWords says in a few words why the step s is stopped, for the plan's
// owner: the kind of stop it is, before what it tells (stopTold).
func (r *Record) stopWords(s *koewire.PlanStep) string {
	reason := s.Stop.Reason
	switch reason {
	case koewire.PlanStopReasonQuestion:
		return "its agent asks"
	case koewire.PlanStopReasonCannot:
		return "its agent says it cannot be done as asked"
	case koewire.PlanStopReasonApproval:
		if r.approvalOf(s) != koewire.PlanApprovalCheckpoint {
			return "a contract to approve"
		}
		return "a checkpoint to accept"
	case koewire.PlanStopReasonCutOff:
		return "its agent was cut off twice"
	case koewire.PlanStopReasonAgent:
		return "its agent cannot be run"
	case koewire.PlanStopReasonGit:
		return "git failed in its working copy"
	case koewire.PlanStopReasonRounds:
		return "a review with blocking findings that are not corrected by themselves"
	case koewire.PlanStopReasonOwnership:
		return "it changed files that are another step's"
	case koewire.PlanStopReasonGrowth:
		return "its agent asked for more steps than the plan's limit of added steps"
	}
	return string(reason)
}
