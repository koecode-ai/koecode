// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// DefaultExecutable is the CLI looked up in the login shell's PATH when no
// path is configured.
const DefaultExecutable = "codex"

// MinVersion is the oldest Codex the provider runs: the release
// whose schema the protocol types come from and the recordings were made
// with. Older ones were never measured.
const MinVersion = "0.175.0"

// Kind is the value of a Codex session's `provider` field.
const Kind = koewire.AgentProviderCodex

// DefaultStartTimeout bounds a server's start: from launch until it
// answers initialize and the thread is open.
const DefaultStartTimeout = 30 * time.Second

// Options configure the Codex provider.
type Options struct {
	// Executable is the CLI: a path, or a name found in the login shell's
	// PATH; empty is DefaultExecutable. Tests point it at fakecodex.
	Executable string
	// Shell is the login shell; empty is the user's.
	Shell string
	// Env is added to every server's environment (tests: their own
	// CODEX_HOME).
	Env []string
	// StartTimeout bounds a server's start; zero is DefaultStartTimeout.
	StartTimeout time.Duration
	// ModelRetries is how many retries in a row of a turn whose model
	// cannot be reached stop it; zero is DefaultModelRetries,
	// negative never.
	ModelRetries int
	// Logger gets what the servers write on stderr, the lines that are not
	// JSON-RPC and the requests the provider turns down; nil is
	// slog.Default().
	Logger *slog.Logger
}

// Provider is the Codex provider: every session has its own
// `codex app-server`, spoken to over the loopback with the session's token,
// which its agent terminal joins (endpoint.go).
type Provider struct {
	*agentkit.ServerProvider
	// opts are the options New was given: the Codex-only ones are read
	// from here, the shared ones from ServerProvider.Opts.
	opts    Options
	log     *slog.Logger
	version *agentkit.VersionGate

	mu sync.Mutex
	// login is what the last session's start learned of the sign-in
	// (account/read); "" before any.
	login provider.AgentLogin
}

// setLogin keeps what a session's start learned of the sign-in.
func (p *Provider) setLogin(login provider.AgentLogin) {
	p.mu.Lock()
	p.login = login
	p.mu.Unlock()
}

var (
	_ provider.Provider  = (*Provider)(nil)
	_ provider.RealPaths = (*Provider)(nil)
	_ provider.Agent     = (*Provider)(nil)
)

