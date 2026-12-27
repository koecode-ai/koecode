// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/wire/koewire"
)

// Name is the agent's name as the user sees it, never translated.
const Name = "Qwen Code"

// HistoryFunc reads the conversation of the session cfg describes
// (provider.HistoryReader.History): Qwen Code's ACP reader (qwen --acp,
// session/load), which builtin gives this package.
type HistoryFunc func(ctx context.Context, cfg provider.SessionConfig) ([]koewire.ChatItem, error)

// Options configure the provider.
type Options struct {
	// Executable is the CLI; empty is DefaultExecutable (found by the login
	// shell). Tests point it at fakeqwen.
	Executable string
	// Shell is the login shell; empty is the user's.
	Shell string
	// Env is added to every CLI's environment.
	Env []string
	// Server is the engine's hook server, shared with the other agents
	// that report through hooks: the provider neither starts nor closes it.
	Server func() (*tuihooks.HookServer, error)
	// History is the conversation's reader, for a session the engine did
	// not see live: never Qwen Code's own files. Nil reads nothing.
	History HistoryFunc
	// StartTimeout bounds a session's start: from the CLI's launch until
	// its first SessionStart (provider.StartWatcher). It is the ACP start
	// bound of the agent's catalogue entry, which builtin gives; zero is
	// DefaultStartTimeout.
	StartTimeout time.Duration
	// Typing is how the session's keyboard presses keys (its one key, the
	// cancel); zero is tuihooks.DefaultTyping.
	Typing tuihooks.Typing
	// Logger gets what the sessions log; nil is slog.Default().
	Logger *slog.Logger
}

// DefaultStartTimeout is the start bound when Options.StartTimeout is
// zero: the ACP provider's default, so a terminal that does not start
// falls back no sooner than an ACP start would fail.
const DefaultStartTimeout = 60 * time.Second

// Provider runs Qwen Code's terminal interface for a session of the ACP
// agent qwen: its sessions stay the ACP provider's in KoeWire, with the
// capabilities of an agent terminal.
type Provider struct {
	opts Options
}

var (
	_ provider.Provider        = (*Provider)(nil)
	_ provider.HistoryReader   = (*Provider)(nil)
	_ provider.EngineQuestions = (*Provider)(nil)
)

// New returns the provider; nothing starts until the first Open.
func New(opts Options) *Provider {
	if opts.Typing == (tuihooks.Typing{}) {
		opts.Typing = tuihooks.DefaultTyping
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Provider{opts: opts}
}

// Kind implements provider.Provider: Qwen Code is an ACP agent of the
// catalogue, whatever runs its session.
func (p *Provider) Kind() koewire.AgentProvider { return koewire.AgentProviderAcp }

// Capabilities implements provider.Provider: a session in Qwen Code's own
// terminal, followed by its hooks, that resumes its conversation, whose
// calls a PreToolUse hook may refuse.
func (p *Provider) Capabilities() []koewire.ProviderCapability { return capabilities() }

// capabilities are a session's in Qwen Code's terminal: the agent
// terminal's, and what every session of an ACP agent has (messages with
// the other sessions as new turns, questions through the engine's
// ask_user).
func capabilities() []koewire.ProviderCapability {
	return []koewire.ProviderCapability{
		koewire.ProviderCapabilityAgentTerminal,
		koewire.ProviderCapabilityPTYTerminal,
		koewire.ProviderCapabilityHooks,
		koewire.ProviderCapabilityToolDeny,
		koewire.ProviderCapabilityResume,
		koewire.ProviderCapabilityCrossSessionMessaging,
		koewire.ProviderCapabilityInternalMessages,
		koewire.ProviderCapabilityAskUserQuestion,
	}
}

// EngineQuestions implements provider.EngineQuestions: Qwen Code asks
// with the engine's ask_user; its own question tool is excluded at launch.
func (p *Provider) EngineQuestions() bool { return true }

// Close implements provider.Provider. The hook server is the engine's,
// shared: whoever started it closes it.
func (p *Provider) Close() error { return nil }

// Open implements provider.Provider: it resumes the session's
// conversation when the engine knows one (--resume), else starts one
// with a new id (--session-id), and starts the core's session
// (tuihooks.Session.Start): it registers the session's hook route on the
// engine's hook server, writes the session's system defaults file with the
// engine's hooks merged into the machine's (SystemDefaultsJSON: one that
// cannot be read fails the open, ErrMachineDefaults), makes the dual
// output and the input file, and builds the command through Qwen Code's
// profile (qwenProfile, launch), which writes the session's MCP
// configuration. Nothing is written in the project nor in ~/.qwen. A new conversation's first prompt goes on the input file once
// the CLI started it (its SessionStart), never as an argument.
func (p *Provider) Open(_ context.Context, cfg provider.SessionConfig, host provider.Host) (provider.Session, error) {
	if cfg.StateDir == "" || cfg.SessionID == "" {
		return nil, errors.New("qwen: session id and state directory are required")
	}
	if p.opts.Server == nil {
		return nil, errors.New("qwen: no hook server")
	}
	server, err := p.opts.Server()
	if err != nil {
		return nil, err
	}
	in := tuihooks.LaunchInput{Executable: p.opts.Executable, Shell: p.opts.Shell, Env: p.opts.Env}
	agentID := cfg.AgentSessionID
	if agentID != "" {
		in.Resume = agentID
	} else {
		agentID = ids.UUID()
		in.New = agentID
	}
	s := newSession(cfg, p.opts)
	s.Host = host
	if in.New != "" {
		s.initial = provider.Prompt{Text: cfg.InitialPrompt, ID: cfg.InitialPromptID, NewTurn: true}
	}
	defaults := func(url string) ([]byte, error) { return SystemDefaultsJSON(url, p.opts.Env) }
	if err := s.Start(server, agentID, nil, defaults, in); err != nil {
		return nil, err
	}
	// The servers Qwen Code cannot take (the launch logged them), one
	// status line each, once.
	_, skipped := mcpServers(cfg, nil)
	provider.ReportSkippedMCPServers(Name, skipped, agentID, s.Queue.Emit)
	return s, nil
}

// History implements provider.HistoryReader: the conversation through
// the reader the provider was given, without opening the session.
func (p *Provider) History(ctx context.Context, cfg provider.SessionConfig) ([]koewire.ChatItem, error) {
	if p.opts.History == nil || cfg.AgentSessionID == "" {
		return nil, nil
	}
	return p.opts.History(ctx, cfg)
}
