// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The plans' source of the engine's alerts (planItem over
// RunService.UserItems): what of the state of a plan of the user's is an
// alert, its body, its withdrawal once the reason goes, and an id that
// lasts as long as the reason does, survives a restart and is new for each
// new appearance. Which plans are the user's is tested in plans
// (useritems_test.go).

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/alerts"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

const planAlertsPlan = "0b6c3e1a-5d2f-4c8e-9a71-3f4e5d6c7b8a"

// planAlertsRecord is a launched plan, running, with one step at work.
func planAlertsRecord() plans.Record {
	started := int64(1_000)
	return plans.Record{Plan: koewire.Plan{
		ID: planAlertsPlan, ProjectID: "6f1d2c3b-4a5e-4f60-8b7c-9d0e1f2a3b4c", Title: "Avisos",
		Status: koewire.PlanStatusRunning, CreatedAt: 500, StartedAt: &started,
		Run: &koewire.PlanRunInfo{Branch: "plan/avisos"},
		Steps: []koewire.PlanStep{{
			ID: "aaaaaaaa-0000-4000-8000-000000000001", Number: 1, Title: "Motor", Kind: koewire.PlanStepKindWork,
			Mode: koewire.PlanStepModeSerial, DependsOn: []string{}, StartedAt: new(int64(2_000)),
		}},
	}}
}

// stopped is a stop of a step for a question, at at.
func stopped(question string, at int64) *koewire.PlanStop {
	return &koewire.PlanStop{Reason: koewire.PlanStopReasonQuestion, Text: koewire.Text{Text: question}, At: at}
}

// planAlerts are the alerts the rule makes of rec as a plan of the user's:
// the user's needs and news of the view (plans.NeedsOf) through planItem,
// as RunService.UserItems hands them with Koe's session there.
func planAlerts(rec plans.Record) []koewire.Alert {
	pn := plans.NeedsOf(&rec, plans.UserOwner)
	var items []alerts.PlanItem
	for i := range pn.Needs {
		if pn.Needs[i].Responsible == plans.UserOwner {
			items = append(items, planItem(plans.UserItem{Plan: &rec, Need: &pn.Needs[i]}))
		}
	}
	for i := range pn.Info {
		items = append(items, planItem(plans.UserItem{Plan: &rec, Info: &pn.Info[i]}))
	}
	return alerts.Events(alerts.Inputs{Plans: items})
}

// oneAlert is the only alert of rec, with its reason.
func oneAlert(t *testing.T, rec plans.Record, reason koewire.AlertReason) koewire.Alert {
	t.Helper()
	got := planAlerts(rec)
	informs := reason == koewire.AlertReasonPlanFinished
	if len(got) != 1 || got[0].Reason != reason || (got[0].Family == koewire.AlertFamilyInformsYou) != informs {
		t.Fatalf("alerts %+v, want one %s", got, reason)
	}
	if got[0].PlanID == nil || *got[0].PlanID != planAlertsPlan || got[0].Title.Text != "Avisos" {
		t.Fatalf("alert of the wrong plan: %+v", got[0])
	}
	return got[0]
}

