// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Kind is the value of an ACP session's `provider` field.
const Kind = koewire.AgentProviderAcp

// Name is the provider's name as the user sees it, never translated: the
// name of a session whose agent is not known.
const Name = "ACP"

// DefaultStartTimeout bounds an agent's start: from launch until it
// answered initialize and the session is open.
const DefaultStartTimeout = 60 * time.Second

// DefaultCancelBound is the time an ACP agent gets to answer session/prompt
// after session/cancel. It is a limit on an external process, not a guess
// about the engine: the protocol has the agent end a cancelled turn, and
// one that needs longer than this is treated as not stopping, so the turn
// ends as cancelled and the agent is restarted on the same conversation.
// Long enough for an agent to unwind a tool, short enough that a stuck one
// does not hold the session.
const DefaultCancelBound = 30 * time.Second

// Agent is a catalogue agent the provider runs: its catalogue id, its name
// as the user sees it, and the command that starts it speaking ACP over
// stdio (a path, or a name found in the login shell's PATH).
type Agent struct {
	ID      string
	Name    string
	Command string
	Args    []string
	// Auto describes a known reviewer. Antigravity instead offers its
	// native auto only after discovery (interactiveModes).
	Auto Auto
	// ModeIDs are its own mode ids (agentModeIDs), for an agent whose ids
	// mean other modes than the shared table's; nil is that table.
	ModeIDs []ModeID
}

// Auto is an agent's own Auto mode: the session mode it selects
// (session/set_mode, the first of Modes the agent announces) or the
// options it is launched with, and how that mode decides.
type Auto struct {
	Modes []protocol.SessionModeId
	Args  []string
	Kind  provider.AutoKind
}

// native tells whether the agent has a mode of its own for Auto.
func (a Auto) native() bool { return len(a.Modes) > 0 || len(a.Args) > 0 }

// launchArgs are the arguments a session of cfg starts the agent with: the
// grant of the user's trust in its folder (SessionConfig.FolderTrustArgs),
// its own, then its Auto launch options in an Auto session (never a plan
// agent's, which runs in the agent's bypassPermissions mode).
func (a Agent) launchArgs(cfg provider.SessionConfig) []string {
	args := append(slices.Clone(cfg.FolderTrustArgs), a.Args...)
	if !provider.IsAuto(cfg.PermissionMode) || cfg.PlanAgent != nil || len(a.Auto.Args) == 0 {
		return args
	}
	return append(args, a.Auto.Args...)
}

// Options configure the ACP provider.
type Options struct {
	// Agents finds the catalogue agent of id; an error is the session's
	// (a *provider.AgentError carries its text). Nil knows no agent.
	Agents func(ctx context.Context, id string) (Agent, error)
	// Reported gets what a session learned about its agent from the
	// protocol: its login state, and the last error (zero: none). Nil
	// drops it.
	Reported func(id string, login provider.AgentLogin, lastError koewire.Text)
	// ReportedModels receives models advertised at session open.
	ReportedModels func(string, []provider.AgentModel)
	// ReportedModes gets the modes a session's agent announced
	// (announcedModes). Nil drops them.
	ReportedModes func(id string, modes []koewire.PermissionMode)
	// ReportedEfforts gets the effort levels a session's agent announced
	// (a configOption of category thought_level), by the agent's id.
	ReportedEfforts func(id string, efforts []string)
	// Terminal is the agent terminal a session of agent id opens in
	// (Catalog.Terminal), when it is interactive; nil, or false, opens it
	// over ACP.
	Terminal func(ctx context.Context, id string) (TerminalChoice, bool)
	// TerminalFailed gets the reason a start in agent id's terminal timed out
	// (Catalog.TerminalFailed), when the engine opens the session again
	// over ACP (SessionConfig.StartFallback). Nil drops it.
	TerminalFailed func(ctx context.Context, id string, reason koewire.Text)
	// Shell is the login shell; empty is the user's.
	Shell string
	// Env is added to every agent's environment (tests: the fake's
	// script and log).
	Env []string
	// StartTimeout bounds an agent's start; zero is DefaultStartTimeout.
	StartTimeout time.Duration
	// CancelBound is how long an agent gets to end a cancelled turn;
	// zero is DefaultCancelBound.
	CancelBound time.Duration
	// CallTimeout bounds the engine's requests to an agent but
	// session/prompt, which lasts the turn; zero is
	// jsonrpc.DefaultTimeout.
	CallTimeout time.Duration
	// Logger gets what the agents write on stderr, the lines that are not
	// JSON-RPC and the requests the provider turns down; nil is
	// slog.Default().
	Logger *slog.Logger
}

