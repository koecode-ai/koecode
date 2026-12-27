// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/wire/koewire"
)

// ownerSessions are the engine's sessions as the tools of these tests see
// them: the session "s" of projA, which owns the plans.
type ownerSessions fakeProjects

func (o ownerSessions) Session(id string) (koewire.Session, bool) {
	project := projA
	return koewire.Session{ID: id, Name: id, ProjectID: &project}, id == "s"
}
func (o ownerSessions) Sessions() []koewire.Session { return []koewire.Session{{ID: "s", Name: "s"}} }
func (o ownerSessions) SessionWaits() ([]koewire.Session, map[string]time.Time) {
	return o.Sessions(), nil
}
func (o ownerSessions) Project(id string) (koewire.Project, bool) { return fakeProjects(o).Project(id) }
func (o ownerSessions) Projects() []koewire.Project               { return []koewire.Project{o[projA]} }

// templateFixture is a step fixture with the KoeCode tools over its
// services: what whoever plans calls, and the agent of a step.
type templateFixture struct {
	*stepFixture
	tools *tools.Tools
}

func newTemplateFixture(t *testing.T) *templateFixture {
	t.Helper()
	f := newStepFixture(t)
	sessions := ownerSessions{projA: {ID: projA, Name: "Alpha", RootDirectory: &f.root}}
	return &templateFixture{stepFixture: f, tools: tools.New(tools.Deps{
		Sessions: sessions, Plans: f.svc, Jobs: f.jobs, Launcher: f.runs, Steps: f.runs,
	})}
}

// call runs a tool for c, which it must not refuse, and returns its answer.
func (f *templateFixture) call(t *testing.T, c tools.Call, tool string, args tools.Args) map[string]any {
	t.Helper()
	if args == nil {
		args = tools.Args{}
	}
	res := f.tools.Run(c, tool, args)
	if res == nil || len(res.Content) != 1 || res.Content[0].Text == nil {
		t.Fatalf("%s: %+v", tool, res)
	}
	if res.IsError != nil && *res.IsError {
		t.Fatalf("%s: %s", tool, *res.Content[0].Text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(*res.Content[0].Text), &out); err != nil {
		t.Fatalf("%s: not JSON: %v\n%s", tool, err, *res.Content[0].Text)
	}
	f.runs.Wait()
	return out
}

// leaves is the whole of an agent that does its step and leaves file in
// its working copy, in the folders it needs.
func (f *templateFixture) leaves(t *testing.T, number int64, file string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(f.agent(t, number).Dir, filepath.Dir(filepath.FromSlash(file))), 0o755); err != nil {
		t.Fatal(err)
	}
	f.do(t, number, filepath.FromSlash(file))
}

