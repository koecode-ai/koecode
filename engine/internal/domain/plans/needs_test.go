// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// What a plan needs is read from its saved state: who answers for each
// need, and a key and a «since» that a restart keeps.

const started = int64(1_800_000_000_000)

// launchedStepPlan is a launched plan with one step, not started yet.
func launchedStepPlan(status koewire.PlanStatus) plans.Record {
	return plans.Record{Plan: koewire.Plan{
		ID: "p", Number: 4, Status: status, CreatedAt: started - 1000, StartedAt: new(started),
		Run: &koewire.PlanRunInfo{Branch: "plan/4", ComponentWorktrees: map[string]string{"p": "/w"}},
		Steps: []koewire.PlanStep{{ID: "s1", Number: 1, Title: "API", Kind: koewire.PlanStepKindWork, Mode: koewire.PlanStepModeSerial,
			DependsOn: []string{}}},
	}}
}

func kinds(n plans.PlanNeeds) []plans.NeedKind {
	var out []plans.NeedKind
	for _, x := range n.Needs {
		out = append(out, x.Kind)
	}
	return out
}

// A launched plan needs its stopped step answered and its agents held for
// a cause the user must act on; each need has a key and a «since» that a
// second reading (a restart) keeps.
func TestNeedsOfALaunchedPlan(t *testing.T) {
	web := plans.SessionOwner("web")
	rec := launchedStepPlan(koewire.PlanStatusNeedsAttention)
	stop := func(at int64) {
		s := &rec.Plan.Steps[0]
		s.StartedAt = new(at - 10)
		s.Stop = &koewire.PlanStop{Reason: koewire.PlanStopReasonQuestion, Text: koewire.Text{Text: "v1 or v2?"}, At: at}
	}
	stop(started + 20)
	rec.Plan.Run.Holds = []koewire.PlanAgentHold{
		{Agent: "codex", Cause: koewire.PlanHoldCauseCredentials},
		{Agent: "gemini", Cause: koewire.PlanHoldCauseUnavailable},
		{Agent: "claude", Cause: koewire.PlanHoldCauseUsageLimit},
		{Agent: "opencode", Cause: koewire.PlanHoldCauseService},
	}
	rec.HoldsSince = map[string]int64{"codex": started + 30}
	got := plans.NeedsOf(&rec, web)
	if want := []plans.NeedKind{plans.NeedStepStopped, plans.NeedAgentHeld, plans.NeedAgentHeld}; !slices.Equal(kinds(got), want) {
		t.Fatalf("needs %v, want %v (a usage limit or the service ends by itself)", kinds(got), want)
	}
	step := got.Needs[0]
	if step.WorkStepID != "s1" || step.Responsible != web || step.Since != started+20 ||
		strings.Join(step.Key, "/") != "step_stopped/s1/question/"+strconv.FormatInt(started+20, 10) {
		t.Fatalf("the stopped step's need %+v", step)
	}
	if h := got.Needs[1]; h.Agent != "codex" || h.Hold != koewire.PlanHoldCauseCredentials || h.Since != started+30 {
		t.Fatalf("the held agent's need %+v", h)
	}
	if h := got.Needs[2]; h.Agent != "gemini" || h.Since != started+20 {
		t.Fatalf("a hold with no saved start began when the plan last moved: %+v", h)
	}
	// Read again (a restart), the keys and the times are the same.
	if again := plans.NeedsOf(&rec, web); !slices.EqualFunc(again.Needs, got.Needs, func(a, b plans.Need) bool {
		return slices.Equal(a.Key, b.Key) && a.Since == b.Since
	}) {
		t.Fatalf("a second reading differs: %+v", again.Needs)
	}
	// Answered or skipped, the step needs nothing; a new stop (a fresh
	// agent's) is a new key.
	stop(started + 50)
	if n := plans.NeedsOf(&rec, web).Needs[0]; strings.Join(n.Key, "/") != "step_stopped/s1/question/"+strconv.FormatInt(started+50, 10) || n.Since != started+50 {
		t.Fatalf("a new stop %+v", n)
	}
	rec.Plan.Steps[0].Stop, rec.Plan.Steps[0].SkippedAt = nil, new(started+60)
	rec.Plan.Run.Holds = nil
	if n := plans.NeedsOf(&rec, web); len(n.Needs) != 0 {
		t.Fatalf("a skipped step still needs %v", kinds(n))
	}
}

// A pause for lack of disk is Koe's, whoever owns the plan; the user's own
// pause needs nothing; an aborted or archived plan needs nothing.
func TestNeedsOfADiskPause(t *testing.T) {
	for _, owner := range []plans.PlanOwner{plans.SessionOwner("web"), plans.KoeOwner, plans.UserOwner} {
		rec := launchedStepPlan(koewire.PlanStatusPaused)
		if n := plans.NeedsOf(&rec, owner); len(n.Needs) != 0 {
			t.Fatalf("the user's own pause needs %v", kinds(n))
		}
		rec.DiskPausedAt = started + 99
		n := plans.NeedsOf(&rec, owner)
		if len(n.Needs) != 1 || n.Needs[0].Kind != plans.NeedDiskPaused || n.Needs[0].Responsible != plans.KoeOwner || n.Needs[0].Since != started+99 {
			t.Fatalf("owner %s: disk needs %+v, want one of Koe's", owner, n.Needs)
		}
		for _, end := range []koewire.PlanStatus{koewire.PlanStatusAborted, koewire.PlanStatusArchived, koewire.PlanStatusMerged} {
			rec.Plan.Status = end
			if n := plans.NeedsOf(&rec, owner); len(n.Needs)+len(n.Info) != 0 {
				t.Fatalf("a plan %s still needs %+v", end, n)
			}
		}
	}
}

// A completed plan is news for its owner, never a need.
func TestNeedsOfACompletedPlan(t *testing.T) {
	rec := launchedStepPlan(koewire.PlanStatusCompleted)
	rec.Plan.FinishedAt = new(started + 500)
	n := plans.NeedsOf(&rec, plans.UserOwner)
	if len(n.Needs) != 0 || len(n.Info) != 1 || n.Info[0].Kind != plans.InfoCompleted || n.Info[0].To != plans.UserOwner || n.Info[0].Since != started+500 {
		t.Fatalf("completed: %+v", n)
	}
}