// Provider runs every ACP agent: each session has its own agent process,
// spoken to over stdio.
type Provider struct {
	*agentkit.ServerProvider
	opts Options
	log  *slog.Logger

	mu   sync.Mutex
	clis map[string]*agentkit.CLI
}

var (
	_ provider.Provider  = (*Provider)(nil)
	_ provider.RealPaths = (*Provider)(nil)
	_ provider.Agent     = (*Provider)(nil)
)

// New returns the provider; nothing starts until the first Open.
func New(opts Options) *Provider {
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	opts.Logger = log
	base := agentkit.ServerOptions{Shell: opts.Shell, Env: opts.Env, StartTimeout: opts.StartTimeout}
	return &Provider{
		ServerProvider: agentkit.NewServerProvider(base, "", DefaultStartTimeout, errNotFound),
		opts:           opts,
		log:            log.With("provider", "acp"),
		clis:           map[string]*agentkit.CLI{},
	}
}

// Kind implements provider.Provider.
func (p *Provider) Kind() koewire.AgentProvider { return Kind }

// Capabilities implements provider.Provider: what every ACP session has
// whatever its agent, messages with the other sessions of the engine (the
// KoeCode tools), handed to it as new turns (session/prompt); a session
// adds what its agent announced (provider.OpenedCapabilities).
func (p *Provider) Capabilities() []koewire.ProviderCapability { return staticCapabilities() }

// staticCapabilities are an ACP session's capabilities whatever its agent
// announces.
func staticCapabilities() []koewire.ProviderCapability {
	return []koewire.ProviderCapability{
		koewire.ProviderCapabilityCrossSessionMessaging,
		koewire.ProviderCapabilityInternalMessages,
		koewire.ProviderCapabilityAskUserQuestion,
	}
}

// EngineQuestions implements provider.EngineQuestions: ACP has no
// question of its own, so its agents ask with the engine's ask_user tool.
func (p *Provider) EngineQuestions() bool { return true }

// Available implements what the engine asks of a provider it may offer:
// the ACP provider is always there, whichever agent is installed.
func (p *Provider) Available(context.Context) bool { return true }

// Describe implements provider.Agent: the provider itself, always
// available; each agent is a catalogue entry.
func (p *Provider) Describe(context.Context) provider.AgentInfo {
	return provider.AgentInfo{
		Kind:                  Kind,
		Name:                  Name,
		Available:             true,
		Capabilities:          staticCapabilities(),
		PermissionModes:       provider.AllPermissionModes(),
		DefaultPermissionMode: provider.NewSessionMode(provider.AllPermissionModes()),
		ModelChoice:           true,
		Unattended:            true,
	}
}

// errNotFound is an agent command that cannot be found.
var errNotFound = errors.New("acp: command not found")

// executable is the absolute path of an agent's command: found once, a
// miss looked for again (agentkit.CLI).
func (p *Provider) executable(ctx context.Context, command string) (string, error) {
	p.mu.Lock()
	cli := p.clis[command]
	if cli == nil {
		cli = &agentkit.CLI{Name: command, Shell: p.opts.Shell, NotFound: errNotFound}
		p.clis[command] = cli
	}
	p.mu.Unlock()
	return cli.Path(ctx)
}

// agent is the session's catalogue agent.
func (p *Provider) agent(ctx context.Context, cfg provider.SessionConfig) (Agent, error) {
	if cfg.Agent == "" || p.opts.Agents == nil {
		err := provider.AgentUnknownError(cfg.Agent)
		return Agent{}, &provider.StartError{Message: err.(*provider.AgentError).Text, Err: err}
	}
	a, err := p.opts.Agents(ctx, cfg.Agent)
	if err != nil {
		var ae *provider.AgentError
		if errors.As(err, &ae) {
			return Agent{}, &provider.StartError{Message: ae.Text, Err: err}
		}
		return Agent{}, &provider.StartError{Message: texts.AgentStartFailed(cfg.Agent, err.Error()), Err: err}
	}
	if a.Name == "" {
		a.Name = a.ID
	}
	return a, nil
}

