// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"math"
	"strconv"
	"strings"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/wire/koewire"
)

// The plan tools on the plans' service: a failure is "<tool> failed: <text>"
// and a success the response as JSON.
//
// Ids are lower-case UUIDs, the time limit without a plan's own is
// plans.AgentTimeoutDefault.

// planTools are the plan tools and what each does once the project (and,
// for most, the plan) is resolved.
var planTools = map[string]func(*Tools, *planCall) (map[string]any, error){
	"list_plans":     (*Tools).listPlans,
	"get_plan":       (*Tools).getPlan,
	"create_plan":    (*Tools).createPlan,
	"update_plan":    (*Tools).updatePlan,
	"add_steps":      (*Tools).addSteps,
	"update_step":    (*Tools).updateStep,
	"remove_step":    (*Tools).removeStep,
	"plan_templates": (*Tools).planTemplates,
	"answer_step":    (*Tools).answerStep,
	"skip_step":      (*Tools).skipStep,
	"archive_plan":   (*Tools).archivePlan,
	"delete_plan":    (*Tools).deletePlan,
	"start_plan":     (*Tools).startPlan,
	"integrate_plan": (*Tools).integratePlan,
	"pause_plan":     (*Tools).pausePlan,
	"resume_plan":    (*Tools).resumePlan,
	"abort_plan":     (*Tools).abortPlan,
	"set_plan_owner": (*Tools).setPlanOwner,
}

// toolsWithoutPlan are the plan tools that run on the project, before any
// plan is resolved.
var toolsWithoutPlan = map[string]bool{"list_plans": true, "create_plan": true, "delete_plan": true, "plan_templates": true}

func (t *Tools) addPlanTools() {
	for name, fn := range planTools {
		t.funcs[name] = t.planTool(name, fn)
	}
}

// planCall is one plan tool's call, its project and plan resolved.
type planCall struct {
	Call
	args    Args
	project koewire.Project
	// rec is the plan the call is about (all but toolsWithoutPlan).
	rec plans.Record
}

// planTool prepares the call of one plan tool: a plan agent is pinned to its
// job's plan, the project is the one asked for or the caller's, and the plan
// the one asked for or the project's only open one.
func (t *Tools) planTool(name string, fn func(*Tools, *planCall) (map[string]any, error)) toolFunc {
	unavailable := unless("plans are not available", func() bool { return t.deps.Plans != nil && t.deps.Sessions != nil })
	return jsonTool(name, nil, unavailable, func(c Call, args Args) (map[string]any, error) {
		pc := &planCall{Call: c, args: args}
		if c.Job != "" {
			// A plan agent works on its own plan, whatever it passes.
			rec, ok := t.jobPlan(c.Job)
			if !ok {
				return nil, toolFailure("the plan of this step no longer exists")
			}
			pc.args = Args{}
			for k, v := range args {
				pc.args[k] = v
			}
			pc.args["project"], pc.args["plan"] = rec.Plan.ProjectID, rec.Plan.ID
		}
		project, failure := t.resolveProject(c.Session, pc.args.str("project"))
		if failure != "" {
			return nil, toolFailure(failure)
		}
		pc.project = project
		if !toolsWithoutPlan[name] {
			rec, err := t.deps.Plans.ResolvePlan(project.ID, planRef(pc.args["plan"]))
			if err != nil {
				return nil, err
			}
			pc.rec = rec
		}
		return fn(t, pc)
	})
}

// jobPlan is the plan of the calling plan agent's job.
func (t *Tools) jobPlan(jobID string) (plans.Record, bool) {
	if t.deps.Jobs == nil {
		return plans.Record{}, false
	}
	job, ok := t.deps.Jobs.Job(jobID)
	if !ok {
		return plans.Record{}, false
	}
	rec, err := t.deps.Plans.Store().Get(job.PlanID)
	return rec, err == nil
}

