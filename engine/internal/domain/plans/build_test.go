// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestSchedulerLimits(t *testing.T) {
	// 3 per project: four steps in lanes of one repository, each
	// its own worktree, start only three agents.
	f := newBuildFixture(t, plans.Settings{AgentsPerProject: 3, AgentsTotal: 6})
	newRepo(t, f.root, "a", "b", "c", "d")
	f.start(t, f.launchableSteps(t, "Cuatro", "a", "b", "c", "d").Plan.ID)
	if n := len(f.running()); n != 3 {
		t.Fatalf("agents: %d, want 3 (per project)", n)
	}
	if got := len(f.working()); got != 3 {
		t.Fatalf("steps in flight: %d", got)
	}

	// 2 in total, even when the project allows more.
	g := newBuildFixture(t, plans.Settings{AgentsPerProject: 6, AgentsTotal: 2})
	newRepo(t, g.root, "a", "b", "c")
	g.start(t, g.launchableSteps(t, "Tres", "a", "b", "c").Plan.ID)
	if n := len(g.running()); n != 2 {
		t.Fatalf("agents: %d, want 2 (total)", n)
	}

	h := newBuildFixture(t, plans.Settings{})
	newRepo(t, h.root)
	h.start(t, h.stepPlan(t, many(2)).Plan.ID)
	if n := len(h.running()); n != 1 {
		t.Fatalf("agents in one worktree: %d, want 1", n)
	}
}

func TestSchedulerFewestAgentsFirst(t *testing.T) {
	f, _ := newTwoProjectsFixture(t, plans.Settings{AgentsPerProject: 2, AgentsTotal: 2}, nil)
	newRepo(t, f.root, "a", "b", "c")
	first := f.start(t, f.launchableSteps(t, "Primero", "a", "b").Plan.ID)
	if n := len(f.running()); n != 2 {
		t.Fatalf("agents of the first plan: %d", n)
	}
	second := f.start(t, f.agentsPlanOf(t, projB, "Segundo", "").Plan.ID)
	if n := len(f.running()); n != 2 {
		t.Fatalf("no slot was free, yet %d run", n)
	}
	// A agent of the first plan is cut off: its slot goes to the plan
	// with fewest agents, not to its own relief.
	cut := f.running()[0]
	f.exit(t, cut.ID, provider.PrintExit{Failure: "stalled: no answer from the model for 10 min"})
	var plansRunning []string
	for _, j := range f.running() {
		job, _ := f.jobs.Job(j.ID)
		plansRunning = append(plansRunning, job.PlanID)
	}
	slices.Sort(plansRunning)
	want := []string{first.Plan.ID, second.Plan.ID}
	slices.Sort(want)
	if !slices.Equal(plansRunning, want) {
		t.Fatalf("agents by plan: %v, want one each %v", plansRunning, want)
	}
}

func TestPlanLimitReachesTheAgent(t *testing.T) {
	f := newBuildFixture(t, plans.Settings{AgentTimeoutMinutes: 30})
	newRepo(t, f.root, "app")
	rec := f.launchableSteps(t, "Límite", "app")
	if _, err := f.svc.UpdatePlan(f.user, rec.Plan.ID, plans.PlanFields{AgentTimeoutMinutes: ptrTo(int64(90))}); err != nil {
		t.Fatal(err)
	}
	f.start(t, rec.Plan.ID)
	j := f.running()[0]
	if j.Timeout != 90*time.Minute || !strings.Contains(j.Prompt, "Time limit: 90 min for this whole session.") {
		t.Fatalf("timeout %v, brief:\n%s", j.Timeout, j.Prompt)
	}

	g := newBuildFixture(t, plans.Settings{AgentTimeoutMinutes: 30})
	newRepo(t, g.root, "app")
	g.start(t, g.launchableSteps(t, "Ajuste", "app").Plan.ID)
	if j := g.running()[0]; j.Timeout != 30*time.Minute || !strings.Contains(j.Prompt, "Time limit: 30 min") {
		t.Fatalf("engine setting: %v", j.Timeout)
	}
}

func TestSleepRecordedAndTold(t *testing.T) {
	f := newBuildFixture(t, plans.Settings{})
	newRepo(t, f.root, "app")
	rec := f.start(t, f.launchableSteps(t, "Sueño", "app").Plan.ID)
	start := f.now
	f.runs.Slept(start, start.Add(30*time.Second)) // too short
	f.runs.Slept(start, start.Add(95*time.Minute))
	got := f.get(t, rec.Plan.ID).Plan
	if got.SleepMs == nil || *got.SleepMs != (95*time.Minute).Milliseconds() || *got.LastSleepStartedAt != start.UnixMilli() {
		t.Fatalf("sleep: %v %v", got.SleepMs, got.LastSleepStartedAt)
	}
	if k := f.eventKinds(); !slices.Equal(k, []plans.RunEventKind{plans.RunSlept}) {
		t.Fatalf("events: %v", k)
	}
	// A sleep reaches no session: plan_status shows it.
	if line := plans.RunEventLine(&rec, f.events[0]); line != "" {
		t.Fatalf("line: %s", line)
	}
}

// fakeClock is a Clock whose wall clock jumps.
type fakeClock struct {
	mu    sync.Mutex
	awake time.Duration
	wall  time.Time
}

func (c *fakeClock) Awake() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.awake
}

func (c *fakeClock) Wall() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wall
}

func TestWatchSleep(t *testing.T) {
	f := newService(t)
	clock := &fakeClock{wall: time.UnixMilli(1_800_000_000_000)}
	var mu sync.Mutex
	var events []plans.RunEvent
	rs, err := plans.NewRunService(plans.RunConfig{Service: f.svc, Clock: clock,
		Events: func(ev plans.RunEvent) { mu.Lock(); events = append(events, ev); mu.Unlock() }})
	if err != nil {
		t.Fatal(err)
	}
	// A plan running with a step in flight.
	rec := f.newStepsPlan(t, "Vigilado")
	if _, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error {
		r.Plan.Status = koewire.PlanStatusRunning
		r.Plan.Run = &koewire.PlanRunInfo{Branch: "b", Worktrees: []koewire.PlanWorktree{}}
		r.Plan.Steps[0].StartedAt = ptr(int64(1))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { rs.WatchSleep(ctx, 5*time.Millisecond); close(done) }()
	time.Sleep(20 * time.Millisecond)
	clock.mu.Lock()
	clock.awake += time.Second
	clock.wall = clock.wall.Add(2*time.Hour + time.Second) // slept two hours
	clock.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the sleep was not noticed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if got := f.get(t, rec.Plan.ID).Plan.SleepMs; got == nil || *got != (2*time.Hour).Milliseconds() {
		t.Fatalf("sleep: %v", got)
	}
}

func TestJobTableOnLive(t *testing.T) {
	jobs := plans.NewJobTable()
	var counts []int
	jobs.OnLive(func(n int) { counts = append(counts, n) })
	if err := jobs.Add(plans.AgentJob{ID: "A"}); err != nil {
		t.Fatal(err)
	}
	_ = jobs.Add(plans.AgentJob{ID: "b"})
	_ = jobs.Add(plans.AgentJob{ID: "a"}) // exists: no change
	jobs.Remove("a")
	jobs.Remove("zzz")
	jobs.Remove("b")
	if !slices.Equal(counts, []int{1, 2, 1, 0}) {
		t.Fatalf("counts: %v", counts)
	}
}