// report hands what a session learned about agent id to Options.Reported.
func (p *Provider) report(id string, login provider.AgentLogin, lastError koewire.Text) {
	if p.opts.Reported != nil && id != "" {
		p.opts.Reported(id, login, lastError)
	}
}

// reportEfforts hands the effort levels a session of agent id announced
// to Options.ReportedEfforts.
func (p *Provider) reportEfforts(id string, efforts []string) {
	if p.opts.ReportedEfforts != nil && id != "" {
		p.opts.ReportedEfforts(id, efforts)
	}
}

// reportModes hands the modes a session of agent id announced to
// Options.ReportedModes.
func (p *Provider) reportModes(id string, modes []koewire.PermissionMode) {
	if p.opts.ReportedModes != nil && id != "" {
		p.opts.ReportedModes(id, modes)
	}
}

// Open implements provider.Provider: it finds the session's agent and its
// command, starts the agent in the session's server slot with the login
// shell's environment, initializes it (protocol version 1, files and
// terminals offered) and opens its session: a new one, or the saved one
// resumed (session/resume, else session/load, else a new conversation
// with a status line). A new conversation then gets cfg.InitialPrompt as
// its first turn.
//
// An interactive session of an agent with a terminal of its own the
// catalogue chooses (openTerminal) opens there instead, still this
// provider's in KoeWire; when that terminal cannot open, or did not start
// (SessionConfig.StartFallback), the same conversation opens over ACP
// with a status line that says why.
func (p *Provider) Open(ctx context.Context, cfg provider.SessionConfig, host provider.Host) (provider.Session, error) {
	host, served, err := agentkit.CheckOpen(cfg, host, "acp")
	if err != nil {
		return nil, err
	}
	a, err := p.agent(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if !served {
		return newSession(p, cfg, host, a, nil), nil
	}
	ts, notice := p.openTerminal(ctx, cfg, host, a)
	if ts != nil {
		return ts, nil
	}
	srv, err := p.start(ctx, cfg, a, agentkit.ServerSlot)
	if err != nil {
		return nil, err
	}
	s := newSession(p, cfg, host, a, srv)
	octx, cancel := context.WithTimeout(ctx, p.Opts.StartTimeout)
	defer cancel()
	if err := s.open(octx, ctx); err != nil {
		return nil, s.Abort(err, p.startFailedText(a, err, octx, ctx), srv.StderrTail)
	}
	go s.watchServer()
	if notice != nil {
		s.StatusLine(*notice)
	}
	if cfg.InitialPrompt != "" && !cfg.HistoryOnly && cfg.AgentSessionID == "" {
		if err := s.SendPrompt(ctx, provider.Prompt{Text: cfg.InitialPrompt, ID: cfg.InitialPromptID}); err != nil {
			s.log.Warn("acp: the initial prompt was not sent", "err", err)
		}
	}
	return s, nil
}

// startFailedText is the text of agent a's start that failed with err
// under octx, the start's bound, within ctx: the start timed out, or it
// failed.
func (p *Provider) startFailedText(a Agent, err error, octx, ctx context.Context) koewire.Text {
	if errors.Is(octx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		return texts.AgentStartTimeout(a.Name, p.Opts.StartTimeout, err.Error())
	}
	return texts.AgentStartFailed(a.Name, err.Error())
}

// cancelBound is Options.CancelBound, DefaultCancelBound when zero.
func (p *Provider) cancelBound() time.Duration {
	if p.opts.CancelBound > 0 {
		return p.opts.CancelBound
	}
	return DefaultCancelBound
}

// start runs agent a in slot of the session.
func (p *Provider) start(ctx context.Context, cfg provider.SessionConfig, a Agent, slot string) (*agentkit.Server, error) {
	exe, err := p.executable(ctx, a.Command)
	if err != nil {
		return nil, provider.AgentNotFoundStartError(a.Name, a.Command, err)
	}
	spec := term.Spec{Path: exe, Args: a.launchArgs(cfg), Label: a.Name + " (ACP)"}
	if slot == agentkit.ServerSlot {
		return agentkit.StartServer(ctx, cfg, p.Opts, spec, a.Name, p.log)
	}
	return agentkit.StartServerIn(ctx, cfg, p.Opts, spec, slot, a.Name, p.log)
}