// A plan made with the skeleton of each built-in template as it is, with
// nothing adapted, is launched (nothing of what a launch asks of its
// steps, its contract or its review refuses it), runs to its end with each
// agent doing what its step asks, and ends reviewed: every step that
// changed files is covered by the review of its block, and the plan meets
// the rule of what Koe integrates on its own. Each agent of a
// step that plans or writes a contract has plan_templates, and the
// reviewer has not.
func TestPlanOfEachBuiltInTemplateRunsToItsEndReviewed(t *testing.T) {
	owner := tools.Call{Session: "s"}
	// What the agents of each template leave besides their handoffs, by the
	// title of their step: the documents its briefs ask for.
	documents := map[string]string{
		"Requirements and contract": "docs/design/block/spec.md",
		"Design and breakdown":      "docs/design/block/plan.md",
		"Outline and contract":      "document/OUTLINE.md",
		"Coherence":                 "README.md",
	}
	list := newTemplateFixture(t).call(t, owner, "plan_templates", nil)["templates"].([]any)
	if len(list) != 4 {
		t.Fatalf("%d built-in templates, want 4: %v", len(list), list)
	}
	for _, item := range list {
		name := item.(map[string]any)["name"].(string)
		t.Run(name, func(t *testing.T) {
			f := newTemplateFixture(t)
			tpl := f.call(t, owner, "plan_templates", tools.Args{"name": name})
			created := f.call(t, owner, "create_plan", tools.Args{"title": name, "steps": tpl["steps"]})
			planID := created["plan"].(map[string]any)["id"].(string)
			if started := f.call(t, owner, "start_plan", nil); started["success"] != true {
				t.Fatalf("start_plan: %v", started)
			}
			for round := 0; f.get(t, planID).Plan.Status != koewire.PlanStatusCompleted; round++ {
				if round > 30 {
					t.Fatalf("the plan does not end: %s, %s", f.get(t, planID).Plan.Status, f.statuses(t, planID))
				}
				working := f.working()
				if len(working) == 0 {
					// It waits for its owner: the contract its step wrote.
					rec := f.get(t, planID)
					i := slices.IndexFunc(rec.Plan.Steps, func(s koewire.PlanStep) bool { return s.Stop != nil })
					if i < 0 || rec.Plan.Steps[i].Kind != koewire.PlanStepKindContract {
						t.Fatalf("nothing runs and no contract waits: %s, %s", rec.Plan.Status, f.statuses(t, planID))
					}
					f.call(t, owner, "answer_step", tools.Args{"step": rec.Plan.Steps[i].ID})
					continue
				}
				number := working[0]
				s, job := f.step(t, planID, number), f.agent(t, number)
				allowed := slices.Contains(job.AllowedTools, "mcp__koecode__plan_templates")
				switch {
				case s.Kind == koewire.PlanStepKindReview:
					if allowed {
						t.Errorf("the reviewer of %s is allowed plan_templates", plans.StepName(&s))
					}
					f.judges(t, number)
				case s.Kind == koewire.PlanStepKindContract:
					if !allowed {
						t.Errorf("the agent of %s is not allowed plan_templates", plans.StepName(&s))
					}
					// The engine's own words to it leave room for what
					// the template asks it to write besides the contract.
					has(t, "the brief of "+plans.StepName(&s), job.Prompt, "You build nothing of it: read what you need to, and write the criteria. "+
						"The one exception is what your brief asks you to leave written for the contract (a specification, an outline): "+
						"write that, and commit it.")
					if file := documents[s.Title]; file != "" {
						if err := os.MkdirAll(filepath.Join(job.Dir, filepath.Dir(filepath.FromSlash(file))), 0o755); err != nil {
							t.Fatal(err)
						}
						write(t, filepath.Join(job.Dir, filepath.FromSlash(file)), "written by the contract step\n")
					}
					f.writes(t, number, "The first holds.", "The second holds.")
				case s.Planner:
					// It reads its template with its own tools, and adds
					// the step that builds, labelled as the template says.
					planner := tools.Call{Job: job.ID, Role: catalog.RoleWorker}
					// The engine's own words to it leave room for what
					// the template asks it to write besides the steps.
					has(t, "the brief of "+plans.StepName(&s), job.Prompt, "Your step is a PLANNER: you do not build. The one exception is what "+
						"your brief asks you to leave written for the steps you add (a plan, a design): write that, and commit it.")
					if !allowed {
						t.Errorf("the planner %s is not allowed plan_templates", plans.StepName(&s))
					}
					if got := f.call(t, planner, "plan_templates", tools.Args{"name": name}); got["guide"] != tpl["guide"] {
						t.Errorf("the planner's reading of %s differs from its owner's", name)
					}
					doc := f.call(t, planner, "plan_templates", tools.Args{"name": name, "document": "plan-template.md"})
					if !strings.HasPrefix(doc["text"].(string), "# Implementation Plan") {
						t.Errorf("the planner's plan-template.md: %.60q", doc["text"])
					}
					f.call(t, planner, "add_steps", tools.Args{"steps": []any{
						map[string]any{"title": "Build", "brief": "Build it.", "template": name},
					}})
					f.leaves(t, number, documents[s.Title])
				default:
					file := documents[s.Title]
					if len(s.Paths) > 0 {
						// Its own path: a file, or a folder to write in.
						if file = s.Paths[0]; path.Ext(file) == "" {
							file = path.Join(file, "notes.md")
						}
					}
					if file == "" {
						file = "work-" + strings.ReplaceAll(strings.ToLower(s.Title), " ", "-") + ".txt"
					}
					f.leaves(t, number, file)
				}
			}
			if f.unreviewed(t, planID) {
				t.Errorf("the plan ends unreviewed: no review covers %v", f.unreviewedSteps(t, planID))
			}
			// Run as it is, it is one Koe may integrate on its own.
			if got := f.ownOf(t, planID); got != nil {
				t.Errorf("the plan ends as one that does not meet %v of what Koe integrates on its own", got)
			}
			rec := f.get(t, planID)
			// What a contract step was asked to leave written is in the
			// plan's branch, committed as any step's work is.
			for title, file := range documents {
				if !strings.HasSuffix(title, "and contract") || !slices.ContainsFunc(rec.Plan.Steps, func(s koewire.PlanStep) bool { return s.Title == title }) {
					continue
				}
				if got := gitT(t, f.root, "show", rec.Plan.Run.Branch+":"+file); got != "written by the contract step" {
					t.Errorf("%s of «%s» in the plan's branch: %q", file, title, got)
				}
			}
			agents := 0
			for _, s := range rec.Plan.Steps {
				if s.Template == nil || *s.Template != name {
					t.Errorf("%s has the template %v, want %s", plans.StepName(&s), s.Template, name)
				}
				if s.Handoff != nil || s.Verdict != nil {
					agents++
				}
			}
			if statuses := f.statuses(t, planID); strings.Contains(statuses, "skipped") || strings.Contains(statuses, "pending") || agents < 3 {
				t.Errorf("the plan's steps at its end: %s (%d done by an agent)", statuses, agents)
			}
		})
	}
}
