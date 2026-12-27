// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/printrun"
	"koecode.ai/engine/internal/wire/koewire"
)

// The driver of plan agents for the agents driven through their session
// (Codex, OpenCode, ACP agents), on the one runner core (printrun.Runner):
// one provider session per job, opened under the host owner run/<job id>,
// closed after the final turn. The core owns
// the job's life (the Ready check, the time and stall limits, the stop
// reason, the finish); the driver reports the session's events to it as
// its stall signal: every event is output, a tool started and not yet
// finished is a tool call in progress, and the agent's own retry
// (EvRetrying) is the cause it waits on until its next event.
//
// Only this driver answers permissions: the agent asks them through its
// session (EvPermissionRequested), and each is answered at once with the
// plan agent's fixed rule (provider.PlanPolicy). The KoeCode tools outside
// its role are refused by the engine's MCP server, which knows the job by
// the owner.

// Defaults of PrintOptions.
const (
	// DefaultPrintOpenTimeout is how long the session may take to open,
	// and then the call that hands it the job's prompt: both wait on the
	// agent's server, an external process that may never answer. The open
	// is waited for before the job runs, so no limit of the job's bounds
	// it; a prompt the server never takes fails the job with «the agent
	// did not take the prompt».
	DefaultPrintOpenTimeout = 2 * time.Minute
	// printAnswerTimeout bounds answering one permission the agent asked:
	// the answer is a call to the agent's server (OpenCode's HTTP reply),
	// which may never return, and the events loop that answers it must not
	// wait for it forever. A failed answer is logged, and the job's limits
	// still stop it.
	printAnswerTimeout = 30 * time.Second
	// printCancelTimeout bounds the session's Cancel when a job is
	// stopped: asking the agent's server to stop its turn (Codex's
	// turn/interrupt, OpenCode's abort, ACP's session/cancel once its
	// prompt is written) may never return. Whatever came of it, the job's
	// events end right after it and its session is closed, which ends the
	// agent.
	printCancelTimeout = 5 * time.Second
	// lastCommands is how many of the agent's last commands PrintExit keeps.
	lastCommands = 5
)

// PrintOptions configure the plan agents' runner of a provider.
type PrintOptions struct {
	// Provider runs the agent's sessions. Required.
	Provider provider.Provider
	// Name is the agent's name as the user sees it, for the errors.
	Name string
	// Spawner is the host bound to the owner run/<jobID>, opened. Required.
	Spawner func(jobID string) (provider.Spawner, error)
	// End releases the owner run/<jobID> once its agent ended, or did not
	// start; nil does nothing.
	End func(jobID string)
	// Ready is asked before each launch: nil when the agent can run, else
	// an error naming the agent and what is missing (installing it, signing
	// in). Nil is always ready.
	Ready func(ctx context.Context, agent string) error
	// StateDir is where the sessions keep their files; "" is a temporary
	// folder.
	StateDir string
	// Clock measures the limits in awake time; nil is platform.AwakeClock.
	Clock platform.Clock
	// Network is the system's network (printrun.Options.Network); nil is
	// platform.UnknownNetwork.
	Network platform.Network
	// StallLimit and Check are the core's (printrun.Options): zero is its
	// default. OpenTimeout: zero is DefaultPrintOpenTimeout.
	StallLimit  time.Duration
	Check       time.Duration
	OpenTimeout time.Duration
	// Logger (discarded when nil).
	Logger *slog.Logger
}

// NewPrintRunner returns the runner of opts.Provider's plan agents: the
// core with the provider session's driver.
func NewPrintRunner(opts PrintOptions) *printrun.Runner {
	if opts.OpenTimeout <= 0 {
		opts.OpenTimeout = DefaultPrintOpenTimeout
	}
	return printrun.New(printrun.Options{
		Driver:     printDriver{opts: opts},
		Ready:      opts.Ready,
		End:        opts.End,
		Clock:      opts.Clock,
		Network:    opts.Network,
		StallLimit: opts.StallLimit,
		Check:      opts.Check,
		Logger:     opts.Logger,
	})
}