// actor is who calls, as the plans' service sees it: the orchestrator, else
// the calling session, else the user.
func (c *planCall) actor() plans.Actor {
	switch {
	case c.Role == catalog.RoleOrchestrator:
		return plans.Actor{Kind: plans.ActorOrchestrator, SessionID: c.Session}
	case c.Session != "":
		return plans.Actor{Kind: plans.ActorSession, SessionID: c.Session}
	}
	return plans.Actor{Kind: plans.ActorUser}
}

// ---------------------------------------------------------------------------
// Reading

func (t *Tools) listPlans(pc *planCall) (map[string]any, error) {
	list := []any{}
	for _, rec := range t.deps.Plans.List(pc.project.ID) {
		list = append(list, planSummary(&rec))
	}
	return map[string]any{"project": pc.project.Name, "plans": list}, nil
}

func (t *Tools) getPlan(pc *planCall) (map[string]any, error) {
	rec, overlaps, err := t.deps.Plans.Get(pc.rec.Plan.ID)
	if err != nil {
		return nil, err
	}
	if ref, ok := planRefOK(pc.args["step"]); ok {
		return t.stepDetail(&rec, ref)
	}
	return t.planDetail(&rec, pc.project, overlaps), nil
}

// ---------------------------------------------------------------------------
// Definition

func (t *Tools) createPlan(pc *planCall) (map[string]any, error) {
	title := strings.TrimSpace(pc.args.str("title"))
	if title == "" {
		return nil, toolFailure("missing `title`")
	}
	f, err := planFields(pc.args)
	if err != nil {
		return nil, err
	}
	f.Title = &title
	if goal, ok := pc.args.strOK("goal"); ok {
		f.Goal = &goal
	}
	if raw := pc.args["steps"]; raw != nil {
		if f.Steps, err = stepsArg(raw); err != nil {
			return nil, err
		}
	}
	rec, others, err := t.deps.Plans.CreatePlan(pc.actor(), pc.project.ID, f)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"success": true, "plan": planSummary(&rec)}
	if len(others) > 0 {
		names := make([]string, len(others))
		for i := range others {
			names[i] = strconv.FormatInt(others[i].Plan.Number, 10) + " «" + others[i].Plan.Title + "»"
		}
		out["note"] = "The project has other open plans (" + strings.Join(names, ", ") + "): pass `plan: " +
			strconv.FormatInt(rec.Plan.Number, 10) + "` in every call about this one. It can run alongside them only in separate folders."
	}
	return out, nil
}

func (t *Tools) updatePlan(pc *planCall) (map[string]any, error) {
	f, err := planFields(pc.args)
	if err != nil {
		return nil, err
	}
	if title, ok := pc.args.strOK("title"); ok {
		f.Title = &title
	}
	if goal, ok := pc.args.strOK("goal"); ok {
		f.Goal = &goal
	}
	edits, err := textEdits(pc.args, "goal")
	if err != nil {
		return nil, err
	}
	f.GoalEdits = edits["goal"]
	rec, err := t.deps.Plans.UpdatePlan(pc.actor(), pc.rec.Plan.ID, f)
	if err != nil {
		return nil, err
	}
	return saved(&rec), nil
}

// planFields are a plan's time limit and models from the arguments.
func planFields(args Args) (plans.PlanFields, error) {
	var f plans.PlanFields
	if v, ok := args["agent_timeout_minutes"]; ok {
		m, err := minutesArg(v)
		if err != nil {
			return f, err
		}
		f.AgentTimeoutMinutes = &m
	}
	if v, ok := args["max_added_steps"]; ok {
		// null goes back to the engine's default, which the service takes
		// as a negative one.
		n, err := wholeArg(v, -1, "max_added_steps must be a whole number of steps")
		if err != nil {
			return f, err
		}
		f.MaxAddedSteps = &n
	}
	return f, nil
}

