// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/wire/koewire"
)

// fakeLoad is a machine load the test sets.
type fakeLoad struct {
	mu sync.Mutex
	m  platform.MachineLoad
}

// set reads a load average per core, a CPU busy share and the ports used
// out of 1000.
func (l *fakeLoad) set(perCore, busy float64, ports int) {
	l.setReading(platform.MachineLoad{LoadPerCore: perCore, LoadOK: true, CPUBusy: busy, CPUOK: true,
		PortsUsed: ports, PortsTotal: 1000, PortsOK: true})
}

func (l *fakeLoad) setReading(m platform.MachineLoad) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.m = m
}

func (l *fakeLoad) read() platform.MachineLoad {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.m
}

func (f *buildFixture) countEvents(kind plans.RunEventKind) int {
	return len(slices.DeleteFunc(f.eventKinds(), func(k plans.RunEventKind) bool { return k != kind }))
}

// While the machine is overloaded no agent starts; it starts once the
// load is under the resume thresholds (not merely under the stop ones),
// a wait of hours brings no new event (no session hears of it), and
// plan_status shows the wait.
func TestLoadGuard(t *testing.T) {
	load := &fakeLoad{}
	load.set(3.5, 1.0, 100)
	f := newBuildFixtureWith(t, plans.Settings{}, func(c *plans.RunConfig) { c.ReadLoad = load.read })
	newRepo(t, f.root, "app")
	rec := f.launchableSteps(t, "Carga", "app")
	f.start(t, rec.Plan.ID)
	if n := len(f.running()); n != 0 {
		t.Fatalf("%d agents started on an overloaded machine", n)
	}
	if f.countEvents(plans.RunLoadWait) != 1 {
		t.Fatalf("events %v", f.eventKinds())
	}
	if status := f.status(t, rec.Plan.ID); !strings.Contains(status, "no new agent starts since") || !strings.Contains(status, "load 3.5 per core") {
		t.Fatalf("plan_status:\n%s", status)
	}

	pump := func(d time.Duration) {
		f.advance(d)
		f.runs.Pump(rec.Plan.ID)
		f.runs.Wait()
	}
	current := f.get(t, rec.Plan.ID)
	step := plans.Board(&current).Steps[0]
	detail, ok := plans.BoardStep(&current, step.ID)
	if !ok || step.ReadyReason == nil || *step.ReadyReason != koewire.PlanReadyReasonLoad || detail.ReadyReason == nil || *detail.ReadyReason != *step.ReadyReason {
		t.Fatalf("missing load reason on board or detail: %+v", step)
	}
	// Under the stop threshold but not the resume one: it still waits.
	load.set(2.5, 1.0, 100)
	pump(11 * time.Second)
	if len(f.running()) != 0 {
		t.Fatal("an agent started above the resume threshold")
	}
	// Ports over theirs hold it too.
	load.set(1.0, 0.2, 800)
	pump(11 * time.Second)
	if len(f.running()) != 0 {
		t.Fatal("an agent started with the ports nearly used up")
	}
	f.upserts(t)
	before := len(f.eventKinds())
	for range 6 {
		pump(31 * time.Minute)
	}
	if got := f.upserts(t); len(got) != 0 {
		t.Fatalf("unchanged wait republished %d times", len(got))
	}
	if got := f.eventKinds(); len(got) != before || f.countEvents(plans.RunLoadWait) != 1 {
		t.Fatalf("a wait of hours brought events: %v", got)
	}

	load.set(1.0, 0.2, 100)
	pump(11 * time.Second)
	if len(f.running()) != 1 {
		t.Fatalf("%d agents run once the load dropped", len(f.running()))
	}
	current = f.get(t, rec.Plan.ID)
	if plans.Board(&current).Steps[0].ReadyReason != nil {
		t.Fatal("running step still waiting")
	}
	if f.countEvents(plans.RunLoadResumed) != 1 {
		t.Fatalf("events %v", f.eventKinds())
	}
	if status := f.status(t, rec.Plan.ID); strings.Contains(status, "no new agent starts") {
		t.Fatalf("plan_status after the wait:\n%s", status)
	}
}

// status is the plan's plan_status with its load wait, as the tool reads it.
func (f *buildFixture) status(t *testing.T, planID string) string {
	t.Helper()
	in := plans.StatusInput{Events: f.runs.RecentEvents(planID)}
	if since, why, ok := f.runs.LoadWait(planID); ok {
		in.LoadWait, in.LoadWaitReason = since, why
	}
	return plans.StatusReport(new(f.get(t, planID)), in)
}

