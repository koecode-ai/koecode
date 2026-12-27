// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"fmt"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/wire/koewire"
)

// stepModel is the model of the plans made of steps, for whoever only
// reads one (planModel): what it needs, how its events and its status are
// worded. The step planner runs them (step_planner.go).
type stepModel struct{}

var _ planModel = stepModel{}

// StepOwnerFooter is what the owner's notice of an event of a plan made of
// steps tells it: which events it gets, how a stopped step is answered,
// that a turn ending with the plan still needing something leaves it
// blocked (and alerted), and where the rest is.
const StepOwnerFooter = "You are the owner of this plan: you get its stopped steps, its agents held, its blocks delivered to the plan branch, " +
	"its end (completed, needs attention or aborted) and its pauses for lack of disk, which Koe takes care of. " +
	"Answer a stopped step with answer_step: without a text it goes on as it is (a checkpoint is accepted, what failed is tried again; a question needs a text); " +
	"with one, a fresh agent does the step again and is given your text. A contract that waits is approved the same way, " +
	"which freezes it, or sent back with your reason. Decide yourself when the decision is not the user's. " +
	"skip_step gives the step up, and the plan goes on without it. What only the user can do, tell them. " +
	"If your turn ends with the plan still needing something, you are left blocked by it and the user is alerted. " +
	"The rest of its progress is in plan_status."

func (stepModel) words() modelWords {
	return modelWords{unit: "step", agents: "agent of a step", footer: StepOwnerFooter,
		news: "You will get [KoeCode] messages when a step stops and waits for you (answer_step or skip_step), " +
			"when an agent is held, when a block is delivered to the plan branch and when the plan ends; the rest of its progress is in plan_status."}
}

func (stepModel) working(p *koewire.Plan) bool { return stepsUnderway(p) }

func (stepModel) roleName(job AgentJob) string { return string(job.Role) }

func (stepModel) agentOf(rec *Record, job AgentJob, def string) string {
	return stepAgent(rec.Step(job.WorkStepID), def)
}

// folders is the folder of the plan's project, where every step works.
func (stepModel) folders(_ *koewire.Plan, project koewire.Project) []string {
	dir, issue := projectFolder(project)
	if issue != nil {
		return nil
	}
	return []string{dir}
}

func (stepModel) about(ev RunEvent, unitID string) RunEvent {
	ev.WorkStepID = unitID
	return ev
}

// needs: a launched plan needs every one of its stopped steps answered or
// skipped, with what any launched plan may need (launchedNeeds). Each stop
// is a need of its own: its key carries when it stopped.
func (stepModel) needs(rec *Record, owner PlanOwner) PlanNeeds {
	p := &rec.Plan
	return launchedNeeds(rec, owner, stepsMoved(p), func(need needMaker) []Need {
		var out []Need
		for i := range p.Steps {
			s := &p.Steps[i]
			if s.Stop == nil {
				continue
			}
			n := need(NeedStepStopped, s.Stop.At, s.ID, string(s.Stop.Reason), strconv.FormatInt(s.Stop.At, 10))
			n.WorkStepID = s.ID
			out = append(out, n)
		}
		return out
	})
}

// stepsMoved is the last moment the launched plan moved, in milliseconds:
// the last start, end, skip or stop of a step, or its own start; a need
// with no time of its own began then.
func stepsMoved(p *koewire.Plan) int64 {
	ms := deref(p.StartedAt)
	for i := range p.Steps {
		s := &p.Steps[i]
		ms = max(ms, deref(s.StartedAt), deref(s.FinishedAt), deref(s.SkippedAt))
		if s.Stop != nil {
			ms = max(ms, s.Stop.At)
		}
	}
	if ms == 0 {
		ms = p.CreatedAt
	}
	return ms
}

func (stepModel) eventUnit(rec *Record, ev RunEvent) (int64, string, bool) {
	if s := rec.Step(ev.WorkStepID); s != nil {
		return s.Number, s.Title, true
	}
	return 0, "", false
}

// addedStays says, for the stopped step s, what its owner must know before
// it skips it: the steps its agent added behind it are the plan's, so they
// stay and run when the step is skipped (those it added inside its own
// step are skipped with it). "" when it added none that would.
func (r *Record) addedStays(s *koewire.PlanStep) string {
	var numbers []string
	for i := range r.Plan.Steps {
		// Those it added inside one it added go with that one.
		k := &r.Plan.Steps[i]
		if deref(k.AddedBy) == s.ID && parentOf(k) == parentOf(s) && !stepSettled(k) {
			numbers = append(numbers, "#"+itoa(k.Number))
		}
	}
	if len(numbers) == 0 {
		return ""
	}
	return " What its agent added behind it (" + strings.Join(numbers, ", ") + ", with what they hold) is the plan's: skip_step leaves it in the plan, " +
		"to run; remove_step takes out first what is not to run."
}

