// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package printrun_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/printrun"
	"koecode.ai/engine/internal/provider/providertest"
)

// fakeDriver starts a fakeAgent per run; the test drives them.
type fakeDriver struct {
	mu      sync.Mutex
	started []*fakeAgent
	err     error
	// during runs inside Start, with its Run.
	during func(printrun.Run)
}

func (d *fakeDriver) Start(run printrun.Run) (printrun.Agent, error) {
	if d.during != nil {
		d.during(run)
	}
	if d.err != nil {
		return nil, d.err
	}
	a := &fakeAgent{run: run, done: make(chan struct{}), last: run.Clock.Awake()}
	d.mu.Lock()
	d.started = append(d.started, a)
	d.mu.Unlock()
	return a, nil
}

func (d *fakeDriver) agent(t *testing.T, i int) *fakeAgent {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	if i >= len(d.started) {
		t.Fatalf("%d agents started, want more than %d", len(d.started), i)
	}
	return d.started[i]
}

type fakeAgent struct {
	run  printrun.Run
	done chan struct{}

	mu    sync.Mutex
	last  time.Duration
	tool  bool
	retry provider.ExternalCause
	stops int
	exits int
	exit  provider.PrintExit
	end   sync.Once
}

func (a *fakeAgent) Activity() printrun.Activity {
	a.mu.Lock()
	defer a.mu.Unlock()
	return printrun.Activity{LastOutput: a.last, ToolRunning: a.tool, Retrying: a.retry}
}

// Stop ends the agent, as a killed process or a cancelled session does.
func (a *fakeAgent) Stop() {
	a.mu.Lock()
	a.stops++
	a.mu.Unlock()
	a.finish()
}

func (a *fakeAgent) Done() <-chan struct{} { return a.done }

func (a *fakeAgent) Exit(elapsed time.Duration) provider.PrintExit {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.exits++
	e := a.exit
	e.Usage.WallClockMs = elapsed.Milliseconds()
	return e
}

func (a *fakeAgent) finish() { a.end.Do(func() { close(a.done) }) }

// endWith makes the agent end on its own with exit.
func (a *fakeAgent) endWith(exit provider.PrintExit) {
	a.mu.Lock()
	a.exit = exit
	a.mu.Unlock()
	a.finish()
}

type rig struct {
	t     *testing.T
	d     *fakeDriver
	clock *providertest.Clock
	r     *printrun.Runner
	exits chan provider.PrintExit
	ended chan string
	ready error
}

func newRig(t *testing.T) *rig { return newNetRig(t, nil) }

// newNetRig is a rig whose jobs read net, the system's network.
func newNetRig(t *testing.T, net platform.Network) *rig {
	g := &rig{t: t, d: &fakeDriver{}, clock: providertest.NewClock(), exits: make(chan provider.PrintExit, 4), ended: make(chan string, 4)}
	g.r = printrun.New(printrun.Options{
		Driver:     g.d,
		Ready:      func(context.Context, string) error { return g.ready },
		End:        func(id string) { g.ended <- id },
		Clock:      g.clock,
		Network:    net,
		StallLimit: 10 * time.Minute,
		Check:      time.Millisecond,
	})
	return g
}

func (g *rig) launch(job provider.PrintJob) error {
	return g.r.Launch(job, func(e provider.PrintExit) { g.exits <- e })
}

// exit waits for the job's exit, and checks it is the only one and the
// job no longer runs.
func (g *rig) exit(id string) provider.PrintExit {
	g.t.Helper()
	e := <-g.exits
	if g.r.Running(id) {
		g.t.Error("the job still runs after its exit")
	}
	if got := <-g.ended; got != id {
		g.t.Errorf("owner %s released, want %s", got, id)
	}
	select {
	case e2 := <-g.exits:
		g.t.Errorf("a second exit: %+v", e2)
	default:
	}
	return e
}

