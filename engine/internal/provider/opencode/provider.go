// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// DefaultExecutable is the CLI looked up in the login shell's PATH when no
// path is configured.
const DefaultExecutable = "opencode"

// Name is the agent's name as the user sees it, never translated.
const Name = "OpenCode"

// InstallURL is the OpenCode page that tells how to install it.
const InstallURL = "https://opencode.ai/docs"

// FolderTrust: OpenCode has no folder trust.
var FolderTrust = provider.FolderTrust{Kind: provider.FolderTrustNotNeeded, Doc: "https://opencode.ai/docs/"}

// DefaultStartTimeout bounds a server's start: from launch until it
// prints its listening line.
const DefaultStartTimeout = 30 * time.Second

// Options configure the OpenCode provider (tests: their own XDG folders
// in Env, fakeopencode as Executable).
type Options = agentkit.ServerOptions

// MinVersion is the oldest OpenCode the provider runs: the one its
// recordings were measured with. OpenCode 2 is a new API
// (routes under /api, typed events, forms for questions): a 1.x is not
// offered.
const MinVersion = "2.5.1"

// installCommand installs OpenCode 2 (npm `@opencode/cli`; `opencode-ai`
// is OpenCode 1), for the text of a CLI too old or of unknown version.
const installCommand = "npm install -g @opencode/cli"

// Provider is the OpenCode provider: every session has its own server.
type Provider struct {
	*agentkit.ServerProvider
	version *agentkit.VersionGate
	http    *http.Client
}

var (
	_ provider.Provider  = (*Provider)(nil)
	_ provider.RealPaths = (*Provider)(nil)
	_ provider.Agent     = (*Provider)(nil)
)

// New returns the provider; nothing starts until the first Open.
func New(opts Options) *Provider {
	sp := agentkit.NewServerProvider(opts, DefaultExecutable, DefaultStartTimeout, ErrNotFound)
	return &Provider{ServerProvider: sp, http: newHTTPClient(),
		version: agentkit.NewVersionGate(sp, Name, MinVersion, installCommand, slog.Default().With("provider", "opencode"))}
}

// Kind implements provider.Provider.
func (p *Provider) Kind() koewire.AgentProvider { return koewire.AgentProviderOpencode }

// Capabilities implements provider.Provider: questions, resume, and
// messages with the other sessions of the engine (the KoeCode tools
// send_message and list_recipients), which the engine hands it as new
// turns (internal_messages). There is no agent terminal of its own
// (pty_terminal: its TUI is an on-demand viewer), no hooks nor
// tool deny with a reason and no background turns.
func (p *Provider) Capabilities() []koewire.ProviderCapability {
	return []koewire.ProviderCapability{
		koewire.ProviderCapabilityCrossSessionMessaging,
		koewire.ProviderCapabilityAskUserQuestion,
		koewire.ProviderCapabilityResume,
		koewire.ProviderCapabilityInternalMessages,
		koewire.ProviderCapabilityAgentTerminal,
	}
}

// Available tells whether an OpenCode of MinVersion or newer is
// installed: the engine offers the provider (and announces it) only then.
// An older one leaves a line in the log.
func (p *Provider) Available(ctx context.Context) bool {
	_, err := p.version.Check(ctx)
	return err == nil
}

// Describe reports the modes and plan support of OpenCode 2.
func (p *Provider) Describe(ctx context.Context) provider.AgentInfo {
	info := provider.AgentInfo{
		Kind:            p.Kind(),
		Name:            Name,
		InstallURL:      InstallURL,
		FolderTrust:     FolderTrust,
		Capabilities:    p.Capabilities(),
		MCP:             true,
		PermissionModes: PermissionModes(),
		// It has no Auto (Permission): nothing asked while the user saved
		// no default.
		DefaultPermissionMode: provider.NewSessionMode(PermissionModes()),
		ModelChoice:           true,
		Unattended:            true,
		InstructionFile:       "AGENTS.md",
		// The skills folders in its config (skills), read when its server
		// starts: no reload.
		Skills: provider.SkillDelivery{Naming: provider.SkillsBare},
		// The model's variant (engineModel): a model without that variant
		// runs as it is.
		Efforts: provider.StandardEfforts(),
	}
	p.version.Describe(ctx, &info)
	return info
}

// ErrNotFound is a CLI the provider cannot find.
var ErrNotFound = errors.New("opencode: command not found")

// mcpServers are the session's MCP servers OpenCode gets in its
// server's configuration: the ones that are on and it takes.
func mcpServers(cfg provider.SessionConfig) []provider.SessionMCPServer {
	use, _ := provider.UsableMCPServers(cfg.MCPServers, takesTransport, slog.Default())
	return use
}

// Open implements provider.Provider: it writes the session's instructions,
// starts its server with the injected config and a new password, and
// resumes the saved OpenCode session or creates one. The server is the
// session's process (cfg.Spawner): it ends with the session.
func (p *Provider) Open(ctx context.Context, cfg provider.SessionConfig, host provider.Host) (provider.Session, error) {
	host, served, err := agentkit.CheckOpen(cfg, host, "opencode")
	if err != nil {
		return nil, err
	}
	if !served {
		return newSession(cfg, host, &server{}, &p.Prompts), nil
	}
	exe, err := p.version.Check(ctx)
	if err != nil {
		return nil, p.version.StartError(err)
	}
	instructions, plugin, err := writeSessionFiles(cfg)
	if err != nil {
		return nil, err
	}
	sc := ServerConfig{
		UserMCP:        mcpServers(cfg),
		PermissionMode: cfg.PermissionMode,
		Orchestrator:   cfg.Orchestrator,
		Instructions:   instructions,
		KoeCodeMCP:     cfg.KoeCodeMCP,
		Model:          cfg.Model,
		EnvPlugin:      plugin,
		PlanAgent:      cfg.PlanAgent,
		Skills:         provider.SkillRoots(cfg.KnowledgeDirs),
		Effort:         cfg.Effort,
	}
	var config injected
	if config.plain, err = sc.JSON(); err != nil {
		return nil, err
	}
	if cfg.PlanAgent == nil {
		sc.CodeMode = true
		if config.codeMode, err = sc.JSON(); err != nil {
			return nil, err
		}
	}
	srv, err := p.startServer(ctx, cfg, exe, config)
	if err != nil {
		return nil, err
	}
	s := newSession(cfg, host, srv, &p.Prompts)
	s.UseServer(srv.Server)
	if cfg.PlanAgent == nil {
		s.MCPServers(Name, takesTransport, nil) // the skipped ones' status lines
	}
	err = s.connect(ctx)
	if err == nil {
		err = s.listen(ctx)
	}
	if err != nil {
		return nil, s.Abort(err, texts.AgentStartFailed(Name, err.Error()), nil)
	}
	go s.watchServer()
	return s, nil
}
