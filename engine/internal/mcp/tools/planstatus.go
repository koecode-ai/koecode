// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"cmp"
	"slices"
	"strings"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/wire/koewire"
)

// plan_status is a short summary of a plan, read only: the routine events
// reach no session, so the plan's owner and Koe read them here. With a
// plan, plans.StatusReport; without one, a line per launched plan of the
// engine (Koe) or of the caller's project (a session), or of the project
// passed.
func (t *Tools) addPlanStatus() {
	unavailable := unless("plans are not available", func() bool { return t.deps.Plans != nil && t.deps.Sessions != nil })
	t.funcs["plan_status"] = tool("plan_status", toolSpec{unavailable: unavailable}, func(c Call, args Args) (*koewire.McpCallResult, error) {
		ref := planRef(args["plan"])
		query := args.str("project")
		if ref == "" {
			text, err := t.planStatusLines(c, query)
			if err != nil {
				return nil, err
			}
			return Text(text), nil
		}
		rec, err := t.statusPlan(c, query, ref)
		if err != nil {
			return nil, err
		}
		in := plans.StatusInput{Project: planProjectName(&rec, t.deps.Sessions.Project), Owner: t.planOwnerName(&rec)}
		if t.deps.Launcher != nil {
			in.Events = t.deps.Launcher.RecentEvents(rec.Plan.ID)
			if since, why, ok := t.deps.Launcher.LoadWait(rec.Plan.ID); ok {
				in.LoadWait, in.LoadWaitReason = since, why
			}
		}
		return Text(plans.StatusReport(&rec, in)), nil
	})
}

// statusPlan is the plan ref of the project asked for or the caller's;
// Koe, which has no project, may name the plan by its UUID alone.
func (t *Tools) statusPlan(c Call, query, ref string) (plans.Record, error) {
	if query == "" && c.Role == catalog.RoleOrchestrator && ids.IsUUID(ref) {
		if rec, err := t.deps.Plans.Store().Get(ref); err == nil {
			return rec, nil
		}
	}
	project, failure := t.resolveProject(c.Session, query)
	if failure != "" {
		return plans.Record{}, toolFailure(failure)
	}
	return t.deps.Plans.ResolvePlan(project.ID, ref)
}

// planStatusLines is plan_status without a plan: a line per launched plan
// of the project asked for, else of the engine for Koe, else of the
// caller's project.
func (t *Tools) planStatusLines(c Call, query string) (string, error) {
	var recs []plans.Record
	scope := "this engine"
	if query == "" && c.Role == catalog.RoleOrchestrator {
		recs = t.deps.Plans.Store().All()
	} else {
		project, failure := t.resolveProject(c.Session, query)
		if failure != "" {
			return "", toolFailure(failure)
		}
		recs, scope = t.deps.Plans.List(project.ID), "project "+project.Name
	}
	recs = slices.DeleteFunc(recs, func(r plans.Record) bool { return !plans.Launched(&r) })
	if len(recs) == 0 {
		return "No launched plan in " + scope + ".", nil
	}
	projects := t.projectsByID()
	lines := make([]string, len(recs))
	for i := range recs {
		lines[i] = plans.StatusLine(&recs[i], planProjectName(&recs[i], projects.Project), t.planOwnerName(&recs[i]))
	}
	slices.SortStableFunc(lines, func(a, b string) int { return cmp.Compare(a, b) })
	return "Launched plans of " + scope + " (plan_status with `plan` and `project` for one):\n" + strings.Join(lines, "\n"), nil
}

// planProjectName is the name of the plan's project, or its id.
func planProjectName(rec *plans.Record, project func(string) (koewire.Project, bool)) string {
	if p, ok := project(rec.Plan.ProjectID); ok {
		return p.Name
	}
	return rec.Plan.ProjectID
}

// planOwnerName is who the plan's owner is, for plan_status: Koe, the
// user or a session by name; nobody before it is launched.
func (t *Tools) planOwnerName(rec *plans.Record) string {
	if rec.Plan.Run == nil {
		return "none (not launched)"
	}
	o := plans.KoeOwner
	if t.deps.Launcher != nil {
		o = t.deps.Launcher.Owner(rec)
	}
	if o.Kind == koewire.PlanOwnerKindUser {
		return "the user"
	}
	id := o.Session()
	if id == "" {
		return "Koe"
	}
	if s, ok := t.deps.Sessions.Session(id); ok {
		return "session «" + provenance.Label(s.Name) + "»"
	}
	return "session " + id
}
