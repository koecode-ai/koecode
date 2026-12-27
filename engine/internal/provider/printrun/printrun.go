// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package printrun is the one core of the executors of plan agents
// (provider.PrintRunner), whatever their agent. Runner owns the life of a
// job: the job table (one running job per id), the Ready check before the
// launch, the awake-time limit, stall detection, the stop reason (the first
// one wins), Cancel, Running, the finish and exactly one onExit. It also
// decides, once for every agent, what comes from the system's network
// (Options.Network): the stall clock stops while it is offline, and a
// failure of the agent's own that ends with the network offline, or after
// it went offline since the agent's last output, is the network's
// (provider.ExternalNetwork). The time limit's cut is never: it is the
// job's own budget.
//
// How one kind of agent runs a job is its Driver's: it starts the agent,
// reports whether it is still working (Activity: the awake time of its last
// output and whether a tool call is in progress), stops it, tells when it
// ended (Done) and gives its PrintExit. Two drivers exist: Claude Code's
// piped `claude -p` process (claudecode) and the provider session of the
// agents driven through one (agentkit: Codex, OpenCode, ACP agents).
// Nothing here knows an agent.
package printrun

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
)

// Defaults of Options.
const (
	// DefaultStallLimit is the awake time an agent may go with no output
	// and no tool call in progress before it counts as hung: it is waiting
	// for its model, which never answered.
	DefaultStallLimit = 10 * time.Minute
	// DefaultCheck is how often the time and stall limits are checked. The
	// awake clock has no timer of its own, so the limits are read from it
	// periodically.
	DefaultCheck = 30 * time.Second
)

// Driver runs one kind of agent's jobs.
type Driver interface {
	// Start starts run's agent and returns it. An error means nothing
	// started (the core then releases the job's owner, Options.End): an
	// agent not installed or that cannot run, with the error
	// provider.PrintRunner.Launch documents.
	Start(run Run) (Agent, error)
}

// Run is what the core gives a driver for one job.
type Run struct {
	Job provider.PrintJob
	// Clock is the core's awake clock: Activity's times are read on it.
	Clock platform.Clock
	// Stop stops the job with reason, as the core's limits do; the first
	// reason wins. The driver calls it for a failure only it sees (the
	// agent refused the prompt).
	Stop func(reason string)
}

// Activity is a running agent's stall signal.
type Activity struct {
	// LastOutput is the awake time (Run.Clock) of the agent's last output;
	// its start until it wrote anything.
	LastOutput time.Duration
	// ToolRunning: a tool call is in progress. Meanwhile the agent waits
	// for its own command, which the tool bounds, not for its model, so
	// silence is never a stall.
	ToolRunning bool
	// Retrying is the cause of the retry the agent announced last, ""
	// when it announced none since its other output: it waits for its
	// service, which failed (provider.ExternalService) or gave no answer
	// (provider.ExternalNetwork). A stall after it is that cause's, not
	// the agent's.
	Retrying provider.ExternalCause
}

// Agent is one job's running agent, as its driver runs it.
type Agent interface {
	// Activity is the agent's stall signal now.
	Activity() Activity
	// Stop stops the agent and what it started. It may return before the
	// agent ended; Done closes once it did. It may be called more than
	// once.
	Stop()
	// Done is closed once the agent ended. The limits are no longer
	// watched after it.
	Done() <-chan struct{}
	// Exit is how the agent ended, after Done; elapsed is the job's awake
	// time. It reads what is left of the agent's output and releases what
	// the driver held for the job (its session, its log). Called once.
	Exit(elapsed time.Duration) provider.PrintExit
}

// Options configure a Runner.
type Options struct {
	// Driver runs the agents. Required.
	Driver Driver
	// Ready is asked before each launch: nil when the job's agent
	// (PrintJob.Agent) can run, else an error naming it and what is missing
	// (installing it, signing in). Nil is always ready.
	Ready func(ctx context.Context, agent string) error
	// End releases the owner run/<jobID> once its agent ended, or did not
	// start; nil does nothing.
	End func(jobID string)
	// Live is called with the agents running after each change of the job
	// table (a job started or ended), under the table's lock; nil is not
	// called.
	Live func(agents []Agent)
	// Clock measures the limits in awake time; nil is platform.AwakeClock.
	Clock platform.Clock
	// Network is the system's network; nil is platform.UnknownNetwork.
	Network platform.Network
	// StallLimit and Check: DefaultStallLimit and DefaultCheck when zero.
	StallLimit time.Duration
	Check      time.Duration
	// Logger (discarded when nil).
	Logger *slog.Logger
}

