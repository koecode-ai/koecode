// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package builtin is the composition root of the agent providers: the only
// package that names them (besides their tests and test doubles). The
// engine asks it for the agents (Agents, available or not), the providers
// of the ones it runs (Providers) and the executors of plan agents
// (NewPrintRunners; the default agent, "", is Claude Code), and uses them through the common agent interface
// (provider.Agent, provider.Provider, provider.PrintRunners). The domain
// and the sessions never import it: the engine's commands hand them what
// it gives.
package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/provider/opencode"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/wire/koewire"
)

// Options configure the built-in providers.
type Options struct {
	// ClaudeCode configures the Claude Code provider.
	ClaudeCode claudecode.Options
	// OpenCode configures the OpenCode provider.
	OpenCode opencode.Options
	// Codex configures the Codex provider.
	Codex codex.Options
	// ACP configures the ACP provider; New gives it the catalogue's agents
	// (Agents and Reported).
	ACP acp.Options
	// Catalog configures the ACP part of the agent catalogue: the file of
	// the user's agents, the login shell its CLIs are looked up in, and
	// what is called when it changes (New).
	Catalog acp.CatalogOptions

	// terminals, set by New, gets what the agents' own terminals need of
	// the providers Agents makes.
	terminals *terminals
}

// Agents returns every built-in agent, available here or not, always in
// the same order: Claude Code (the default), Codex, OpenCode, and the ACP
// provider, which runs every ACP agent of the catalogue and is always
// available.
func Agents(opts Options) []provider.Agent {
	claude := claudecode.New(opts.ClaudeCode)
	a := acp.New(opts.ACP)
	opts.terminals.set(claude, a)
	return []provider.Agent{claude, codex.New(opts.Codex), opencode.New(opts.OpenCode), a}
}

// Providers returns one provider per agent kind the engine runs: the
// agents of Agents it runs (runs), in its order, so the first, Claude
// Code, is the default for new sessions.
func Providers(opts Options) []provider.Provider {
	var ps []provider.Provider
	for _, a := range Agents(opts) {
		if runs(a.Describe(context.Background())) {
			ps = append(ps, a)
		}
	}
	return ps
}

// runs tells whether the engine runs the agent info describes, as it
// found it when it started. Claude Code, the default agent
// (provider.DefaultAgent), always: whether its CLI is one the engine runs
// is decided at each start of a session of it (claudecode.Provider.Open),
// so a CLI installed or updated while the engine runs starts sessions
// without a restart, and the sessions saved of it are its provider's
// whatever the start found. OpenCode only when its CLI is installed then,
// and Codex only when its CLI is installed and not older than
// codex.MinVersion (an older one leaves a line in the log): one installed
// later runs after a restart. ACP always,
// last, so an ACP agent installed later runs without a restart.
func runs(info provider.AgentInfo) bool {
	return info.Available || string(info.Kind) == provider.DefaultAgent
}

// HookLogger is the engine's log of its sessions' hooks
// (session.Config.OnHook): the core's (tuihooks.HookLogger), each hook
// read as its session's agent: Claude Code's own hooks say more (its
// HookLog); Qwen Code has only the shared ones.
func HookLogger(log *slog.Logger) func(sessionID, agent, name string, raw json.RawMessage, t time.Time) {
	return tuihooks.HookLogger(log, map[string]tuihooks.HookLog{string(koewire.AgentProviderClaudeCode): claudecode.HookLog})
}

// ClaudePrintOptions configure Claude Code's executor of plan agents
// (`claude -p`).
type ClaudePrintOptions = claudecode.PrintOptions

// PrintOptions configure the executors of plan agents.
type PrintOptions struct {
	// Claude configures Claude Code's executor; its End also releases the
	// owner of the other agents' jobs.
	Claude ClaudePrintOptions
	// Providers are the engine's providers (Engine.Providers): the other
	// agents' plan agents are sessions of theirs (agentkit.NewPrintRunner).
	// An agent kind not among them is not installed here.
	Providers []provider.Provider
	// Catalog tells, before each launch, whether the job's agent is still
	// installed and signed in; nil checks nothing.
	Catalog provider.AgentCatalog
	// Spawner is the engine's host bound to the owner run/<jobID>, opened;
	// nil leaves only Claude Code's executor.
	Spawner func(jobID string) (provider.Spawner, error)
	// StateDir is where the plan agents' sessions keep their files.
	StateDir string
	// Subscription receives what the plan agents report of their agent's
	// subscription (the engine's meter); nil drops it.
	Subscription provider.SubscriptionSink
}

// PrintSlot is the host slot of a plan agent in its run owner.
const PrintSlot = claudecode.PrintSlot