// The core's life of a job, with a driver that names no agent: the Ready
// check stops a launch before anything starts; a running id is refused
// and the running job untouched; the first stop reason wins and replaces
// the agent's own failure; the stall limit counts silence with no tool
// running; onExit comes once and the job's owner is released once.
func TestRunner(t *testing.T) {
	t.Run("not ready", func(t *testing.T) {
		g := newRig(t)
		g.ready = provider.AgentNotInstalledError(provider.AgentInfo{ID: "x", Name: "X"})
		err := g.launch(provider.PrintJob{ID: "j"})
		if !errors.Is(err, provider.ErrAgentNotInstalled) || g.r.Running("j") || len(g.d.started) != 0 {
			t.Fatalf("launch %v, running %v, started %d", err, g.r.Running("j"), len(g.d.started))
		}
		select {
		case id := <-g.ended:
			t.Errorf("owner %s released for a job never started", id)
		default:
		}
	})
	t.Run("driver cannot start", func(t *testing.T) {
		g := newRig(t)
		g.d.err = errors.New("no binary")
		if err := g.launch(provider.PrintJob{ID: "j"}); err == nil || g.r.Running("j") {
			t.Fatalf("launch %v", err)
		}
		if got := <-g.ended; got != "j" {
			t.Errorf("owner %s released", got)
		}
	})
	t.Run("normal end", func(t *testing.T) {
		g := newRig(t)
		if err := g.launch(provider.PrintJob{ID: "j", Timeout: time.Hour}); err != nil {
			t.Fatal(err)
		}
		g.clock.Advance(time.Minute)
		g.d.agent(t, 0).endWith(provider.PrintExit{ResultText: "done"})
		e := g.exit("j")
		if e.Failure != "" || e.ResultText != "done" || e.Usage.WallClockMs != time.Minute.Milliseconds() {
			t.Errorf("exit %+v", e)
		}
	})
	t.Run("second launch", func(t *testing.T) {
		g := newRig(t)
		if err := g.launch(provider.PrintJob{ID: "j"}); err != nil {
			t.Fatal(err)
		}
		if err := g.launch(provider.PrintJob{ID: "j"}); err == nil {
			t.Fatal("a second launch of a running id")
		}
		a := g.d.agent(t, 0)
		a.mu.Lock()
		stops := a.stops
		a.mu.Unlock()
		if len(g.d.started) != 1 || stops != 0 || !g.r.Running("j") {
			t.Fatalf("the running job was touched: started %d, stops %d", len(g.d.started), stops)
		}
		a.endWith(provider.PrintExit{})
		g.exit("j")
	})
	t.Run("cancel wins over the agent's failure", func(t *testing.T) {
		g := newRig(t)
		if err := g.launch(provider.PrintJob{ID: "j"}); err != nil {
			t.Fatal(err)
		}
		a := g.d.agent(t, 0)
		a.mu.Lock()
		a.exit = provider.PrintExit{Failure: "quota", External: true, Cause: provider.ExternalUsageLimit}
		a.mu.Unlock()
		g.r.Cancel("j")
		g.r.Cancel("j")
		e := g.exit("j")
		if e.Failure != provider.FailureCancelled || e.External || e.Cause != "" {
			t.Errorf("exit %+v", e)
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.exits != 1 {
			t.Errorf("Exit read %d times", a.exits)
		}
	})
	t.Run("stopped while starting", func(t *testing.T) {
		g := newRig(t)
		g.d.during = func(run printrun.Run) { run.Stop("the agent did not take the prompt") }
		if err := g.launch(provider.PrintJob{ID: "j"}); err != nil {
			t.Fatal(err)
		}
		if e := g.exit("j"); e.Failure != "the agent did not take the prompt" {
			t.Errorf("exit %+v", e)
		}
	})
	t.Run("time limit", func(t *testing.T) {
		g := newRig(t)
		if err := g.launch(provider.PrintJob{ID: "j", Timeout: 30 * time.Minute}); err != nil {
			t.Fatal(err)
		}
		a := g.d.agent(t, 0)
		a.mu.Lock()
		a.tool = true
		a.mu.Unlock()
		g.clock.Advance(30 * time.Minute)
		if e := g.exit("j"); e.Failure != "timed out after 30 min of work" {
			t.Errorf("exit %+v", e)
		}
	})
	t.Run("stall", func(t *testing.T) {
		g := newRig(t)
		if err := g.launch(provider.PrintJob{ID: "j", Timeout: time.Hour}); err != nil {
			t.Fatal(err)
		}
		a := g.d.agent(t, 0)
		// A tool running: silence is no stall.
		a.mu.Lock()
		a.tool = true
		a.mu.Unlock()
		g.clock.Advance(20 * time.Minute)
		g.clock.WaitReads(g.clock.Reads() + 2)
		if g.r.Running("j") != true {
			t.Fatal("stopped while its tool ran")
		}
		// The tool over at 20 min: silent from there.
		a.mu.Lock()
		a.tool, a.last = false, 20*time.Minute
		a.mu.Unlock()
		g.clock.Advance(11 * time.Minute)
		if e := g.exit("j"); e.Failure != "stalled: no answer from the model for 10 min" {
			t.Errorf("exit %+v", e)
		}
	})
}

// ticks lets the watch read the clock and the network at least once more.
func (g *rig) ticks() { g.clock.WaitReads(g.clock.Reads() + 3) }

// The core decides what comes from the system's network, whatever the
// agent: the stall clock stops while the network is offline; a failure of
// the agent's own that ends with the network offline, or after it went
// offline since the agent's last output, is the network's; a stall after
// a retry the agent announced is that retry's cause. The job's time limit
// goes on counting with no network, and its cut is never the network's:
// it is the job's own budget. Nothing else is reclassified: the agent's
// own cause wins over the network.
func TestRunnerNetwork(t *testing.T) {
	const died = "agent exited with status 1"
	t.Run("silent with no network", func(t *testing.T) {
		net := platform.NewFakeNetwork(platform.NetOnline)
		g := newNetRig(t, net)
		if err := g.launch(provider.PrintJob{ID: "j", Timeout: time.Hour}); err != nil {
			t.Fatal(err)
		}
		// Silent from the start; the network goes at 5 min.
		g.clock.Advance(5 * time.Minute)
		g.ticks()
		net.Set(platform.NetOffline)
		g.ticks()
		g.clock.Advance(15 * time.Minute)
		g.ticks()
		if !g.r.Running("j") {
			t.Fatal("stopped after 20 min silent, 15 of them with no network")
		}
		// The network back at 20 min: the stall's clock goes on from its 5
		// min, neither from the start nor from naught.
		net.Set(platform.NetOnline)
		g.ticks()
		g.clock.Advance(4 * time.Minute)
		g.ticks()
		if !g.r.Running("j") {
			t.Fatal("stopped after 9 min silent with the network")
		}
		g.clock.Advance(2 * time.Minute)
		e := g.exit("j")
		if e.Failure != "stalled: no answer from the model for 10 min" || !e.External || e.Cause != provider.ExternalNetwork {
			t.Errorf("exit %+v", e)
		}
	})
	t.Run("the time limit goes on with no network", func(t *testing.T) {
		// An agent whose model is local, hung through a long outage: only
		// the stall's clock stops, and the job's time limit still cuts it.
		g := newNetRig(t, platform.NewFakeNetwork(platform.NetOffline))
		if err := g.launch(provider.PrintJob{ID: "j", Timeout: 30 * time.Minute}); err != nil {
			t.Fatal(err)
		}
		g.clock.Advance(29 * time.Minute)
		g.ticks()
		if !g.r.Running("j") {
			t.Fatal("stopped before its time limit")
		}
		g.clock.Advance(time.Minute)
		// The network still down at its end: the cut is still the
		// agent's own failure, which its plan counts.
		if e := g.exit("j"); e.Failure != "timed out after 30 min of work" || e.External || e.Cause != "" {
			t.Errorf("exit %+v", e)
		}
	})
	t.Run("no reason with the network down", func(t *testing.T) {
		net := platform.NewFakeNetwork(platform.NetOnline)
		g := newNetRig(t, net)
		if err := g.launch(provider.PrintJob{ID: "j"}); err != nil {
			t.Fatal(err)
		}
		g.clock.Advance(time.Minute)
		net.Set(platform.NetOffline)
		g.d.agent(t, 0).endWith(provider.PrintExit{Failure: died})
		if e := g.exit("j"); e.Failure != died || !e.External || e.Cause != provider.ExternalNetwork {
			t.Errorf("exit %+v", e)
		}
	})
	t.Run("the network fell since its last output", func(t *testing.T) {
		net := platform.NewFakeNetwork(platform.NetOffline)
		g := newNetRig(t, net)
		if err := g.launch(provider.PrintJob{ID: "j"}); err != nil {
			t.Fatal(err)
		}
		net.Set(platform.NetOnline)
		g.clock.Advance(time.Minute)
		g.d.agent(t, 0).endWith(provider.PrintExit{Failure: died})
		if e := g.exit("j"); !e.External || e.Cause != provider.ExternalNetwork {
			t.Errorf("exit %+v", e)
		}
	})
	t.Run("a retry, then silence", func(t *testing.T) {
		g := newNetRig(t, platform.NewFakeNetwork(platform.NetOnline))
		if err := g.launch(provider.PrintJob{ID: "j", Timeout: time.Hour}); err != nil {
			t.Fatal(err)
		}
		a := g.d.agent(t, 0)
		a.mu.Lock()
		a.retry = provider.ExternalService
		a.mu.Unlock()
		g.clock.Advance(11 * time.Minute)
		if e := g.exit("j"); e.Failure != "stalled: no answer from the model for 10 min" || !e.External || e.Cause != provider.ExternalService {
			t.Errorf("exit %+v", e)
		}
	})
	t.Run("nothing else", func(t *testing.T) {
		for _, c := range []struct {
			name   string
			exit   provider.PrintExit
			cancel bool
			want   provider.PrintExit
		}{
			{name: "a success", want: provider.PrintExit{}},
			{name: "a cancel", cancel: true, want: provider.PrintExit{Failure: provider.FailureCancelled}},
			{name: "a usage limit", exit: provider.PrintExit{Failure: "limit", External: true, Cause: provider.ExternalUsageLimit},
				want: provider.PrintExit{Failure: "limit", External: true, Cause: provider.ExternalUsageLimit}},
			{name: "unable to run", exit: provider.PrintExit{Failure: "bad flag", CannotRun: provider.ErrCannotRun},
				want: provider.PrintExit{Failure: "bad flag"}},
		} {
			t.Run(c.name, func(t *testing.T) {
				g := newNetRig(t, platform.NewFakeNetwork(platform.NetOffline))
				if err := g.launch(provider.PrintJob{ID: "j"}); err != nil {
					t.Fatal(err)
				}
				if c.cancel {
					g.r.Cancel("j")
				} else {
					g.d.agent(t, 0).endWith(c.exit)
				}
				e := g.exit("j")
				if e.Failure != c.want.Failure || e.External != c.want.External || e.Cause != c.want.Cause {
					t.Errorf("exit %+v, want %+v", e, c.want)
				}
			})
		}
	})
	t.Run("no network watched", func(t *testing.T) {
		g := newRig(t)
		if err := g.launch(provider.PrintJob{ID: "j"}); err != nil {
			t.Fatal(err)
		}
		g.d.agent(t, 0).endWith(provider.PrintExit{Failure: died})
		if e := g.exit("j"); e.External {
			t.Errorf("exit %+v", e)
		}
	})
}