// New returns the provider; nothing starts until the first Open.
func New(opts Options) *Provider {
	if opts.ModelRetries == 0 {
		opts.ModelRetries = DefaultModelRetries
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	base := agentkit.ServerOptions{Executable: opts.Executable, Shell: opts.Shell, Env: opts.Env, StartTimeout: opts.StartTimeout}
	sp := agentkit.NewServerProvider(base, DefaultExecutable, DefaultStartTimeout, ErrNotFound)
	log = log.With("provider", "codex")
	return &Provider{ServerProvider: sp, opts: opts, log: log,
		version: agentkit.NewVersionGate(sp, Name, MinVersion, updateCommand, log)}
}

// Kind implements provider.Provider.
func (p *Provider) Kind() koewire.AgentProvider { return Kind }

// Capabilities implements provider.Provider: resume, and messages with
// the other sessions of the engine (the KoeCode tools send_message and
// list_recipients), which the engine hands it as new turns
// (internal_messages), and an agent terminal on demand (`codex resume
// --remote`, joined to the session's server on the loopback).
// Questions come through the engine's ask_user tool (requestUserInput is
// experimental). No hooks nor tool deny with a reason and no background
// turns.
func (p *Provider) Capabilities() []koewire.ProviderCapability {
	return []koewire.ProviderCapability{
		koewire.ProviderCapabilityCrossSessionMessaging,
		koewire.ProviderCapabilityResume,
		koewire.ProviderCapabilityInternalMessages,
		koewire.ProviderCapabilityAskUserQuestion,
		koewire.ProviderCapabilityAgentTerminal,
	}
}

// EngineQuestions implements provider.EngineQuestions: Codex asks the
// user with the engine's ask_user tool.
func (p *Provider) EngineQuestions() bool { return true }

// Name is the agent's name as the user sees it, never translated.
const Name = "Codex"

// InstallURL is OpenAI's page that tells how to install the Codex CLI.
const InstallURL = "https://github.com/openai/codex"

// FolderTrust: Codex trusts a folder (trust_level in its config.toml) to
// load the folder's own .codex settings, hooks and rules, and its
// app-server, the engine's mode, asks nothing: on thread/start it marks the
// folder trusted itself when config.toml has no entry for it. So the
// engine grants nothing, and a folder the user declined is still trusted
// by Codex.
var FolderTrust = provider.FolderTrust{
	Kind: provider.FolderTrustNotNeeded,
	Doc:  "https://github.com/openai/codex/blob/main/codex-rs/app-server/README.md",
	Fragile: "that thread/start marks the folder trusted comes from its source; its README documents only when it does not. " +
		"Keeping the user's «no» would take trust_level = \"untrusted\" in config.toml, which the engine does not write",
}

// ErrNotFound is a CLI the provider cannot find.
var ErrNotFound = errors.New("codex: command not found")

// Check finds the CLI and checks its version (agentkit.VersionGate): its
// path, ErrNotFound, or an *agentkit.VersionError for one older than
// MinVersion.
func (p *Provider) Check(ctx context.Context) (string, error) { return p.version.Check(ctx) }

// Available tells whether a CLI of MinVersion or newer is installed: the
// engine offers the provider (and announces it) only then. An older one
// leaves a line in the log.
func (p *Provider) Available(ctx context.Context) bool {
	_, err := p.Check(ctx)
	return err == nil
}

// Describe implements provider.Agent: available with a CLI of MinVersion
// or newer; it applies the four permission modes (Policy) and takes any
// model, from a list it does not give; it runs plan agents (Unattended).
func (p *Provider) Describe(ctx context.Context) provider.AgentInfo {
	info := provider.AgentInfo{
		Kind:            Kind,
		Name:            Name,
		InstallURL:      InstallURL,
		FolderTrust:     FolderTrust,
		Capabilities:    p.Capabilities(),
		MCP:             true,
		PermissionModes: PermissionModes(),
		// autoMode, its reviewer model (auto_review), while the user saved
		// no default; default is Codex's Auto preset with the person
		// reviewing what would leave the sandbox.
		DefaultPermissionMode: provider.NewSessionMode(PermissionModes()),
		AutoKind:              provider.AutoClassifier,
		ModelChoice:           true,
		Unattended:            true,
		InstructionFile:       "AGENTS.md",
		// The skills folders as extra roots (skills/extraRoots/set), read
		// again with skills/list forceReload (ReloadKnowledge).
		Skills: provider.SkillDelivery{Naming: provider.SkillsBare, Reload: true},
		// Its reasoning efforts (model_reasoning_effort, turn/start effort)
		// that every model takes.
		Efforts: provider.StandardEfforts(),
	}
	p.mu.Lock()
	info.Login = p.login
	p.mu.Unlock()
	p.version.Describe(ctx, &info)
	return info
}

// updateCommand is the command that updates the CLI, for the text of one
// too old or of unknown version.
const updateCommand = "codex update"

// startError is the error of a CLI that cannot be used.
func (p *Provider) startError(err error) error { return p.version.StartError(err) }

// Open implements provider.Provider: it checks the CLI, starts the
// session's `codex app-server` (cfg.Spawner, so it ends with the session),
// initializes it and starts a thread or resumes the saved one. A new
// conversation then gets cfg.InitialPrompt as its first turn.
func (p *Provider) Open(ctx context.Context, cfg provider.SessionConfig, host provider.Host) (provider.Session, error) {
	host, served, err := agentkit.CheckOpen(cfg, host, "codex")
	if err != nil {
		return nil, err
	}
	if !served {
		return newSession(cfg, host, nil, &p.Prompts, p.opts.ModelRetries, p.log), nil
	}
	exe, err := p.Check(ctx)
	if err != nil {
		return nil, p.startError(err)
	}
	srv, err := p.startServer(ctx, cfg, exe)
	if err != nil {
		return nil, err
	}
	s := newSession(cfg, host, srv, &p.Prompts, p.opts.ModelRetries, p.log)
	s.UseServer(srv.Server)
	octx, cancel := context.WithTimeout(ctx, p.Opts.StartTimeout)
	defer cancel()
	err = srv.connect(octx, s.Ctx, s, p.log)
	if err == nil {
		err = s.open(octx)
	}
	if errors.Is(err, errNotSignedIn) {
		p.setLogin(provider.AgentLoginRequired)
		notSignedIn := provider.AgentNotSignedInError(provider.AgentInfo{ID: string(Kind), Name: Name})
		return nil, s.Abort(notSignedIn, provider.LoginRequiredText(string(Kind), Name), nil)
	}
	if err != nil {
		msg := texts.AgentStartFailed("Codex", err.Error())
		if errors.Is(octx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			// The start's own bound ran out, not the caller's.
			msg = texts.AgentStartTimeout("Codex", p.Opts.StartTimeout, err.Error())
		}
		return nil, s.Abort(err, msg, srv.stderrTail)
	}
	if !cfg.HistoryOnly {
		// Only a start asks for the account (session.open): a history
		// read tells nothing of it.
		p.setLogin(provider.AgentLoginOK)
	}
	go s.watchServer()
	if cfg.InitialPrompt != "" && !cfg.HistoryOnly && cfg.AgentSessionID == "" {
		if err := s.SendPrompt(ctx, provider.Prompt{Text: cfg.InitialPrompt, ID: cfg.InitialPromptID}); err != nil {
			s.log.Warn("codex: the initial prompt was not sent", "err", err)
		}
	}
	return s, nil
}