// restarted is rec as the engine reads it again from its file.
func restarted(t *testing.T, rec plans.Record) plans.Record {
	t.Helper()
	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	var out plans.Record
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPlanItemsNothingWhileItWorks(t *testing.T) {
	if got := planAlerts(planAlertsRecord()); len(got) != 0 {
		t.Fatalf("a running plan alerts: %+v", got)
	}
	draft := planAlertsRecord()
	draft.Plan.Run, draft.Plan.Status = nil, koewire.PlanStatusDrafting
	if got := planAlerts(draft); len(got) != 0 {
		t.Fatalf("a plan not launched alerts: %+v", got)
	}
}

// A step stopped on a question is plan_needs_you with the question; it
// goes once answered, and stopped again by its next agent it is a new
// alert.
func TestPlanItemsStoppedStep(t *testing.T) {
	rec := planAlertsRecord()
	step := &rec.Plan.Steps[0]
	step.Stop = stopped("¿MQTT o HTTP?", 3_000)
	first := oneAlert(t, rec, koewire.AlertReasonPlanNeedsYou)
	if first.Since != 3_000 {
		t.Fatalf("since %d, want the stop's time", first.Since)
	}
	if again := oneAlert(t, restarted(t, rec), koewire.AlertReasonPlanNeedsYou); again.ID != first.ID {
		t.Fatalf("the id changed across a restart: %s, was %s", again.ID, first.ID)
	}

	step.Stop, step.StartedAt = nil, new(int64(4_000))
	if got := planAlerts(rec); len(got) != 0 {
		t.Fatalf("an answered stop still alerts: %+v", got)
	}
	step.Stop = stopped("¿Y ahora?", 5_000)
	if second := oneAlert(t, rec, koewire.AlertReasonPlanNeedsYou); second.ID == first.ID {
		t.Fatal("a new stop reuses the withdrawn id")
	}
}

// A plan needing attention alerts by its stopped steps, one each, not as
// a plan; a completed one is plan_finished, informative, gone with the
// state.
func TestPlanItemsNeedsAttentionAndCompleted(t *testing.T) {
	rec := planAlertsRecord()
	step := &rec.Plan.Steps[0]
	end := int64(9_000)
	rec.Plan.Status, rec.Plan.FinishedAt = koewire.PlanStatusNeedsAttention, &end
	step.Stop = stopped("¿MQTT o HTTP?", 3_000)
	attention := oneAlert(t, rec, koewire.AlertReasonPlanNeedsYou)
	if attention.Body.Code != texts.CodeAlertPlanStepStopped {
		t.Fatalf("body %+v", attention.Body)
	}

	step.Stop, step.SkippedAt = nil, new(int64(10_000))
	end = 12_000
	rec.Plan.Status, rec.Plan.FinishedAt = koewire.PlanStatusCompleted, &end
	done := oneAlert(t, rec, koewire.AlertReasonPlanFinished)
	if done.Family != koewire.AlertFamilyInformsYou || done.ID == attention.ID || done.Since != 12_000 || done.Body.Code != "alert_plan_finished" {
		t.Fatalf("completed: %+v", done)
	}
	if again := oneAlert(t, restarted(t, rec), koewire.AlertReasonPlanFinished); again.ID != done.ID {
		t.Fatalf("the id changed across a restart: %s, was %s", again.ID, done.ID)
	}
	if got := alerts.Waiting(planAlerts(rec)); len(got) != 0 {
		t.Fatalf("a finished plan waits for the user: %+v", got)
	}
	for _, st := range []koewire.PlanStatus{koewire.PlanStatusMerged, koewire.PlanStatusAborted} {
		rec.Plan.Status = st
		if got := planAlerts(rec); len(got) != 0 {
			t.Fatalf("a %s plan still alerts: %+v", st, got)
		}
	}
}

// A pause for disk is Koe's whoever owns the plan: no alert of the plan's.
// Only with no Koe's session does it reach the user, with its numbers.
func TestPlanItemsDiskPause(t *testing.T) {
	rec := planAlertsRecord()
	need := int64(17_000_000_000)
	rec.Plan.Status = koewire.PlanStatusPaused
	rec.Plan.Run.Disk = &koewire.PlanDisk{FreeBytes: 36_000_000_000, MinFreeBytes: 20_000_000_000, NeedBytes: &need}
	rec.DiskPausedAt = 5_000
	if got := planAlerts(rec); len(got) != 0 {
		t.Fatalf("a pause for disk alerts as a plan: %+v", got)
	}
	n := plans.NeedsOf(&rec, plans.UserOwner).Needs
	if len(n) != 1 || n[0].Kind != plans.NeedDiskPaused || n[0].Responsible != plans.KoeOwner {
		t.Fatalf("needs %+v", n)
	}
	it := planItem(plans.UserItem{Plan: &rec, Need: &n[0]})
	if it.Reason != koewire.AlertReasonPlanNeedsYou || it.Body.Code != "alert_plan_disk_paused" || it.Since.UnixMilli() != 5_000 {
		t.Fatalf("item %+v", it)
	}
	if !strings.Contains(it.Body.Text, "only 36 GB free") || !strings.Contains(it.Body.Text, "about 17 GB over the 20 GB") {
		t.Fatalf("body %+v", it.Body)
	}
}

// An agent held by its credentials or not allowed in plans is
// plan_needs_you with the hold's own reason, one per agent; one held by
// its usage limit is not (it ends by itself). Its hold ended and held
// again later, the alert is a new one.
func TestPlanItemsAgentHolds(t *testing.T) {
	rec := planAlertsRecord()
	signIn := koewire.Text{Text: "Sign in to OpenCode."}
	rec.Plan.Run.Holds = []koewire.PlanAgentHold{
		{Agent: "claude_code", Cause: koewire.PlanHoldCauseUsageLimit},
		{Agent: "opencode", Cause: koewire.PlanHoldCauseCredentials, Text: signIn},
		{Agent: "codex", Cause: koewire.PlanHoldCauseUnavailable, Text: koewire.Text{Text: "Not allowed in plans."}},
	}
	rec.HoldsSince = map[string]int64{"claude_code": 6_000, "opencode": 7_000, "codex": 7_500}
	got := planAlerts(rec)
	if len(got) != 2 || got[0].Since != 7_000 || got[1].Since != 7_500 || got[0].ID == got[1].ID {
		t.Fatalf("held alerts %+v", got)
	}
	if b := got[0].Body; b.Code != "alert_plan_agent_held" || !strings.Contains(b.Text, "Sign in to OpenCode.") {
		t.Fatalf("body %+v", b)
	}
	opencode := got[0]
	if again := planAlerts(restarted(t, rec)); len(again) != 2 || again[0].ID != opencode.ID {
		t.Fatalf("the id changed across a restart: %+v", again)
	}

	// Signed in: only codex is left.
	rec.Plan.Run.Holds = []koewire.PlanAgentHold{rec.Plan.Run.Holds[0], rec.Plan.Run.Holds[2]}
	delete(rec.HoldsSince, "opencode")
	if got := planAlerts(rec); len(got) != 1 || got[0].ID == opencode.ID {
		t.Fatalf("after signing in %+v", got)
	}

	// Hours later, signed out again.
	rec.Plan.Run.Holds = append(rec.Plan.Run.Holds, koewire.PlanAgentHold{Agent: "opencode", Cause: koewire.PlanHoldCauseCredentials, Text: signIn})
	rec.HoldsSince["opencode"] = 18_006_000
	for _, a := range planAlerts(rec) {
		if a.ID == opencode.ID {
			t.Fatal("a new hold reuses the withdrawn id")
		}
	}
}

// The alert of a stopped step says why with the stop's own text: the code
// of the catalogue a client shows the stop with, and its arguments, inside
// a code of the alert's own with the step. So the alert and the plan's
// screen say the same thing in the user's language, and neither tells how
// an agent would answer it.
func TestAlertOfAStoppedStepCarriesTheCodeOfItsStop(t *testing.T) {
	const id = "aaaaaaaa-0000-4000-8000-000000000001"
	why := texts.PlanStopGrowth(4, 10, 12)
	plan := &koewire.Plan{Steps: []koewire.PlanStep{{ID: id, Number: 3, Title: "Build", Stop: &koewire.PlanStop{Reason: koewire.PlanStopReasonGrowth, Text: why, At: 1}}}}
	body := needBody(plan, &plans.Need{Kind: plans.NeedStepStopped, WorkStepID: id})
	if body.Code != texts.CodeAlertPlanStepStopped {
		t.Fatalf("the alert's body: %+v", body)
	}
	number, _ := texttest.Int(body, "number")
	title, _ := texttest.String(body, "title")
	nested, ok := texttest.Text(body, "why")
	if number != 3 || title != "Build" || !ok || nested.Code != texts.CodePlanStopGrowth || !reflect.DeepEqual(nested, why) {
		t.Fatalf("the alert's body does not carry the step and its stop's text: %+v", body)
	}
	// The reason is a sentence of its own, after the one that names the step.
	if want := "Step #3 “Build” is stopped. " + why.Text; body.Text != want {
		t.Fatalf("the alert in English:\n got %s\nwant %s", body.Text, want)
	}
}