// NewPrintRunners are the executors of plan agents by agent kind, each the one runner core (printrun.Runner) with
// its agent's driver. Claude Code runs them with `claude -p`, and it is the
// default (""); Codex, OpenCode and the ACP agents through their sessions
// (agentkit.NewPrintRunner), when their provider runs here. Every kind,
// Claude Code included, is checked against the catalogue before each
// launch (ready): an agent not installed or not signed in fails at Launch,
// with nothing started. An agent kind with no executor here gives
// provider.ErrNoPrintRunner. It first kills the orphans a
// previous run left in opts.Claude.PIDFile.
func NewPrintRunners(opts PrintOptions) provider.PrintRunners {
	r := printRunners{runners: map[koewire.AgentProvider]provider.PrintRunner{}, catalog: opts.Catalog, subscription: opts.Subscription}
	claude := opts.Claude
	claude.Ready = r.ready(koewire.AgentProviderClaudeCode)
	r.runners[koewire.AgentProviderClaudeCode] = claudecode.NewPrintRunner(claude)
	if opts.Spawner == nil {
		return r
	}
	for _, p := range opts.Providers {
		kind := p.Kind()
		if kind == koewire.AgentProviderClaudeCode {
			continue
		}
		r.runners[kind] = agentkit.NewPrintRunner(agentkit.PrintOptions{
			Provider: p,
			Name:     agentNames[kind],
			Spawner:  opts.Spawner,
			End:      opts.Claude.End,
			Ready:    r.ready(kind),
			StateDir: opts.StateDir,
			Clock:    opts.Claude.Clock,
			Network:  opts.Claude.Network,
			Logger:   opts.Claude.Logger,
		})
	}
	return r
}

// printRunners are the executors by agent kind.
type printRunners struct {
	runners      map[koewire.AgentProvider]provider.PrintRunner
	catalog      provider.AgentCatalog
	subscription provider.SubscriptionSink
}

// meteredRunner gives each job a PrintJob.Subscription that reports to
// the engine's meter by the job's agent.
type meteredRunner struct {
	provider.PrintRunner
	kind koewire.AgentProvider
	sink provider.SubscriptionSink
}

func (r meteredRunner) Launch(job provider.PrintJob, onExit func(provider.PrintExit)) error {
	if job.Subscription == nil {
		agent := job.Agent
		if agent == "" {
			agent = string(r.kind)
		}
		job.Subscription = func(rep provider.SubscriptionReport) { r.sink(agent, rep) }
	}
	return r.PrintRunner.Launch(job, onExit)
}

// agentNames are the built-in agents' names, for the error of one without
// an executor.
var agentNames = map[koewire.AgentProvider]string{
	koewire.AgentProviderClaudeCode: claudecode.Name,
	koewire.AgentProviderOpencode:   opencode.Name,
	koewire.AgentProviderCodex:      codex.Name,
	acp.Kind:                        acp.Name,
}

// For implements provider.PrintRunners. A job that names no kind has no
// executor: whoever launches it resolves its agent first, and no executor
// chooses one of its own. A built-in agent whose provider does not run
// here is not installed.
func (r printRunners) For(kind koewire.AgentProvider) (provider.PrintRunner, error) {
	if kind == "" {
		return nil, errNoKind
	}
	if pr, ok := r.runners[kind]; ok {
		if r.subscription != nil {
			return meteredRunner{PrintRunner: pr, kind: kind, sink: r.subscription}, nil
		}
		return pr, nil
	}
	name := agentNames[kind]
	if name == "" {
		return nil, provider.NoPrintRunnerError(string(kind))
	}
	if r.catalog != nil {
		if info, ok := r.catalog.Lookup(context.Background(), string(kind)); ok && !info.Available {
			return nil, provider.AgentNotInstalledError(info)
		}
	}
	return nil, provider.NoPrintRunnerError(name)
}

// errNoKind is For's error for a job that names no kind of agent.
var errNoKind = fmt.Errorf("%w: the job names no kind of agent", provider.ErrNoPrintRunner)

// ready is the check before each launch of kind's agents: the job's agent
// (its kind for a native one, its catalogue id for an ACP one) is still in
// the catalogue, installed and not asking to sign in.
func (r printRunners) ready(kind koewire.AgentProvider) func(ctx context.Context, agent string) error {
	return func(ctx context.Context, agent string) error {
		if r.catalog == nil {
			return nil
		}
		id := agent
		if id == "" {
			if kind == acp.Kind {
				return provider.AgentUnknownError("")
			}
			id = string(kind)
		}
		info, ok := r.catalog.Lookup(ctx, id)
		if !ok {
			return provider.AgentUnknownError(id)
		}
		return provider.AgentCanRun(info)
	}
}

// ModelCatalogOptions configure the catalog of models of the plans'
// pickers (claudecode's).
type ModelCatalogOptions = claudecode.ModelCatalogOptions

// ModelOption is a model of the catalog.
type ModelOption = claudecode.ModelOption

// ModelCatalog is the catalog of models of the plans' pickers, asked to
// the installed Claude Code.
type ModelCatalog = claudecode.ModelCatalog

// NewModelCatalog is the catalog with the list kept in opts.File, or the
// fallback models when there is none.
func NewModelCatalog(opts ModelCatalogOptions) *ModelCatalog {
	return claudecode.NewModelCatalog(opts)
}

// SweepSessionFiles removes the files of the session's MCP servers the
// agents' providers keep under stateDir (Claude Code's
// claudecode.MCPConfigPath) of every session running says does not run:
// what an engine that stopped without closing its sessions left. It
// returns the names of the files removed.
func SweepSessionFiles(stateDir string, running func(sessionID string) bool) []string {
	return claudecode.SweepMCPConfigs(stateDir, running)
}

// ForgetSessionFiles removes those files of session sessionID: the session
// was deleted.
func ForgetSessionFiles(stateDir, sessionID string) error {
	return claudecode.RemoveMCPConfig(stateDir, sessionID)
}
