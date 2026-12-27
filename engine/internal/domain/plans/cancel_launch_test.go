// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// A cancel reaches a plan agent only through the executor that launched it.
// One that arrives while the agent is being launched is acted on by whoever
// launches it, once launched; the default executor never hears of a job it
// did not launch.

// twoRunners has a default executor (kind "") and another one for every
// other kind, which is where plan agents are launched. onFor, when set, runs
// once when an agent's executor is looked up: in the middle of its launch,
// before it is launched.
type twoRunners struct {
	def, other *fakeRunner

	mu    sync.Mutex
	onFor func()
}

func (r *twoRunners) For(kind koewire.AgentProvider) (provider.PrintRunner, error) {
	if kind == "" {
		return r.def, nil
	}
	r.mu.Lock()
	hook := r.onFor
	r.onFor = nil
	r.mu.Unlock()
	if hook != nil {
		hook()
	}
	return r.other, nil
}

func (r *twoRunners) during(hook func()) {
	r.mu.Lock()
	r.onFor = hook
	r.mu.Unlock()
}

func newTwoRunners() *twoRunners {
	return &twoRunners{
		def:   &fakeRunner{exits: map[string]func(provider.PrintExit){}},
		other: &fakeRunner{exits: map[string]func(provider.PrintExit){}},
	}
}

// cancelledJobs are the jobs the fake runner was asked to stop, in order.
func (r *fakeRunner) cancelledJobs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.cancelled)
}

// launchFixture is a plan of the steps given, not started, whose agents
// launch on the other executor of twoRunners.
func launchFixture(t *testing.T, steps ...plans.StepInput) (*buildFixture, *twoRunners, plans.Record) {
	t.Helper()
	runners := newTwoRunners()
	f := newBuildFixtureWith(t, plans.Settings{}, func(c *plans.RunConfig) { c.Runner = runners })
	f.runner = runners.other
	newRepo(t, f.root)
	return f, runners, f.stepPlan(t, steps)
}

// skipDuringLaunch makes skip while the agent that launchNow sets off looks
// up its executor, then lets its launch go on.
func skipDuringLaunch(t *testing.T, f *buildFixture, runners *twoRunners, skip func() error, launchNow func()) {
	t.Helper()
	entered, release := make(chan struct{}), make(chan struct{})
	runners.during(func() {
		close(entered)
		<-release
	})
	launchNow()
	<-entered
	if err := skip(); err != nil {
		t.Fatal(err)
	}
	close(release)
	f.runs.Wait()
}

// noCancelAnywhere fails the test when either executor was asked to stop a
// job.
func noCancelAnywhere(t *testing.T, runners *twoRunners) {
	t.Helper()
	if got := runners.def.cancelledJobs(); len(got) != 0 {
		t.Fatalf("the default executor was asked to stop %v, a job it never launched", got)
	}
	if got := runners.other.cancelledJobs(); len(got) != 0 {
		t.Fatalf("the other executor was asked to stop %v, a job it never launched", got)
	}
}

// skippedStep fails the test unless the plan's step with that number is
// skipped.
func skippedStep(t *testing.T, f *buildFixture, planID string, number int64) {
	t.Helper()
	rec := f.get(t, planID)
	s := f.step(t, planID, number)
	if st := plans.StepStatuses(&rec.Plan)[s.ID]; st != koewire.PlanStepStatusSkipped {
		t.Fatalf("step #%d is %s, not skipped", number, st)
	}
}

// The agent of a step skipped while it is being launched is not launched,
// and no executor is asked to stop it: the run service acts on its own
// mark, and the default executor never launched it. So at the plan's
// start, and for a step that starts once the one before it is done.
func TestRunAgentCancelledDuringItsLaunch(t *testing.T) {
	t.Run("at the start", func(t *testing.T) {
		f, runners, rec := launchFixture(t, plans.StepInput{Title: "Only", Brief: "Do it."})
		skipDuringLaunch(t, f, runners, func() error {
			_, _, err := f.runs.SkipStep(rec.Plan.ID, "1")
			return err
		}, func() {
			if _, err := f.runs.Start(rec.Plan.ID, f.user); err != nil {
				t.Fatal(err)
			}
		})
		if got := runners.other.ids(); len(got) != 0 {
			t.Fatalf("launched %v after the skip", got)
		}
		noCancelAnywhere(t, runners)
		skippedStep(t, f, rec.Plan.ID, 1)
	})
	t.Run("after a step", func(t *testing.T) {
		f, runners, rec := launchFixture(t, plans.StepInput{Title: "First", Brief: "Do it."}, plans.StepInput{Title: "Second", Brief: "Then this."})
		f.start(t, rec.Plan.ID)
		first := f.agent(t, 1)
		write(t, filepath.Join(first.Dir, "core.go"), "package app\n")
		if err := f.finish(t, 1, handoff("step 1")); err != nil {
			t.Fatal(err)
		}
		skipDuringLaunch(t, f, runners, func() error {
			_, _, err := f.runs.SkipStep(rec.Plan.ID, "2")
			return err
		}, func() {
			runners.other.exit(t, first.ID, provider.PrintExit{})
		})
		if got := runners.other.ids(); !slices.Equal(got, []string{first.ID}) {
			t.Fatalf("launched %v after the skip, want only the first step's agent", got)
		}
		noCancelAnywhere(t, runners)
		skippedStep(t, f, rec.Plan.ID, 2)
	})
}

// A running step's agent is stopped through the executor that launched it;
// the default executor hears nothing.
func TestRunAgentCancelledOnItsExecutor(t *testing.T) {
	f, runners, rec := launchFixture(t, plans.StepInput{Title: "Only", Brief: "Do it."})
	f.start(t, rec.Plan.ID)
	w := f.running()[0]
	if _, _, err := f.runs.SkipStep(rec.Plan.ID, "1"); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if got := runners.other.cancelledJobs(); !slices.Equal(got, []string{w.ID}) {
		t.Fatalf("its executor was asked to stop %v, want the step's agent", got)
	}
	if got := runners.def.cancelledJobs(); len(got) != 0 {
		t.Fatalf("the default executor was asked to stop %v", got)
	}
}
