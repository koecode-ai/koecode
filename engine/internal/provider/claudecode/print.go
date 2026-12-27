// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/printrun"
	"koecode.ai/engine/internal/term"
)

// Claude Code's driver of plan agents, on the one runner core
// (printrun.Runner), which owns the job's life: the job table, the Ready
// check, the awake-time and stall limits, the stop reason, Cancel and the
// finish. Each agent is `claude -p` with stream-json output, run headless
// through a login shell with `exec`, under the host owner run/<job id>
// (its own process group, recorded in the tracker, its cgroup on Linux),
// so that what it starts is found by ancestry.
//
// What only this driver does, and why:
//   - it reads the CLI's stream-json (printOutput): the agent is a piped
//     process, not a provider session, so its events, its reply, its usage
//     and its stall signal (the last event, the tool calls pending) come
//     from the lines it writes;
//   - it records the live agents' pids (PIDFile, through the core's Live)
//     and kills, at its start, the agents a crash of the engine left
//     (KillOrphans): a piped process outlives the engine that started it,
//     while a provider session's processes end with its server;
//   - it bounds how long the pipes may stay open once the agent exited
//     (DrainTimeout): a descendant that inherited them could hold them
//     open forever, and nothing else tells the driver that the agent's
//     output is complete.

// Defaults of PrintOptions.
const (
	// DefaultKillGrace is the time between SIGTERM and SIGKILL.
	DefaultKillGrace = 10 * time.Second
	// DefaultDrainTimeout is how long the pipes may stay open once the
	// agent exited: a descendant that inherited them could hold them open
	// forever.
	DefaultDrainTimeout = 5 * time.Second
)

// PrintSlot is the host slot of a plan agent in its run owner.
const PrintSlot = "agent"

// PrintOptions configure Claude Code's runner of plan agents.
type PrintOptions struct {
	// Executable is the CLI; empty is DefaultExecutable (found by the login
	// shell). Tests point it at fakeclaude.
	Executable string
	// Shell is the login shell; empty is the user's.
	Shell string
	// Env is added to every agent's environment.
	Env []string
	// Start runs the agent's command for job id under the host owner
	// run/<id> (host.Open and host.StartPiped). Required.
	Start func(jobID string, spec term.Spec) (*term.Piped, error)
	// End releases the owner run/<id> once its agent ended, or did not
	// start (host.CloseOwner); nil does nothing.
	End func(jobID string)
	// Ready is asked before each launch, as for every agent
	// (printrun.Options): nil when Claude Code can run, else an error
	// naming it and what is missing (installing it, signing in). Nil is
	// always ready.
	Ready func(ctx context.Context, agent string) error
	// PIDFile records the pids of the live agents (<data>/plans/agents.pids);
	// "" records nothing.
	PIDFile string
	// Clock measures the limits in awake time; nil is platform.AwakeClock.
	Clock platform.Clock
	// Network is the system's network (printrun.Options.Network); nil is
	// platform.UnknownNetwork.
	Network platform.Network
	// StallLimit and Check are the core's (printrun.Options): zero is its
	// default. KillGrace and DrainTimeout: the defaults above when zero.
	StallLimit   time.Duration
	Check        time.Duration
	KillGrace    time.Duration
	DrainTimeout time.Duration
	// Logger (discarded when nil).
	Logger *slog.Logger
	// EngineTag qualifies the agents' --name (provider.NativeAddress), as
	// the engine's sessions'; "" leaves the job's name.
	EngineTag string
}

// PrintRunner runs Claude Code's plan agents: the core (printrun.Runner)
// with the piped process's driver. It is safe for concurrent use.
type PrintRunner struct {
	*printrun.Runner
	opts PrintOptions
	log  *slog.Logger
}

var _ provider.PrintRunner = (*PrintRunner)(nil)