// stoppedFor is why the event's step is stopped now, as « (…)»; "" when it
// is not.
func stoppedFor(rec *Record, stepID string) string {
	if s := rec.Step(stepID); s != nil && s.Stop != nil {
		return " (" + rec.stopWords(s) + ")"
	}
	return ""
}

// eventLine: a step stopped, a block delivered, and the plan's end. What
// the step's agent wrote (its question, its reason) goes inside the data
// mark.
func (stepModel) eventLine(rec *Record, ev RunEvent, f eventFacts) string {
	switch ev.Kind {
	case RunBlocked:
		line := f.unitName(0, "step") + ": STOPPED" + stoppedFor(rec, ev.WorkStepID) + " — " + provenance.Data(f.source, ev.Question) +
			" (answer_step to let it go on, or skip_step)"
		if s := rec.Step(ev.WorkStepID); s != nil && s.Stop != nil {
			line += rec.addedStays(s)
		}
		return line
	case RunDelivered:
		return f.unitName(0, "step") + ": delivered — " + deliveredTo(rec) + " News: it needs nothing from you, and the plan goes on."
	case RunFinished:
		if ev.Status == koewire.PlanStatusCompleted {
			return "plan completed: every step done or skipped. " + completedLeaves(rec)
		}
		if ev.Status == koewire.PlanStatusAborted {
			return planAbortedLine
		}
		return "plan needs attention: nothing can move until its stopped steps are answered or skipped"
	}
	return ""
}

// completedLeaves says where the completed plan made of steps rec leaves
// its work and what is done with it, "" of a plan that is not completed:
// the one place that says it. The notice of its end, plan_status, get_plan
// (CompletedLeaves) and the plan's document give these words, which are
// what any completed plan is told (reviewAndIntegrate) and what
// integrate_plan does; of an unreviewed plan, also what integrate_plan
// answers before it integrates anything (unreviewedNotice).
func completedLeaves(rec *Record) string {
	if rec.Plan.Status != koewire.PlanStatusCompleted {
		return ""
	}
	leaves := reviewAndIntegrate(rec)
	if notice := rec.unreviewedNotice(); notice != "" {
		leaves += " " + notice
	}
	return leaves
}

// deliveredTo says where a block of the plan rec that was delivered left
// its work: the plan branch, in the plan's worktree, where it can be tried
// before the plan ends.
func deliveredTo(rec *Record) string {
	run := rec.Plan.Run
	if run == nil {
		return "its work is merged into the plan branch."
	}
	paths := make([]string, 0, len(run.Worktrees))
	for _, w := range run.Worktrees {
		paths = append(paths, w.Path)
	}
	return "its work, with that of the steps it holds, is merged into the plan branch " + run.Branch +
		" and can be tried from the plan's worktree (" + strings.Join(paths, ", ") + ")."
}

// CompletedLeaves is completedLeaves, for get_plan.
func CompletedLeaves(rec *Record) string { return completedLeaves(rec) }

func (stepModel) eventBrief(rec *Record, ev RunEvent, f eventFacts) (string, bool) {
	step := f.briefPrefix()
	switch ev.Kind {
	case RunBlocked:
		return step + "STOPPED" + stoppedFor(rec, ev.WorkStepID), true
	case RunStepDone:
		return step + "done", true
	case RunDelivered:
		return step + "delivered to the plan branch", true
	case RunStepRelaunched:
		return step + "its agent was cut off; a fresh one is launched, once — " + provenance.Data(f.source, oneLine(ev.Reason, 80)), true
	case RunStepCorrection:
		return step + "review with " + ev.Reason, true
	case RunStepsAdded:
		return step + "its agent added " + ev.Reason + " steps to the plan", true
	case RunStepsEdited:
		return "its owner " + ev.Reason, true
	}
	return "", false
}

func (stepModel) needLine(rec *Record, n Need) (string, bool) {
	if n.Kind != NeedStepStopped {
		return "", false
	}
	return RunEventLine(rec, stoppedEvent(rec, n.WorkStepID)), true
}

// stoppedEvent is the event of the stop of that step of the plan, with
// what the stop tells the plan's owner (Record.stopTold). It is the one
// maker of the event of a stopped step: the notice of a stop, whatever
// stopped it, and the line of the need it leaves say the same.
func stoppedEvent(rec *Record, stepID string) RunEvent {
	return RunEvent{Kind: RunBlocked, PlanID: rec.Plan.ID, WorkStepID: stepID, Question: StopTold(rec, rec.Step(stepID))}
}