// Launcher starts a plan, runs its lifecycle
// (plans.RunService).
type Launcher interface {
	Start(planID string, actor plans.Actor) (plans.StartResult, error)
	Pause(planID string) (plans.Record, error)
	ResumeAs(planID string, actor plans.Actor) (plans.Record, error)
	AbortAs(planID string, actor plans.Actor) (plans.Record, error)
	IntegrateAs(planID string, actor plans.Actor, acceptUnreviewed bool) (plans.Record, error)
	MarkIntegratedAs(planID string, actor plans.Actor) (plans.Record, error)
	ReassignOwner(planID string, to plans.PlanOwner, actor plans.Actor) (plans.Record, error)
	Owner(rec *plans.Record) plans.PlanOwner
	// RecentEvents are the plan's last events, for plan_status.
	RecentEvents(planID string) []plans.RecentEvent
	// LoadWait is the plan's wait for the machine's load, for
	// plan_status: since when and why; false when it does not wait.
	LoadWait(planID string) (time.Time, string, bool)
}

// errNoRunner is the refusal of the plan's run tools on an engine that runs
// no plans.
const errNoRunner = toolFailure("plans cannot be started: this engine runs no plans")

// lifecycle acts on the plan and returns its new status.
func (t *Tools) lifecycle(pc *planCall, act func(l Launcher, planID string) (plans.Record, error)) (map[string]any, error) {
	if t.deps.Launcher == nil {
		return nil, errNoRunner
	}
	rec, err := act(t.deps.Launcher, pc.rec.Plan.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "status": plans.AppStatus(rec.Plan.Status)}, nil
}

func (t *Tools) pausePlan(pc *planCall) (map[string]any, error) {
	return t.lifecycle(pc, Launcher.Pause)
}

func (t *Tools) resumePlan(pc *planCall) (map[string]any, error) {
	return t.lifecycle(pc, func(l Launcher, planID string) (plans.Record, error) { return l.ResumeAs(planID, pc.actor()) })
}

func (t *Tools) abortPlan(pc *planCall) (map[string]any, error) {
	return t.lifecycle(pc, func(l Launcher, planID string) (plans.Record, error) { return l.AbortAs(planID, pc.actor()) })
}

// integratePlan runs integrate_plan; with by_hand it only marks merged a plan
// the user integrated by hand. A plan with changes that no review covers is
// integrated only with accept_unreviewed: without it the engine integrates
// nothing, and its refusal says which steps they are. Its note is what the
// plan's file keeps of how it was integrated, in the engine's one wording
// (IntegratedNote): what was removed, and which branch stays and why.
func (t *Tools) integratePlan(pc *planCall) (map[string]any, error) {
	if t.deps.Launcher == nil {
		return nil, errNoRunner
	}
	act, err := t.koePlanAction(pc, autonomy.PlanActionIntegrate)
	if err != nil {
		return nil, err
	}
	integrate := func(planID string, actor plans.Actor) (plans.Record, error) {
		return t.deps.Launcher.IntegrateAs(planID, actor, pc.args.flag("accept_unreviewed"))
	}
	if pc.args.flag("by_hand") {
		integrate = t.deps.Launcher.MarkIntegratedAs
	}
	rec, err := integrate(pc.rec.Plan.ID, pc.actor())
	if err != nil {
		return nil, err
	}
	act.done(rec.Plan.Status)
	return map[string]any{
		"success": true,
		"status":  plans.AppStatus(rec.Plan.Status),
		"note":    rec.IntegratedNote(),
	}, nil
}

