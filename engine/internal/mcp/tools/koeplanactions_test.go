// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/ownplans"
	"koecode.ai/engine/internal/wire/koewire"
)

// pause_koe and the rules on integrate_plan and start_plan when Koe acts
// alone.

// fakeLauncher integrates and starts plans by changing their status.
type fakeLauncher struct {
	f     *planFixture
	calls []string
	// integrated is what the plan's file keeps of an integration, as the
	// run service saves it with the status; nil: nothing.
	integrated *plans.Integrated
}

func (l *fakeLauncher) set(id string, st koewire.PlanStatus) (plans.Record, error) {
	return l.f.store.Update(id, func(r *plans.Record) error {
		r.Plan.Status = st
		if st == koewire.PlanStatusMerged {
			r.Integrated = l.integrated
		}
		return nil
	})
}

func (l *fakeLauncher) Start(id string, _ plans.Actor) (plans.StartResult, error) {
	l.calls = append(l.calls, "start")
	rec, err := l.set(id, koewire.PlanStatusRunning)
	return plans.StartResult{Record: rec}, err
}
func (l *fakeLauncher) IntegrateAs(id string, _ plans.Actor, acceptUnreviewed bool) (plans.Record, error) {
	call := "integrate"
	if acceptUnreviewed {
		call += ", unreviewed accepted"
	}
	l.calls = append(l.calls, call)
	return l.set(id, koewire.PlanStatusMerged)
}
func (l *fakeLauncher) MarkIntegratedAs(id string, _ plans.Actor) (plans.Record, error) {
	l.calls = append(l.calls, "mark integrated")
	return l.set(id, koewire.PlanStatusMerged)
}
func (l *fakeLauncher) Pause(string) (plans.Record, error) { return plans.Record{}, nil }
func (l *fakeLauncher) ResumeAs(string, plans.Actor) (plans.Record, error) {
	return plans.Record{}, nil
}
func (l *fakeLauncher) AbortAs(string, plans.Actor) (plans.Record, error) { return plans.Record{}, nil }
func (l *fakeLauncher) ReassignOwner(string, plans.PlanOwner, plans.Actor) (plans.Record, error) {
	return plans.Record{}, nil
}
func (l *fakeLauncher) Owner(*plans.Record) plans.PlanOwner       { return plans.KoeOwner }
func (l *fakeLauncher) RecentEvents(string) []plans.RecentEvent   { return nil }
func (l *fakeLauncher) LoadWait(string) (time.Time, string, bool) { return time.Time{}, "", false }

type koeActionFixture struct {
	*decisionFixture
	store  *autonomy.Store
	log    *autonomy.AutonomyLog
	launch *fakeLauncher
	paused []bool
}