// Runner runs plan agents through its Driver. It is safe for concurrent
// use.
type Runner struct {
	opts Options
	log  *slog.Logger

	mu   sync.Mutex
	jobs map[string]*job
}

var _ provider.PrintRunner = (*Runner)(nil)

// New returns the runner of opts.Driver's agents.
func New(opts Options) *Runner {
	if opts.Clock == nil {
		opts.Clock = platform.AwakeClock
	}
	if opts.Network == nil {
		opts.Network = platform.UnknownNetwork
	}
	if opts.StallLimit <= 0 {
		opts.StallLimit = DefaultStallLimit
	}
	if opts.Check <= 0 {
		opts.Check = DefaultCheck
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Runner{opts: opts, log: log, jobs: map[string]*job{}}
}

// job is one entry of the table: reserved from before its agent starts,
// so a second launch of its id is refused meanwhile.
type job struct {
	job       provider.PrintJob
	onExit    func(provider.PrintExit)
	startedAt time.Duration // awake
	// net is the network as the job saw it, read from its launch on; its
	// watch (Runner.watch) alone uses it.
	net *netWatch

	mu    sync.Mutex
	agent Agent // nil while it starts
	// stop is why the job was stopped, the first one; zero when it was
	// not.
	stop jobStop
}

// jobStop is why the core, or the driver, stops a job.
type jobStop struct {
	reason string
	// cause is the stop's external cause, "" when it is the agent's own
	// failure or a cancel.
	cause provider.ExternalCause
	// budget: the job's time limit cut it. That limit is the job's own
	// budget, chosen by the user: its cut is always the agent's own
	// failure, never the network's, whatever the network did meanwhile.
	budget bool
}

// Launch starts job's agent; onExit is called exactly once, on a goroutine
// of the runner's, once the agent ended and its output was read. An agent
// that is not ready (Ready) or that the driver could not start is an error
// and nothing starts; so is a job whose id runs already, which is left
// untouched.
func (r *Runner) Launch(pj provider.PrintJob, onExit func(provider.PrintExit)) error {
	if pj.ID == "" {
		return errors.New("plan agent without a job id")
	}
	if r.opts.Driver == nil {
		return errors.New("plan agents: no driver")
	}
	if r.opts.Ready != nil {
		if err := r.opts.Ready(context.Background(), pj.Agent); err != nil {
			return err
		}
	}
	r.mu.Lock()
	if r.jobs[pj.ID] != nil {
		r.mu.Unlock()
		return fmt.Errorf("plan agent %s already running", pj.ID)
	}
	j := &job{job: pj, onExit: onExit, startedAt: r.opts.Clock.Awake(), net: newNetWatch(r.opts.Network, r.opts.Clock)}
	r.jobs[pj.ID] = j
	r.mu.Unlock()

	a, err := r.opts.Driver.Start(Run{Job: pj, Clock: r.opts.Clock, Stop: func(reason string) { r.stopJob(j, jobStop{reason: reason}) }})
	if err != nil {
		r.mu.Lock()
		delete(r.jobs, pj.ID)
		r.mu.Unlock()
		if r.opts.End != nil {
			r.opts.End(pj.ID)
		}
		return err
	}
	j.mu.Lock()
	j.agent = a
	stopped := j.stop.reason != ""
	j.mu.Unlock()
	r.mu.Lock()
	r.liveLocked()
	r.mu.Unlock()
	r.log.Info("plan agent launched", "job", pj.ID, "role", pj.Role, "dir", pj.Dir, "kind", pj.Kind, "agent", pj.Agent)
	if stopped {
		// Cancelled, or stopped by its driver, while it started.
		go a.Stop()
	}
	go r.watch(j)
	return nil
}

// watch stops the agent at its awake-time limit, or when it went longer
// than the stall limit with no output and no tool call in progress; both
// count awake time only, and the stall's silence only while the network
// is not offline. A stall after a retry the agent announced is that
// retry's cause. It follows the network until the agent ended, then
// finishes the job.
func (r *Runner) watch(j *job) {
	a := j.agent
	t := time.NewTicker(r.opts.Check)
	defer t.Stop()
	for watching := true; ; {
		select {
		case <-a.Done():
			r.finish(j)
			return
		case <-j.net.changed:
			j.net.read()
			continue
		case <-t.C:
		}
		if !watching {
			continue
		}
		j.net.read()
		now := r.opts.Clock.Awake()
		if to := j.job.Timeout; to > 0 && now-j.startedAt >= to {
			r.stopJob(j, jobStop{reason: fmt.Sprintf("timed out after %d min of work", int(to/time.Minute)), budget: true})
			watching = false
		} else if act := a.Activity(); !act.ToolRunning && j.net.silence(act.LastOutput, now) > r.opts.StallLimit {
			r.stopJob(j, jobStop{reason: fmt.Sprintf("stalled: no answer from the model for %d min", int(r.opts.StallLimit/time.Minute)), cause: act.Retrying})
			watching = false
		}
	}
}

// Cancel stops job's agent; its onExit still comes, with the failure
// provider.FailureCancelled.
func (r *Runner) Cancel(jobID string) {
	r.mu.Lock()
	j := r.jobs[jobID]
	r.mu.Unlock()
	if j != nil {
		r.stopJob(j, jobStop{reason: provider.FailureCancelled})
	}
}

// stopJob stops j's agent for stop; the first stop wins, and a job that
// already left the table (it finished) is not stopped.
func (r *Runner) stopJob(j *job, stop jobStop) {
	r.mu.Lock()
	current := r.jobs[j.job.ID] == j
	r.mu.Unlock()
	if !current {
		return
	}
	j.mu.Lock()
	if j.stop.reason == "" {
		j.stop = stop
	}
	a := j.agent
	j.mu.Unlock()
	r.log.Warn("plan agent stopped", "job", j.job.ID, "reason", stop.reason, "cause", stop.cause)
	if a != nil {
		go a.Stop()
	}
}

// Running reports whether job's agent is still running (or starting).
func (r *Runner) Running(jobID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.jobs[jobID] != nil
}

// finish reads the agent's exit, takes the job out of the table, releases
// its owner and reports the exit. A stop's reason replaces any failure the
// agent's end gave: it is external only for its cause (a stall after a
// retry), never the agent unable to run. Then the one rule of the
// network, whatever the agent: a failure of the agent's own (not
// external, not a cancel, not unable to run, not the time limit's cut)
// that ends with the network offline, or after it went offline since the
// agent's last output, is the network's.
func (r *Runner) finish(j *job) {
	last := j.agent.Activity().LastOutput
	exit := j.agent.Exit(r.opts.Clock.Awake() - j.startedAt)
	r.mu.Lock()
	delete(r.jobs, j.job.ID)
	r.liveLocked()
	r.mu.Unlock()
	if r.opts.End != nil {
		r.opts.End(j.job.ID)
	}
	j.mu.Lock()
	stop := j.stop
	j.mu.Unlock()
	if stop.reason != "" {
		exit.Failure, exit.External, exit.Cause, exit.RetryAt, exit.CannotRun = stop.reason, stop.cause != "", stop.cause, time.Time{}, nil
	}
	if exit.Failure != "" && exit.Failure != provider.FailureCancelled && !exit.External && exit.CannotRun == nil && !stop.budget {
		j.net.read()
		if j.net.fellSince(last) {
			exit.External, exit.Cause = true, provider.ExternalNetwork
		}
	}
	if exit.Failure != "" {
		r.log.Warn("plan agent failed", "job", j.job.ID, "failure", exit.Failure, "cause", exit.Cause)
	}
	j.onExit(exit)
}

// liveLocked reports the running agents to Options.Live. r.mu is held.
func (r *Runner) liveLocked() {
	if r.opts.Live == nil {
		return
	}
	agents := make([]Agent, 0, len(r.jobs))
	for _, j := range r.jobs {
		j.mu.Lock()
		if j.agent != nil {
			agents = append(agents, j.agent)
		}
		j.mu.Unlock()
	}
	r.opts.Live(agents)
}