// setPlanOwner reassigns the owner of a launched plan, the one its events
// are for: `owner` is «koe», «user» or a session (UUID or exact name) of
// the plan's project. The user, Koe or the current owner may ask; the
// refusals give their reason.
func (t *Tools) setPlanOwner(pc *planCall) (map[string]any, error) {
	if t.deps.Launcher == nil {
		return nil, errNoRunner
	}
	ref := strings.TrimSpace(pc.args.str("owner"))
	if ref == "" {
		return nil, toolFailure("missing `owner`: «koe», «user» or a session of the plan's project (UUID or exact name)")
	}
	var to plans.PlanOwner
	switch {
	case strings.EqualFold(ref, "koe"):
		to = plans.KoeOwner
	case strings.EqualFold(ref, "user"):
		to = plans.UserOwner
	default:
		s, ok := t.planOwnerSession(pc.rec.Plan.ProjectID, ref)
		if !ok {
			return nil, toolFailure("no session '" + ref + "' on this engine: the owner must be «koe», «user» or a session of the plan's project")
		}
		to = plans.SessionOwner(s.ID)
	}
	rec, err := t.deps.Launcher.ReassignOwner(pc.rec.Plan.ID, to, pc.actor())
	if err != nil {
		return nil, err
	}
	o := t.deps.Launcher.Owner(&rec)
	owner := string(o.Kind)
	if id := o.Session(); id != "" {
		owner = id
		if s, ok := t.deps.Sessions.Session(id); ok {
			owner = s.Name
		}
	}
	note := "The owner gets the plan's events that need it (a step stopped, an agent held, the plan finished) from now on."
	if o.Kind == koewire.PlanOwnerKindUser {
		note = "The plan is the user's: what it needs goes to «What's waiting for you», and no session gets its events."
	}
	return map[string]any{
		"success": true,
		"owner":   owner,
		"note":    note,
	}, nil
}

// planOwnerSession finds the session ref (UUID or exact name, regardless of
// case) for a plan's owner: one of the project's first, else any of the
// engine, which the run service refuses with its reason.
func (t *Tools) planOwnerSession(projectID, ref string) (koewire.Session, bool) {
	var inProject []koewire.Session
	for _, s := range t.deps.Sessions.Sessions() {
		if s.ProjectID != nil && ids.Norm(*s.ProjectID) == ids.Norm(projectID) {
			inProject = append(inProject, s)
		}
	}
	if s, ok := findByRef(inProject, ref, idOfSession, nameOfSession); ok {
		return s, true
	}
	return t.findSessionStrict(ref)
}

func (t *Tools) startPlan(pc *planCall) (map[string]any, error) {
	if t.deps.Launcher == nil {
		return nil, errNoRunner
	}
	act, err := t.koePlanAction(pc, autonomy.PlanActionStart)
	if err != nil {
		return nil, err
	}
	res, err := t.deps.Launcher.Start(pc.rec.Plan.ID, pc.actor())
	if err != nil {
		return nil, err
	}
	act.done(res.Record.Plan.Status)
	p := &res.Record.Plan
	branch, worktrees := "", []string{}
	if p.Run != nil {
		branch = p.Run.Branch
		for _, w := range p.Run.Worktrees {
			worktrees = append(worktrees, w.Path)
		}
	}
	out := map[string]any{
		"success":   true,
		"status":    plans.AppStatus(p.Status),
		"branch":    branch,
		"worktrees": worktrees,
		"note":      plans.LaunchNote(),
	}
	if res.Warning != "" {
		out["warning"] = res.Warning
	}
	return out, nil
}

// PlanActions are the checks by Koe's plan rules on its plan actions in a
// turn the user did not open, and their log (autonomy.DecisionService).
type PlanActions interface {
	PlanActionCheck(action autonomy.PlanAction, f autonomy.PlanActionFacts) string
	LogPlanAction(action autonomy.PlanAction, f autonomy.PlanActionFacts, refusal string)
}