// Each signal has its own hysteresis: once the ports that stopped the
// agents are back, the plan's own builds' load (under the stop threshold)
// does not keep it waiting. A paused plan's wait is dropped: resumed, it
// waits anew.
func TestLoadGuardPerSignal(t *testing.T) {
	load := &fakeLoad{}
	load.set(1.0, 0.3, 800)
	f := newBuildFixtureWith(t, plans.Settings{}, func(c *plans.RunConfig) { c.ReadLoad = load.read })
	newRepo(t, f.root, "app")
	rec := f.launchableSteps(t, "Carga", "app")
	f.start(t, rec.Plan.ID)
	if len(f.running()) != 0 {
		t.Fatal("an agent started with the ports nearly used up")
	}
	if _, err := f.runs.Pause(rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, waits := f.runs.LoadWait(rec.Plan.ID); waits {
		t.Fatal("a paused plan still waits for the load")
	}
	if _, err := f.runs.ResumePlan(rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if f.countEvents(plans.RunLoadWait) != 2 {
		t.Fatalf("the resumed plan's wait did not start anew: %v", f.eventKinds())
	}
	load.set(2.5, 1.0, 100)
	f.advance(11 * time.Second)
	f.runs.Pump(rec.Plan.ID)
	f.runs.Wait()
	if len(f.running()) != 1 {
		t.Fatalf("%d agents run once the ports were back, with the load under its stop threshold", len(f.running()))
	}
}

// A load average of threads blocked in the kernel, with the CPU half idle
// (1 Dec 2026: 15 per core, 53% idle), holds no agent back; the same load
// with the CPU saturated does.
func TestLoadGuardBlockedThreadsDoNotHold(t *testing.T) {
	for _, c := range []struct {
		name    string
		busy    float64
		running int
	}{
		{"cpu half idle", 0.47, 1},
		{"cpu saturated", 0.98, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			load := &fakeLoad{}
			load.set(15, c.busy, 100)
			f := newBuildFixtureWith(t, plans.Settings{}, func(rc *plans.RunConfig) { rc.ReadLoad = load.read })
			newRepo(t, f.root, "app")
			rec := f.launchableSteps(t, "Carga", "app")
			f.start(t, rec.Plan.ID)
			if n := len(f.running()); n != c.running {
				t.Fatalf("%d agents run with a load of 15 per core and the CPU %.0f%% busy, want %d", n, 100*c.busy, c.running)
			}
			if waits := f.countEvents(plans.RunLoadWait) == 1; waits != (c.running == 0) {
				t.Fatalf("events %v", f.eventKinds())
			}
			if c.running == 0 {
				if status := f.status(t, rec.Plan.ID); !strings.Contains(status, "load 15.0 per core with the CPU 98% busy") {
					t.Fatalf("plan_status:\n%s", status)
				}
			}
		})
	}
}

// The CPU's busy share has its own hysteresis: under its stop threshold
// but over its resume one, the plan still waits; under the resume one it
// goes on, whatever the load average.
func TestLoadGuardCPUHysteresis(t *testing.T) {
	load := &fakeLoad{}
	load.set(3.5, 0.95, 100)
	f := newBuildFixtureWith(t, plans.Settings{}, func(c *plans.RunConfig) { c.ReadLoad = load.read })
	newRepo(t, f.root, "app")
	rec := f.launchableSteps(t, "Carga", "app")
	f.start(t, rec.Plan.ID)
	if len(f.running()) != 0 {
		t.Fatal("an agent started with the CPU saturated")
	}
	load.set(3.5, 0.80, 100)
	f.pumpAfter(t, rec.Plan.ID, 11*time.Second)
	if len(f.running()) != 0 {
		t.Fatal("an agent started with the CPU over its resume threshold")
	}
	load.set(3.5, 0.70, 100)
	f.pumpAfter(t, rec.Plan.ID, 11*time.Second)
	if len(f.running()) != 1 {
		t.Fatalf("%d agents run once the CPU was under its resume threshold", len(f.running()))
	}
}

// Where the system has no load average (Windows), the CPU's busy share
// decides alone; a busy share that cannot be read stops nothing, however
// high the load average.
func TestLoadGuardCPUAlone(t *testing.T) {
	load := &fakeLoad{}
	load.setReading(platform.MachineLoad{CPUBusy: 0.95, CPUOK: true})
	f := newBuildFixtureWith(t, plans.Settings{}, func(c *plans.RunConfig) { c.ReadLoad = load.read })
	newRepo(t, f.root, "app")
	rec := f.launchableSteps(t, "Carga", "app")
	f.start(t, rec.Plan.ID)
	if len(f.running()) != 0 {
		t.Fatal("an agent started with the CPU saturated and no load average")
	}
	if status := f.status(t, rec.Plan.ID); !strings.Contains(status, "the CPU 95% busy (agents start again below 75%)") {
		t.Fatalf("plan_status:\n%s", status)
	}
	load.setReading(platform.MachineLoad{LoadPerCore: 20, LoadOK: true})
	f.pumpAfter(t, rec.Plan.ID, 11*time.Second)
	if len(f.running()) != 1 {
		t.Fatalf("%d agents run with the CPU unread", len(f.running()))
	}
}

// A load that cannot be read stops nothing.
func TestLoadGuardUnread(t *testing.T) {
	f := newBuildFixtureWith(t, plans.Settings{}, func(c *plans.RunConfig) {
		c.ReadLoad = func() platform.MachineLoad { return platform.MachineLoad{} }
	})
	newRepo(t, f.root, "app")
	rec := f.launchableSteps(t, "Carga", "app")
	f.start(t, rec.Plan.ID)
	if len(f.running()) != 1 {
		t.Fatalf("%d agents run with no reading", len(f.running()))
	}
}