// printDriver starts each job's provider session.
type printDriver struct{ opts PrintOptions }

// printAgent is one job's provider session.
type printAgent struct {
	opts   PrintOptions
	run    printrun.Run
	policy provider.PlanPolicy
	sess   provider.Session
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{} // closed when the turn ended (or the agent did)

	mu         sync.Mutex
	lastOutput time.Duration // awake
	tools      map[string]bool
	retrying   provider.ExternalCause
	exit       provider.PrintExit
	reply      string
	commands   []string
	models     []string
	failed     bool
	log        *os.File
}

// Start opens the job's session under the owner run/<job.ID> and sends its
// prompt. An agent not installed or that cannot run (launchError) is an
// error and nothing starts. A failure of the turn is the service's by the
// provider's words (EvFailed's External), else the agent's own: an agent
// that exits before its turn ended, for no reason it gave, too.
func (d printDriver) Start(run printrun.Run) (printrun.Agent, error) {
	if d.opts.Provider == nil || d.opts.Spawner == nil {
		return nil, errors.New("plan agents: no provider or process host")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &printAgent{
		opts: d.opts, run: run, policy: provider.PlanPolicyFor(run.Job),
		ctx: ctx, cancel: cancel, done: make(chan struct{}),
		lastOutput: run.Clock.Awake(), tools: map[string]bool{},
	}
	sess, err := a.open()
	if err != nil {
		cancel()
		return nil, d.launchError(err)
	}
	a.sess = sess
	if lf := run.Job.LogFile; lf != "" {
		if f, err := os.OpenFile(lf, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600); err == nil {
			a.log = f
		}
	}
	go a.events()
	return a, nil
}

func (a *printAgent) send(text string) context.CancelFunc {
	ctx, cancel := context.WithCancel(a.ctx)
	go func() {
		pctx, pcancel := context.WithTimeout(ctx, a.opts.OpenTimeout)
		defer pcancel()
		// A call the turn's end cancelled (its turn ended before the
		// call's answer came, as a server's POST may under load)
		// says nothing of the prompt: only a call that failed while the
		// job runs fails it.
		if err := a.sess.SendPrompt(pctx, provider.Prompt{Text: text}); err != nil && ctx.Err() == nil {
			a.run.Stop("the agent did not take the prompt: " + err.Error())
		}
	}()
	return cancel
}

// launchError is err, why a job's session did not open, classified: an
// agent not installed or that cannot run as the provider told it
// (provider.ErrAgentNotInstalled, provider.ErrCannotRun: its binary); a
// server that ended rejecting its arguments, by its parser's words in
// what it wrote (provider.StartError's Output), cannot run with that
// line; any other error is returned as it is, the agent's own failure.
func (d printDriver) launchError(err error) error {
	if errors.Is(err, provider.ErrAgentNotInstalled) || errors.Is(err, provider.ErrCannotRun) {
		return err
	}
	var se *provider.StartError
	if errors.As(err, &se) {
		if line := provider.RejectedArguments(se.Output); line != "" {
			return &provider.CannotRunError{Agent: d.opts.Name, Text: line, Err: err}
		}
	}
	return err
}

// open opens the job's provider session in its owner.
func (a *printAgent) open() (provider.Session, error) {
	job := a.run.Job
	sp, err := a.opts.Spawner(job.ID)
	if err != nil {
		return nil, err
	}
	stateDir := a.opts.StateDir
	if stateDir == "" {
		stateDir = os.TempDir()
	}
	cfg := provider.SessionConfig{
		SessionID:      "run-" + job.ID,
		Name:           job.Name,
		Cwd:            job.Dir,
		SystemPrompt:   job.SystemPrompt,
		PermissionMode: koewire.PermissionModeDefault,
		Model:          job.Model,
		KnowledgeDirs:  job.PluginDirs,
		KoeCodeMCP:     job.MCP,
		StateDir:       stateDir,
		Spawner:        sp,
		Agent:          job.Agent,
		PlanAgent:      &a.policy,
		Env:            job.Env,
		PathPrepend:    job.PathPrepend,
	}
	octx, cancel := context.WithTimeout(a.ctx, a.opts.OpenTimeout)
	defer cancel()
	return a.opts.Provider.Open(octx, cfg, planHost{policy: a.policy})
}

// events reads the session's events until its final turn ends: it answers every
// permission at once and records the reply, the usage, the commands, the
// failure and the stall signal.
func (a *printAgent) events() {
	defer close(a.done)
	endPrompt := a.send(a.run.Job.Prompt)
	defer func() { endPrompt() }()
	started := false
	for {
		var ev provider.Event
		var ok bool
		select {
		case ev, ok = <-a.sess.Events():
			if !ok {
				return
			}
		case <-a.sess.Done():
			a.setFailure("the agent exited before its turn ended", "", time.Time{})
			return
		case <-a.ctx.Done():
			return
		}
		a.record(ev)
		switch ev.Kind {
		case provider.EvPermissionRequested:
			allow := ev.Question == nil && a.policy.Allow(ev.Tool, ev.Input)
			ctx, cancel := context.WithTimeout(a.ctx, printAnswerTimeout)
			err := a.sess.AnswerPermission(ctx, provider.PermissionAnswer{Granted: allow, ToolUseID: ev.ToolUseID})
			cancel()
			a.logger().Info("plan agent permission answered", "job", a.run.Job.ID, "tool", ev.Tool, "granted", allow, "err", err)
		case provider.EvFailed:
			a.setFailure(ev.Error.Text, ev.External, ev.RetryAt)
		case provider.EvProcessingStarted:
			started = true
		case provider.EvProcessingFinished, provider.EvTurnInterrupted:
			// The turn's end, finished or interrupted (a cancel, or the
			// user's interrupt in the agent's own client).
			if started {
				if next := a.run.Job.NextPrompt; ev.Kind == provider.EvProcessingFinished && !a.failed && a.ctx.Err() == nil && next != nil {
					if text := next(); text != "" {
						started = false
						endPrompt()
						endPrompt = a.send(text)
						continue
					}
				}
				return
			}
		}
	}
}

// record keeps what PrintExit reports of ev, and ev as the agent's last
// output, with the tools it leaves in progress and the cause of its retry
// when ev is one (any other event ends it).
func (a *printAgent) record(ev provider.Event) {
	now := a.run.Clock.Awake()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastOutput = now
	a.retrying = ""
	if ev.Kind == provider.EvRetrying {
		a.retrying = ev.External
	}
	if a.log != nil {
		fmt.Fprintf(a.log, "%s kind=%d tool=%s text=%q\n", ev.Time.Format(time.RFC3339), ev.Kind, ev.Tool, ids.ClipEllipsis(ev.Text+ev.Error.Text, 2000))
	}
	switch ev.Kind {
	case provider.EvResponse:
		if ev.Text != "" {
			a.reply = ev.Text
		}
	case provider.EvUsage:
		if u := ev.Usage; u != nil && u.Unknown != provider.CountsAll {
			a.exit.Usage.Turns++
			a.exit.AddTokens(provider.PrintTokens{Input: int64(u.Input), Output: int64(u.Output),
				CacheRead: int64(u.CacheRead), CacheWrite: int64(u.CacheCreate5m + u.CacheCreate1h), Unknown: u.Unknown})
			if u.Model != "" && !slices.Contains(a.models, u.Model) {
				a.models = append(a.models, u.Model)
			}
		}
	case provider.EvSubscriptionUsage:
		if ev.Subscription != nil && a.run.Job.Subscription != nil {
			a.run.Job.Subscription(*ev.Subscription)
		}
	case provider.EvStarted:
		if ev.Model != "" && !slices.Contains(a.models, ev.Model) {
			a.models = append(a.models, ev.Model)
		}
	case provider.EvToolStarted:
		a.tools[ev.ToolUseID] = true
		if cmd := commandOf(ev); cmd != "" {
			a.commands = append(a.commands, ids.ClipEllipsis(cmd, 300))
			if len(a.commands) > lastCommands {
				a.commands = a.commands[len(a.commands)-lastCommands:]
			}
		}
	case provider.EvToolFinished, provider.EvPermissionDenied, provider.EvToolRejected:
		// The tool is over: it finished, the agent denied it, or its own
		// record says it was refused.
		delete(a.tools, ev.ToolUseID)
	}
}

// setFailure records the turn's failure; the first one wins.
func (a *printAgent) setFailure(text string, cause provider.ExternalCause, retryAt time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.failed {
		return
	}
	a.failed = true
	if text == "" {
		text = "the agent failed"
	}
	a.exit.Failure = ids.ClipEllipsis(text, 500)
	a.exit.Cause = cause
	a.exit.External = cause != ""
	a.exit.RetryAt = retryAt
}

// Activity is the session's stall signal: its last event, whether a tool
// it started has not finished, and the cause of the retry it announced
// last.
func (a *printAgent) Activity() printrun.Activity {
	a.mu.Lock()
	defer a.mu.Unlock()
	return printrun.Activity{LastOutput: a.lastOutput, ToolRunning: len(a.tools) > 0, Retrying: a.retrying}
}

// Stop cancels the session's turn, then ends the job's context, which
// ends the events.
func (a *printAgent) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), printCancelTimeout)
	_ = a.sess.Cancel(ctx)
	cancel()
	a.cancel()
}