// koePlanAction checks what Koe does alone: when Koe calls integrate_plan or
// start_plan in a turn the user did not open (a digest, a peer message, a
// task), Koe's plan rules must allow it. A refusal is logged and returned with
// the rule's text; nil when the call is not Koe acting alone, which goes on as
// always. Of a plan made of steps the rules read what the plan itself says
// of what Koe integrates on its own (Record.OwnIntegration), the reading
// get_plan gives.
func (t *Tools) koePlanAction(pc *planCall, action autonomy.PlanAction) (*koeAction, error) {
	if pc.Role != catalog.RoleOrchestrator || t.turnByUser(pc.Session) {
		return nil, nil
	}
	p := &pc.rec.Plan
	f := autonomy.PlanActionFacts{
		PlanID: p.ID, ProjectID: p.ProjectID, Number: p.Number, Title: p.Title,
		AcceptUnreviewed: pc.args.flag("accept_unreviewed"),
		IsMerged: func(id string) bool {
			rec, err := t.deps.Plans.Store().Get(id)
			return err == nil && rec.Plan.Status == koewire.PlanStatusMerged
		},
	}
	own := pc.rec.OwnIntegration()
	f.Steps = autonomy.StepsFacts{Meets: own.Allowed(), Unmet: own.Why()}
	if t.deps.PlanActions == nil {
		return nil, toolFailure(string(action) + " refused: you are acting on your own (this turn was not opened by the user) and Koe's plan rules are not available. Ask the user with post_decision.")
	}
	refusal := t.deps.PlanActions.PlanActionCheck(action, f)
	if refusal != "" {
		t.deps.PlanActions.LogPlanAction(action, f, refusal)
		return nil, toolFailure(string(action) + " refused: you are acting on your own (this turn was not opened by the user) and " + refusal + ". Ask the user with post_decision.")
	}
	return &koeAction{actions: t.deps.PlanActions, action: action, facts: f, before: p.Status}, nil
}

// koeAction is an action Koe takes alone, logged once the
// plan's status changed.
type koeAction struct {
	actions PlanActions
	action  autonomy.PlanAction
	facts   autonomy.PlanActionFacts
	before  koewire.PlanStatus
}

func (a *koeAction) done(after koewire.PlanStatus) {
	if a == nil || after == a.before {
		return
	}
	a.actions.LogPlanAction(a.action, a.facts, "")
}

func (t *Tools) archivePlan(pc *planCall) (map[string]any, error) {
	rec, err := t.deps.Plans.Archive(pc.actor(), pc.rec.Plan.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "plan": planSummary(&rec)}, nil
}

// deletePlan is the orchestrator's only (the catalogue already hides it from
// the rest; this is a second lock), with an explicit plan.
func (t *Tools) deletePlan(pc *planCall) (map[string]any, error) {
	if pc.Role != catalog.RoleOrchestrator {
		return nil, toolFailure("delete_plan is only available to the orchestrator; ask the user to delete it from the Plan tab of the project's main session")
	}
	if v, ok := pc.args["plan"]; !ok || v == nil {
		return nil, toolFailure("delete_plan needs an explicit `plan` (UUID or number)")
	}
	rec, err := t.deps.Plans.ResolvePlan(pc.project.ID, planRef(pc.args["plan"]))
	if err != nil {
		return nil, err
	}
	if _, err := t.deps.Plans.Delete(pc.actor(), rec.Plan.ID); err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "deleted": "Plan " + strconv.FormatInt(rec.Plan.Number, 10) + " «" + rec.Plan.Title + "»"}, nil
}

// ---------------------------------------------------------------------------
// Review

// minutesArg reads a number of minutes: a number, a numeric string or null;
// null (and 0) go back to the default, which the service takes as 0.
func minutesArg(v any) (int64, error) {
	return wholeArg(v, 0, "agent_timeout_minutes must be a whole number of minutes")
}

// wholeArg is a whole number given as a number or a numeric string; null
// is none, and anything else the failure.
func wholeArg(v any, none int64, failure string) (int64, error) {
	switch n := v.(type) {
	case nil:
		return none, nil
	case float64:
		if !math.IsNaN(n) && !math.IsInf(n, 0) {
			return int64(n), nil
		}
	case string:
		if m, err := strconv.ParseInt(trimSpaces(n), 10, 64); err == nil {
			return m, nil
		}
	default:
		if m, ok := wholeNumber(v); ok {
			return m, nil
		}
	}
	return 0, toolFailure(failure)
}

// planRefOK reads a reference: a string, or a number agents send where a
// reference is expected ("plan": 2, "depends_on": [1, 3]).
func planRefOK(v any) (string, bool) {
	switch n := v.(type) {
	case string:
		return n, true
	case float64:
		return strconv.FormatFloat(n, 'f', -1, 64), true
	}
	if m, ok := wholeNumber(v); ok {
		return strconv.FormatInt(m, 10), true
	}
	return "", false
}