func newKoeActionFixture(t *testing.T) *koeActionFixture {
	t.Helper()
	f := &koeActionFixture{decisionFixture: newDecisionFixture(t)}
	var err error
	dir := t.TempDir()
	if f.store, err = autonomy.OpenStore(autonomy.StoreConfig{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	f.log = autonomy.OpenLog(autonomy.LogConfig{Dir: dir})
	f.dec = autonomy.NewDecisionService(autonomy.DecisionDeps{
		Store: f.store, Log: f.log, PauseChanged: func(p bool) { f.paused = append(f.paused, p) },
	})
	f.tl.deps.Decisions, f.tl.deps.PlanActions, f.tl.deps.Pause = f.dec, f.dec, f.dec
	f.launch = &fakeLauncher{f: f.planFixture}
	f.tl.deps.Launcher = f.launch
	f.turn = session.TurnOpening{Origin: provenance.Digest()}
	return f
}

// actions are the log's action entries as «action outcome refusal».
func (f *koeActionFixture) actions(t *testing.T) []string {
	t.Helper()
	entries, err := f.log.Entries()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Kind == autonomy.LogAction {
			out = append(out, string(e.Delegation.Action)+" "+string(e.Delegation.Outcome)+" "+e.Delegation.Refusal)
		}
	}
	return out
}

// Koe pauses itself any time; it resumes only in a turn the user opened.
func TestPauseKoe(t *testing.T) {
	f := newKoeActionFixture(t)
	if catalog.RoleStandard.Allows("pause_koe") || !catalog.RoleOrchestrator.Allows("pause_koe") {
		t.Fatal("pause_koe is not the orchestrator's only")
	}
	out, failure := f.call(t, f.koe, "pause_koe", Args{"paused": true})
	if failure != "" || out["paused"] != true || out["note"] != "Paused: what you queued for other sessions is dropped, nothing you send goes out and the events of your sessions go to the user, until the user resumes you." || !f.dec.Paused() {
		t.Fatalf("pause %v %q", out, failure)
	}
	f.fails(t, f.koe, "pause_koe", Args{"paused": false}, "pause_koe failed: only the user can resume Koe: accepted only in a turn they opened (voice or typed), or from their app")
	f.fails(t, f.koe, "pause_koe", Args{"paused": "no"}, "pause_koe failed: missing `paused` (true or false)")
	if !f.dec.Paused() {
		t.Fatal("resumed in a digest's turn")
	}
	f.turn = session.TurnOpening{Origin: provenance.Device("d", "iPhone")}
	out, failure = f.call(t, f.koe, "pause_koe", Args{"paused": false})
	if failure != "" || out["paused"] != false || out["note"] != "Resumed." || f.dec.Paused() {
		t.Fatalf("resume %v %q", out, failure)
	}
	if !slices.Equal(f.paused, []bool{true, false}) {
		t.Errorf("pause changes %v", f.paused)
	}
}

// integrate_plan answers what the plan's file keeps of how it was
// integrated, in the engine's own words: what was removed, and the branch
// of a working copy that stays, with why; of a plan marked by hand, that
// the engine integrated nothing of it.
func TestIntegratePlanAnswersHowItWasIntegrated(t *testing.T) {
	f := newKoeActionFixture(t)
	id := f.basic(t)
	f.turn = session.TurnOpening{Origin: provenance.Digest()}
	const kept = "plan/1-alpha-step-2"
	for _, c := range []struct {
		args Args
		how  plans.Integrated
		want []string
	}{
		{Args{"plan": "1"}, plans.Integrated{How: plans.IntegratedByEngine, Kept: []string{kept}},
			[]string{"It is integrated: its work is in the user's branch", "The branch " + kept + ", of one of its working copies, stays in the repository",
				"never merged into the plan branch", "the engine does not delete work that was not delivered"}},
		{Args{"plan": "1", "by_hand": true}, plans.Integrated{How: plans.IntegratedByHand},
			[]string{"It was marked as integrated by hand: the engine integrated nothing of it", "its branch stays wherever its commits are not in the user's branch"}},
	} {
		f.setStatus(t, id, koewire.PlanStatusCompleted)
		f.launch.integrated = &c.how
		out := f.okAs(t, f.std, "integrate_plan", c.args)
		rec, err := f.store0().Get(id)
		if err != nil {
			t.Fatal(err)
		}
		note, _ := out["note"].(string)
		if note == "" || note != rec.IntegratedNote() {
			t.Errorf("integrate_plan %v notes %q, want the plan's own words %q", c.args, note, rec.IntegratedNote())
		}
		for _, want := range c.want {
			if !strings.Contains(note, want) {
				t.Errorf("integrate_plan %v: its note lacks %q:\n%s", c.args, want, note)
			}
		}
	}
}

// integrate_plan alone: only a completed plan eligible for integration,
// without any mode; logged refused or done. Marking it integrated by hand
// (`by_hand`) is under the same rule, checked before anything is marked.
func TestKoeIntegratesAlone(t *testing.T) {
	f := newKoeActionFixture(t)
	id := f.basic(t)
	args := Args{"project": "Alpha", "plan": "1"}
	f.setStatus(t, id, koewire.PlanStatusCompleted)
	rec, err := f.store0().Update(id, func(r *plans.Record) error {
		r.Plan.Steps[0].SkippedAt = new(int64(1))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	refusal := ownRule + " (of this one: " + rec.OwnIntegration().Why() + ")"
	const prefix = "integrate_plan failed: integrate_plan refused: you are acting on your own (this turn was not opened by the user) and "
	f.fails(t, f.koe, "integrate_plan", args, prefix+refusal+ownAsk)
	f.fails(t, f.koe, "integrate_plan", Args{"project": "Alpha", "plan": "1", "by_hand": true},
		prefix+refusal+ownAsk)
	if len(f.launch.calls) != 0 || f.get(t, id) != koewire.PlanStatusCompleted {
		t.Fatalf("launched %v, plan %s", f.launch.calls, f.get(t, id))
	}
	if _, err := f.store0().Update(id, func(r *plans.Record) error {
		ownplans.Cases()[0].Into(r)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if out := f.okAs(t, f.koe, "integrate_plan", args); out["status"] != "merged" {
		t.Fatalf("integrate %v", out)
	}
	want := []string{
		"integrate_plan refused " + refusal,
		"integrate_plan refused " + refusal,
		"integrate_plan done ",
	}
	if got := f.actions(t); !slices.Equal(got, want) {
		t.Fatalf("log %q", got)
	}

	// In a turn the user opened, as always, and nothing logged.
	f.setStatus(t, id, koewire.PlanStatusCompleted)
	f.turn = session.TurnOpening{Origin: provenance.Device("d", "Mac")}
	f.okAs(t, f.koe, "integrate_plan", args)
	if got := f.actions(t); len(got) != len(want) {
		t.Errorf("logged in a user's turn: %q", got)
	}
	// Another session is never under Koe's rules.
	f.setStatus(t, id, koewire.PlanStatusCompleted)
	f.turn = session.TurnOpening{Origin: provenance.Digest()}
	f.okAs(t, f.std, "integrate_plan", Args{"plan": "1"})
	if len(f.launch.calls) != 3 || len(f.actions(t)) != len(want) {
		t.Errorf("calls %v, log %q", f.launch.calls, f.actions(t))
	}
	// by_hand only marks the plan merged.
	f.setStatus(t, id, koewire.PlanStatusCompleted)
	if out := f.okAs(t, f.std, "integrate_plan", Args{"plan": "1", "by_hand": true}); out["status"] != "merged" {
		t.Fatalf("by hand %v", out)
	}
	if got := f.launch.calls[len(f.launch.calls)-1]; got != "mark integrated" {
		t.Errorf("by hand called %q", got)
	}
	// What no review covers is accepted only by the call that says so.
	if got := f.launch.calls[len(f.launch.calls)-2]; got != "integrate" {
		t.Errorf("a call that accepts nothing called %q", got)
	}
	f.setStatus(t, id, koewire.PlanStatusCompleted)
	f.okAs(t, f.std, "integrate_plan", Args{"plan": "1", "accept_unreviewed": true})
	if got := f.launch.calls[len(f.launch.calls)-1]; got != "integrate, unreviewed accepted" {
		t.Errorf("accepting what no review covers called %q", got)
	}
}

// stepCase puts a case of the table of what Koe integrates on its own in
// the store, as the first plan of the project Alpha, and returns its id: a
// plan with the status and the steps of the case, and what the plan keeps
// of them (Case.Into).
func (f *koeActionFixture) stepCase(t *testing.T, c ownplans.Case) string {
	t.Helper()
	created := f.ok(t, "create_plan", Args{"title": "Steps", "steps": jsonArg(t, `[{"title": "Build"}]`)})
	id := created["plan"].(map[string]any)["id"].(string)
	if _, err := f.store0().Update(id, func(r *plans.Record) error {
		c.Into(r)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// ownRule is how the refusal of a plan made of steps starts.
const (
	ownRefused = "integrate_plan failed: integrate_plan refused: you are acting on your own (this turn was not opened by the user) and "
	ownRule    = "only a completed plan made of steps with no step skipped, no review taken with its blocking findings, answered " +
		"with a text by its owner or judged before its contract was changed, and every change " +
		"covered by a review, what parallel steps changed together too, can be integrated on your own"
	ownAsk = ". Ask the user with post_decision."
)

// Koe integrates a plan made of steps alone only when the plan meets its
// rule: completed, no step skipped, no review taken with its blocking
// findings, answered with a text by its owner or judged before its
// contract was changed, and no change that no review covers. Every case of the table:
// the one that meets it is integrated and logged as done; any other is
// refused saying what of it fails, logged as refused, and nothing is
// integrated, nor marked as integrated by hand (`by_hand`), which is under
// the same check. With `accept_unreviewed` nothing is integrated in any
// case.
func TestKoeIntegratesAStepPlanAloneOnlyByItsRule(t *testing.T) {
	for _, c := range ownplans.Cases() {
		t.Run(c.Name, func(t *testing.T) {
			f := newKoeActionFixture(t)
			id := f.stepCase(t, c)
			rec, err := f.store0().Get(id)
			if err != nil {
				t.Fatal(err)
			}
			args := Args{"project": "Alpha", "plan": "1"}
			// Both readers see the decision before Koe tries to integrate.
			plan := f.okAs(t, f.koe, "get_plan", args)
			reading, has := plan["koe_may_integrate"].(map[string]any)
			if std := f.okAs(t, f.std, "get_plan", Args{"plan": "1"})["koe_may_integrate"]; !reflect.DeepEqual(std, plan["koe_may_integrate"]) {
				t.Errorf("a session reads %v and Koe %v", std, plan["koe_may_integrate"])
			}
			if has != (len(c.Steps) > 0) {
				t.Fatalf("get_plan gives `koe_may_integrate` %v, of a plan with %d steps", plan["koe_may_integrate"], len(c.Steps))
			}
			allowed, _ := reading["allowed"].(bool)
			why, _ := reading["why"].(string)
			if allowed != c.Allowed() || (has && (why == "") != allowed) {
				t.Fatalf("get_plan reads %v, want allowed %v, and why only when it is not", reading, c.Allowed())
			}
			accepting := Args{"project": "Alpha", "plan": "1", "accept_unreviewed": true}
			if has && why != rec.OwnIntegration().Why() {
				t.Fatalf("get_plan gives %q, want %q", why, rec.OwnIntegration().Why())
			}
			refusal := ownRule + " (of this one: " + rec.OwnIntegration().Why() + ")"

			// Accepting what no review covers is never Koe's on its own.
			acceptRefusal := refusal
			if c.Allowed() {
				acceptRefusal = "accepting changes that no review covers (`accept_unreviewed`) is the user's, never yours on your own"
			}
			f.fails(t, f.koe, "integrate_plan", accepting, ownRefused+acceptRefusal+ownAsk)
			if len(f.launch.calls) != 0 || f.get(t, id) != c.Status {
				t.Fatalf("with accept_unreviewed: launched %v, plan %s", f.launch.calls, f.get(t, id))
			}
			logged := []string{"integrate_plan refused " + acceptRefusal}

			if c.Allowed() {
				if out := f.okAs(t, f.koe, "integrate_plan", args); out["status"] != "merged" {
					t.Fatalf("integrate %v", out)
				}
				if !slices.Equal(f.launch.calls, []string{"integrate"}) {
					t.Fatalf("launched %v", f.launch.calls)
				}
				logged = append(logged, "integrate_plan done ")
			} else {
				f.fails(t, f.koe, "integrate_plan", args, ownRefused+refusal+ownAsk)
				// Marking it by hand is refused the same, before anything
				// is marked.
				f.fails(t, f.koe, "integrate_plan", Args{"project": "Alpha", "plan": "1", "by_hand": true}, ownRefused+refusal+ownAsk)
				if len(f.launch.calls) != 0 || f.get(t, id) != c.Status {
					t.Fatalf("launched %v, plan %s", f.launch.calls, f.get(t, id))
				}
				// What fails names each of its steps.
				for _, u := range c.Unmet {
					for _, n := range u.Steps {
						if name := "#" + strconv.FormatInt(n, 10) + " «"; !strings.Contains(refusal, name) {
							t.Errorf("the refusal does not name step #%d: %s", n, refusal)
						}
					}
				}
				logged = append(logged, "integrate_plan refused "+refusal, "integrate_plan refused "+refusal)
			}
			if got := f.actions(t); !slices.Equal(got, logged) {
				t.Fatalf("log %q, want %q", got, logged)
			}
		})
	}
}

// Koe's rule for the plans made of steps is of Koe acting alone only: in a
// turn the user opened, and for any other session, integrate_plan goes to
// the engine as it always did, with what the call accepts, whatever the
// plan fails of that rule; and nothing is logged.
func TestStepPlanRuleIsOnlyOfKoeAlone(t *testing.T) {
	for _, c := range ownplans.Cases() {
		t.Run(c.Name, func(t *testing.T) {
			f := newKoeActionFixture(t)
			id := f.stepCase(t, c)
			f.turn = session.TurnOpening{Origin: provenance.Device("d", "Mac")}
			f.okAs(t, f.koe, "integrate_plan", Args{"project": "Alpha", "plan": "1", "accept_unreviewed": true})
			f.setStatus(t, id, c.Status)
			f.okAs(t, f.koe, "integrate_plan", Args{"project": "Alpha", "plan": "1"})
			f.setStatus(t, id, c.Status)
			f.turn = session.TurnOpening{Origin: provenance.Digest()}
			f.okAs(t, f.std, "integrate_plan", Args{"plan": "1"})
			f.setStatus(t, id, c.Status)
			f.okAs(t, f.std, "integrate_plan", Args{"plan": "1", "accept_unreviewed": true})
			want := []string{"integrate, unreviewed accepted", "integrate", "integrate", "integrate, unreviewed accepted"}
			if !slices.Equal(f.launch.calls, want) {
				t.Errorf("the engine was asked %v, want %v", f.launch.calls, want)
			}
			if got := f.actions(t); len(got) != 0 {
				t.Errorf("logged as Koe's own: %q", got)
			}
		})
	}
}

// Paused, Koe integrates nothing alone, a plan made of steps that meets
// its rule neither.
func TestKoePausedIntegratesNoStepPlan(t *testing.T) {
	f := newKoeActionFixture(t)
	f.stepCase(t, ownplans.Cases()[0])
	if _, err := f.dec.SetPaused(true, autonomy.ByClient); err != nil {
		t.Fatal(err)
	}
	f.fails(t, f.koe, "integrate_plan", Args{"project": "Alpha", "plan": "1"}, ownRefused+"the user paused Koe"+ownAsk)
	if len(f.launch.calls) != 0 {
		t.Fatalf("launched %v", f.launch.calls)
	}
}

// start_plan alone: only for the next plan of a series the user approved
// (option 0 of a plan_series decision), the one before merged, without
// any mode; a plan outside a series is refused; paused, none.
func TestKoeStartsAlone(t *testing.T) {
	f := newKoeActionFixture(t)
	first := f.basic(t)
	second := f.createSteps(t, Args{"title": "API", "goal": "La API"})["plan"].(map[string]any)["id"].(string)
	third := f.createSteps(t, Args{"title": "Docs", "goal": "Los docs"})["plan"].(map[string]any)["id"].(string)
	const prefix = "start_plan failed: start_plan refused: you are acting on your own (this turn was not opened by the user) and "
	two := Args{"project": "Alpha", "plan": "2"}
	f.fails(t, f.koe, "start_plan", two, prefix+"this plan is not in a series the user approved. Ask them with post_decision and `plan_series`. Ask the user with post_decision.")

	out, failure := f.call(t, f.koe, "post_decision", Args{"title": "¿Serie?", "context": "Web y API", "project": "Alpha", "plan_series": []any{1.0, 2.0}})
	if failure != "" {
		t.Fatal(failure)
	}
	zero := 0
	if _, err := f.dec.Answer(out["id"].(string), &zero, "", "iPhone"); err != nil {
		t.Fatal(err)
	}
	f.fails(t, f.koe, "start_plan", two, prefix+"the previous plan of the approved series is not integrated yet. Ask the user with post_decision.")
	f.setStatus(t, first, koewire.PlanStatusMerged)
	if res := f.okAs(t, f.koe, "start_plan", two); res["status"] != "running" {
		t.Fatalf("start %v", res)
	}
	if st := f.get(t, second); st != koewire.PlanStatusRunning {
		t.Fatalf("second plan %s", st)
	}
	// A plan outside any series is refused; paused, none; in a turn the
	// user opened, any.
	three := Args{"project": "Alpha", "plan": "3"}
	f.fails(t, f.koe, "start_plan", three, prefix+"this plan is not in a series the user approved. Ask them with post_decision and `plan_series`. Ask the user with post_decision.")
	if _, err := f.dec.SetPaused(true, autonomy.ByClient); err != nil {
		t.Fatal(err)
	}
	f.fails(t, f.koe, "start_plan", three, prefix+"the user paused Koe. Ask the user with post_decision.")
	if _, err := f.dec.SetPaused(false, autonomy.ByClient); err != nil {
		t.Fatal(err)
	}
	f.turn = session.TurnOpening{Origin: provenance.Device("d", "iPhone")}
	if res := f.okAs(t, f.koe, "start_plan", three); res["status"] != "running" {
		t.Fatalf("start in a user's turn %v", res)
	}
	if st := f.get(t, third); st != koewire.PlanStatusRunning {
		t.Fatalf("third plan %s", st)
	}
	want := []string{
		"start_plan refused this plan is not in a series the user approved. Ask them with post_decision and `plan_series`",
		"start_plan refused the previous plan of the approved series is not integrated yet",
		"start_plan done ",
		"start_plan refused this plan is not in a series the user approved. Ask them with post_decision and `plan_series`",
		"start_plan refused the user paused Koe",
	}
	if got := f.actions(t); !slices.Equal(got, want) {
		t.Fatalf("log %q", got)
	}
}

func (f *koeActionFixture) store0() *plans.Store { return f.planFixture.store }

func (f *koeActionFixture) get(t *testing.T, id string) koewire.PlanStatus {
	t.Helper()
	rec, err := f.planFixture.store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Plan.Status
}

// okAs is ok for the call c.
func (f *koeActionFixture) okAs(t *testing.T, c Call, name string, args Args) map[string]any {
	t.Helper()
	out, failure := f.call(t, c, name, args)
	if failure != "" {
		t.Fatalf("%s: %s", name, failure)
	}
	return out
}