// NewPrintRunner returns the runner. It first kills the agents a previous
// run of the engine left in PIDFile, those whose pid is still a claude
// (KillOrphans).
func NewPrintRunner(opts PrintOptions) *PrintRunner {
	if opts.KillGrace <= 0 {
		opts.KillGrace = DefaultKillGrace
	}
	if opts.DrainTimeout <= 0 {
		opts.DrainTimeout = DefaultDrainTimeout
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	r := &PrintRunner{opts: opts, log: log}
	r.Runner = printrun.New(printrun.Options{
		Driver:     printDriver{r: r},
		Ready:      opts.Ready,
		End:        opts.End,
		Live:       r.recordPIDs,
		Clock:      opts.Clock,
		Network:    opts.Network,
		StallLimit: opts.StallLimit,
		Check:      opts.Check,
		Logger:     opts.Logger,
	})
	r.KillOrphans()
	return r
}

// printDriver starts each job's `claude -p`.
type printDriver struct{ r *PrintRunner }

// printAgent is one job's piped `claude -p`.
type printAgent struct {
	proc  *term.Piped
	out   *printOutput
	clock platform.Clock
	drain time.Duration
	// drained is closed once both pipes were read to their end.
	drained chan struct{}
}

// Start checks the CLI, opens the job's log and starts the agent under the
// owner run/<job.ID>. A CLI not there or that cannot run (runnable) is an
// error, before the log is opened and with nothing started.
func (d printDriver) Start(run printrun.Run) (printrun.Agent, error) {
	r, job := d.r, run.Job
	if r.opts.Start == nil {
		return nil, errors.New("plan agents: no process host")
	}
	exe, err := r.runnable(job)
	if err != nil {
		return nil, err
	}
	spec, err := r.printCommand(job, exe)
	if err != nil {
		return nil, err
	}
	out := newPrintOutput(job.LogFile, run.Clock)
	out.subscription = job.Subscription
	proc, err := r.opts.Start(job.ID, spec)
	if err != nil {
		out.closeLog()
		return nil, err
	}
	a := &printAgent{proc: proc, out: out, clock: run.Clock, drain: r.opts.DrainTimeout, drained: make(chan struct{})}
	r.log.Info("plan agent started", "job", job.ID, "pid", proc.Pid())

	in := proc.Stdin()
	send := func(text string) {
		if text != "" {
			err := json.NewEncoder(in).Encode(map[string]any{"type": "user", "session_id": "", "parent_tool_use_id": nil, "message": map[string]string{"role": "user", "content": text}})
			if err == nil {
				return
			}
		}
		_ = in.Close()
	}
	out.turnEnd = func(success bool) {
		if success && job.NextPrompt != nil {
			send(job.NextPrompt())
		} else {
			send("")
		}
	}
	go send(job.Prompt)
	var pipes sync.WaitGroup
	pipes.Add(2)
	go func() { defer pipes.Done(); out.readStdout(proc.Stdout()) }()
	go func() { defer pipes.Done(); _, _ = io.Copy(&out.stderr, proc.Stderr()) }()
	go func() { pipes.Wait(); close(a.drained) }()
	return a, nil
}

// Activity is the stream's stall signal: its last event, whether a tool
// call it made has no result yet, and the cause of the retry that event
// announced.
func (a *printAgent) Activity() printrun.Activity {
	a.out.mu.Lock()
	defer a.out.mu.Unlock()
	return printrun.Activity{LastOutput: a.out.lastEventAt, ToolRunning: len(a.out.pending) > 0, Retrying: a.out.retrying}
}

// Stop ends the agent and everything it started: SIGTERM to its group and
// its descendants' groups, SIGKILL after the grace period.
func (a *printAgent) Stop() { _ = a.proc.Close() }

// Done is closed once the process exited; Exit then reads the rest of its
// output.
func (a *printAgent) Done() <-chan struct{} { return a.proc.Exited() }

// Exit waits for the pipes to be read to their end, at most DrainTimeout:
// past it a descendant still holds them, and they are closed. It closes
// the log and reports the stream's exit.
func (a *printAgent) Exit(elapsed time.Duration) provider.PrintExit {
	select {
	case <-a.drained:
	case <-time.After(a.drain):
		_ = a.proc.Stdout().Close()
		_ = a.proc.Stderr().Close()
		<-a.drained
	}
	a.out.closeLog()
	return a.out.exit(elapsed, a.proc.ExitCode(), a.clock.Wall())
}

// recordPIDs writes the live agents' pids, so that the next run can kill
// those a crash orphaned. It is the core's Live, called under its table's
// lock.
func (r *PrintRunner) recordPIDs(agents []printrun.Agent) {
	if r.opts.PIDFile == "" {
		return
	}
	if len(agents) == 0 {
		_ = os.Remove(r.opts.PIDFile)
		return
	}
	pids := make([]string, 0, len(agents))
	for _, a := range agents {
		if pa, ok := a.(*printAgent); ok {
			pids = append(pids, strconv.Itoa(pa.proc.Pid()))
		}
	}
	slices.Sort(pids)
	if err := os.MkdirAll(filepath.Dir(r.opts.PIDFile), 0o700); err == nil {
		err = platform.WriteFileAtomic(r.opts.PIDFile, []byte(strings.Join(pids, "\n")+"\n"))
		if err != nil {
			r.log.Warn("plan agents' pid file", "err", err)
		}
	}
}

// KillOrphans kills, with what they started, the agents left in PIDFile by
// a previous run of the engine whose pid is still a claude (the pid may
// have been reused), and removes the file. It returns the pids it killed.
func (r *PrintRunner) KillOrphans() []int {
	if r.opts.PIDFile == "" {
		return nil
	}
	data, err := os.ReadFile(r.opts.PIDFile)
	if err != nil {
		return nil
	}
	var killed []int
	for _, field := range strings.Fields(string(data)) {
		pid, err := strconv.Atoi(field)
		if err != nil || pid <= 1 || !IsClaudeProcess(pid) {
			continue
		}
		r.log.Warn("killing an orphaned plan agent", "pid", pid)
		orphan := platform.AdoptTree(pid)
		for _, t := range append(orphan.Detached(), orphan) {
			t.Kill()
		}
		killed = append(killed, pid)
	}
	_ = os.Remove(r.opts.PIDFile)
	return killed
}

// IsClaudeProcess reports whether pid runs the Claude Code CLI: its
// executable or its first arguments (node running the CLI's script) name
// claude.
func IsClaudeProcess(pid int) bool {
	exe, args, err := platform.ProcessCommand(pid)
	if err != nil {
		return false
	}
	names := []string{exe}
	if len(args) > 0 {
		names = append(names, args[0])
	}
	if len(args) > 1 {
		names = append(names, args[1])
	}
	for _, n := range names {
		if strings.Contains(strings.ToLower(filepath.Base(n)), "claude") || strings.Contains(strings.ToLower(n), "claude-code") {
			return true
		}
	}
	return false
}