// Done is closed once the turn ended, or the agent did.
func (a *printAgent) Done() <-chan struct{} { return a.done }

// Exit closes the session and reports what it recorded.
func (a *printAgent) Exit(elapsed time.Duration) provider.PrintExit {
	a.cancel()
	_ = a.sess.Close()
	a.mu.Lock()
	defer a.mu.Unlock()
	exit := a.exit
	if exit.Tokens != nil {
		exit.Tokens = new(*exit.Tokens)
	}
	exit.ResultText = a.reply
	exit.LastCommands = append([]string(nil), a.commands...)
	exit.Usage.WallClockMs = elapsed.Milliseconds()
	exit.Usage.Models = append([]string(nil), a.models...)
	if a.log != nil {
		_ = a.log.Close()
		a.log = nil
	}
	return exit
}

func (a *printAgent) logger() *slog.Logger {
	if a.opts.Logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return a.opts.Logger
}

// planHost is the provider.Host of a plan agent's session: no prompt
// context, and the tools its rule refuses are denied before they run.
type planHost struct{ policy provider.PlanPolicy }

func (planHost) PromptSent(string, provider.Prompt) provider.PromptContext {
	return provider.PromptContext{}
}

func (planHost) PromptSubmitted(string, string) provider.PromptContext {
	return provider.PromptContext{}
}

func (h planHost) ToolUse(_ string, req provider.ToolRequest) provider.ToolDecision {
	if strings.HasPrefix(req.Tool, "mcp__") && !h.policy.Allow(req.Tool, req.Input) {
		return provider.ToolDecision{Deny: true, Reason: "not available"}
	}
	return provider.ToolDecision{}
}

// commandOf is the shell command a tool event runs, "" when it runs none.
func commandOf(ev provider.Event) string {
	obj := provider.JSONObject(ev.Input)
	if obj == nil {
		return ""
	}
	switch v := obj["command"].(type) {
	case string:
		return v
	case []any:
		parts := make([]string, 0, len(v))
		for _, p := range v {
			if s, ok := p.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}