// planRef is planRefOK's reference, "" when there is none.
func planRef(v any) string {
	s, _ := planRefOK(v)
	return s
}

// refList reads a list of references, or a single one.
func refList(v any) []string {
	items, ok := v.([]any)
	if !ok {
		if s, ok := planRefOK(v); ok {
			return []string{s}
		}
		return nil
	}
	out := []string{}
	for _, item := range items {
		if s, ok := planRefOK(item); ok {
			out = append(out, s)
		}
	}
	return out
}

// trimSpaces trims spaces and tabs (Swift's .whitespaces).
func trimSpaces(s string) string { return strings.Trim(s, " \t") }

// ---------------------------------------------------------------------------
// Responses

// saved is the response of a definition tool: success and the plan.
func saved(rec *plans.Record) map[string]any {
	return map[string]any{"success": true, "plan": planSummary(rec)}
}

// planSummary is what the tools tell of a plan in a list.
func planSummary(rec *plans.Record) map[string]any {
	p := &rec.Plan
	sum := map[string]any{
		"id":     p.ID,
		"number": p.Number,
		"title":  p.Title,
		"status": plans.AppStatus(p.Status),
	}
	// A plan made of steps says how many it has.
	if plans.HasSteps(p) {
		sum["steps"] = len(p.Steps)
	}
	return sum
}

// planDetail is a plan whole: the summary, the plan's settings, the plans on
// the same folders and its steps.
func (t *Tools) planDetail(rec *plans.Record, project koewire.Project, overlaps []koewire.PlanFolderOverlap) map[string]any {
	board := plans.Board(rec)
	p := &board
	dict := planSummary(rec)
	dict["project"] = project.Name
	dict["goal"] = p.Goal
	if p.AgentTimeoutMinutes != nil {
		dict["agent_timeout_minutes"] = *p.AgentTimeoutMinutes
		dict["agent_timeout_source"] = "plan"
	} else {
		dict["agent_timeout_minutes"] = plans.AgentTimeoutDefault
		dict["agent_timeout_source"] = "app setting"
	}
	if plans.HasSteps(p) {
		dict["added_steps"], dict["max_added_steps"] = plans.AddedSteps(p), plans.MaxAddedSteps(p)
	}
	if p.SleepMs != nil && *p.SleepMs >= 60_000 {
		dict["mac_slept_minutes"] = *p.SleepMs / 60_000
	}
	if len(overlaps) > 0 {
		list := make([]any, len(overlaps))
		for i, o := range overlaps {
			list[i] = map[string]any{"plan": o.Number, "title": o.Title, "status": plans.AppStatus(o.Status), "folders": o.Folders}
		}
		dict["overlaps"] = list
	}
	if plans.HasSteps(p) {
		dict["steps"] = stepsOutline(rec, plans.TreeOf(p), "")
		// Which of its steps changed files that no review covers.
		if line := rec.UnreviewedLine(); line != "" {
			dict["unreviewed"] = line
		}
		// What its agents spent so far, added up over its steps.
		if spent := rec.SpendLine(); spent != "" {
			dict["spent"] = spent
		}
		// And that sum by the template of its steps, when they have one:
		// the entry without `template` is of the steps that have none.
		if groups := rec.SpendByTemplate(); len(groups) > 0 {
			by := make([]any, len(groups))
			for i, g := range groups {
				item := map[string]any{"spent": g.Line}
				if g.Template != "" {
					item["template"] = g.Template
				}
				by[i] = item
			}
			dict["spent_by_template"] = by
		}
		// Completed: where its work is and how it is integrated.
		if leaves := plans.CompletedLeaves(rec); leaves != "" {
			dict["completed"] = leaves
		}
		// Whether Koe may integrate it on its own and, when not, what of
		// it fails: the reading Koe's check of integrate_plan decides with
		// (koePlanAction), derived here and never saved.
		own := rec.OwnIntegration()
		reading := map[string]any{"allowed": own.Allowed()}
		if !own.Allowed() {
			reading["why"] = own.Why()
		}
		dict["koe_may_integrate"] = reading
	}
	return dict
}