// stepStatusOrder is the order plan_status counts the steps in.
var stepStatusOrder = []koewire.PlanStepStatus{
	koewire.PlanStepStatusDone, koewire.PlanStepStatusRunning, koewire.PlanStepStatusStopped,
	koewire.PlanStepStatusReady, koewire.PlanStepStatusPending, koewire.PlanStepStatusSkipped,
}

// stepCounts is how many of the board's steps an agent does are in each
// status, and how many they are (StepTree.agentStep: the one reading of «an
// agent does this step», so a step its agent is splitting counts, and
// counts as running). A step that holds others is not counted: its status
// is theirs (one stopped step would read as two), and it is done when they
// are.
func stepCounts(p *koewire.Plan) (counts map[koewire.PlanStepStatus]int, total int) {
	t := TreeOf(p)
	counts = map[koewire.PlanStepStatus]int{}
	for i := range p.Steps {
		s := &p.Steps[i]
		if !t.agentStep(s) {
			continue
		}
		total++
		if s.Status != nil {
			counts[*s.Status]++
		}
	}
	return counts, total
}

// status: how many of the steps an agent does are in each status; of a
// completed plan, where its work is and how it is integrated
// (completedLeaves); what its agents spent so far (SpendLine); the stopped ones with why and what
// their owner must know (inside the data mark), those an agent works on,
// and what each review found (Record.ReviewLine).
func (stepModel) status(rec *Record, p *koewire.Plan) statusParts {
	counts, total := stepCounts(p)
	var parts []string
	for _, s := range stepStatusOrder {
		if counts[s] > 0 {
			parts = append(parts, strconv.Itoa(counts[s])+" "+string(s))
		}
	}
	out := statusParts{
		head:         []string{fmt.Sprintf("Steps (%d, those an agent does): %s.", total, strings.Join(parts, ", "))},
		blockedTitle: "Stopped (answer_step or skip_step):",
	}
	// A completed plan says its mark with how it is integrated.
	if leaves := completedLeaves(rec); leaves != "" {
		out.head = append(out.head, "Completed: "+leaves)
	} else if line := rec.UnreviewedLine(); line != "" {
		out.head = append(out.head, line)
	}
	if added := AddedSteps(p); added > 0 {
		out.head = append(out.head, fmt.Sprintf("Added by its agents while it runs: %d of the %d steps it allows (update_plan with `max_added_steps`).",
			added, MaxAddedSteps(p)))
	}
	if spent := rec.SpendLine(); spent != "" {
		out.head = append(out.head, "Spent so far: "+spent+" (get_plan gives each step's).")
	}
	for i := range rec.Plan.Steps {
		s := &rec.Plan.Steps[i]
		if found := rec.ReviewLine(s); found != "" {
			out.reviews = append(out.reviews, "- "+shortStepName(s)+" "+found)
		}
	}
	stopped, working := rec.stoppedAndWorking()
	for _, s := range stopped {
		out.blocked = append(out.blocked, "- "+shortStepName(s)+" ("+rec.stopWords(s)+"): "+
			provenance.Data(unitSource("step", s.Number, p.Number), oneLine(rec.stopTold(s), 150))+rec.addedStays(s))
	}
	for _, s := range working {
		out.running = append(out.running, "- "+shortStepName(s)+relaunchedWords(s))
	}
	return out
}

// shortStepName names the step s where many steps are listed in a few
// lines (plan_status, the steps no review covers): its title as a label,
// clipped.
func shortStepName(s *koewire.PlanStep) string {
	return stepName(s.Number, ids.Clip(provenance.Label(s.Title), 50))
}

// stoppedAndWorking are the plan's steps that are stopped, which wait for
// its owner, and those an agent works on now, each in plan order: the one
// reading of both for plan_status and for the plan's document.
func (r *Record) stoppedAndWorking() (stopped, working []*koewire.PlanStep) {
	t, status := TreeOf(&r.Plan), StepStatuses(&r.Plan)
	for i := range r.Plan.Steps {
		s := &r.Plan.Steps[i]
		switch {
		case s.Stop != nil:
			stopped = append(stopped, s)
		case t.agentStep(s) && status[s.ID] == koewire.PlanStepStatusRunning:
			working = append(working, s)
		}
	}
	return stopped, working
}

// relaunchedWords says, of a step an agent works on, that its agent is the
// one launched after a cut-off; "" when it is not.
func relaunchedWords(s *koewire.PlanStep) string {
	if deref(s.Relaunched) {
		return ", relaunched after a cut-off"
	}
	return ""
}

func (stepModel) progress(p *koewire.Plan) string {
	counts, total := stepCounts(p)
	return fmt.Sprintf("%d/%d steps done or skipped, %d running, %d stopped",
		counts[koewire.PlanStepStatusDone]+counts[koewire.PlanStepStatusSkipped], total, counts[koewire.PlanStepStatusRunning], counts[koewire.PlanStepStatusStopped])
}
