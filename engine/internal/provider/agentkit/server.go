// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// ServerSlot is the session's process slot its server runs in. The engine
// owns "agent" and "shell".
const ServerSlot = "server"

// ServerOptions configure a provider whose sessions each run the agent's
// server.
type ServerOptions struct {
	// Executable is the CLI: a path, or a name found in the login shell's
	// PATH; empty is the provider's default. Tests point it at a fake
	// agent.
	Executable string
	// Shell is the login shell; empty is the user's.
	Shell string
	// Env is added to every server's environment (tests: their own
	// folders for the agent's state).
	Env []string
	// SetEnv, "NAME=value" each, is set in one server's environment after
	// the login shell's was read (ServerEnv): each replaces any value of
	// that name the environment had, appears once, and the login shell
	// never sees it (OpenCode's credentials and injected config). Set per
	// start, on a copy of the provider's options.
	SetEnv []string
	// SetEnvFor, when set, gives more of SetEnv from the environment the
	// server gets before them (ServerEnv): what the provider decides by a
	// variable that the engine, the user's login shell or the session sets
	// (OpenCode's injected config, by opencode.CodeModeEnv).
	SetEnvFor func(env []string) []string
	// StartTimeout bounds a server's start; zero is the provider's
	// default.
	StartTimeout time.Duration
	// OwnTransport: the server is spoken to over a connection of its own
	// (Codex's socket), not its stdio. Its stdin is /dev/null and what it
	// writes on stdout goes to the log, read as it comes so the pipe never
	// fills.
	OwnTransport bool
	// Listening, when set, is the line the server prints once it listens,
	// its first submatch the address, on ListenOn (Stdout needs
	// OwnTransport: without it stdout is the JSON-RPC channel). Each
	// complete line of that stream is matched as the stream is read
	// (Server.Listening).
	Listening *regexp.Regexp
	ListenOn  Stream
}

// ServerProvider is the part every provider whose sessions each run the
// agent's server shares: its options, its CLI and the client ids of its
// prompts. A provider embeds it, which gives it provider.Provider's Close
// and provider.RealPaths.
type ServerProvider struct {
	Opts ServerOptions
	// Prompts pairs the ids the provider gives prompts with the client's
	// ids, for the live chat and the history of every session.
	Prompts PromptIDs

	cli *CLI
}

// NewServerProvider is the shared part of a provider: opts with their
// defaults (defaultExe, defaultStart) and its CLI, notFound when it cannot
// be found.
func NewServerProvider(opts ServerOptions, defaultExe string, defaultStart time.Duration, notFound error) *ServerProvider {
	if opts.Executable == "" {
		opts.Executable = defaultExe
	}
	if opts.StartTimeout <= 0 {
		opts.StartTimeout = defaultStart
	}
	return &ServerProvider{Opts: opts, cli: &CLI{Name: opts.Executable, Shell: opts.Shell, NotFound: notFound}}
}

// Executable is the CLI's absolute path: the configured path, or the name
// looked up in the login shell's PATH (as the user's terminal would), else
// in the engine's, else where its installer puts it. CLI tells what of it
// is kept.
func (p *ServerProvider) Executable(ctx context.Context) (string, error) { return p.cli.Path(ctx) }

// Available tells whether the CLI is installed: the engine offers the
// provider (and announces it) only then.
func (p *ServerProvider) Available(ctx context.Context) bool {
	_, err := p.Executable(ctx)
	return err == nil
}

// RealPaths implements provider.RealPaths: these agents check a file by
// its real path (OpenCode asks an external_directory permission, besides
// the edit one, for a file reached through a symbolic link such as macOS's
// /var; Codex's sandbox allows writes under the cwd by its real path), and
// write by the paths they are given.
func (p *ServerProvider) RealPaths() bool { return true }

// Close implements provider.Provider: the provider shares nothing between
// sessions.
func (p *ServerProvider) Close() error { return nil }

// CheckOpen checks what every session of a provider with a server of its
// own needs (CheckConfig) and settles its host (provider.AllowAll when
// nil). served is false for a session opened only to read a conversation
// that has none: it starts no server.
func CheckOpen(cfg provider.SessionConfig, host provider.Host, name string) (h provider.Host, served bool, err error) {
	if err := CheckConfig(cfg, name); err != nil {
		return nil, false, err
	}
	if host == nil {
		host = provider.AllowAll{}
	}
	return host, !cfg.HistoryOnly || cfg.AgentSessionID != "", nil
}

// ServerSession is the part every session of a provider with a server of
// its own shares: its events (Emitter), its config and host, a context
// that lives until Close, the provider's prompt ids and the agent's session
// id. A session embeds it, which gives it provider.Session's Events, Done,
// AgentSessionID and Close.
type ServerSession struct {
	*Emitter

	Cfg  provider.SessionConfig
	Host provider.Host
	// Prompts is the provider's record of the prompts' client ids.
	Prompts *PromptIDs
	// Ctx lives until Close: the calls the session makes on its own.
	Ctx    context.Context
	cancel context.CancelFunc
	// HistoryMu makes the session's history reads go one at a time.
	HistoryMu sync.Mutex

	mu      sync.Mutex
	agentID string
	// mcpReported is set once the skipped MCP servers were shown.
	mcpReported bool
	// srv is the session's server (UseServer), released by Close and
	// Abort; nil for none.
	srv *Server
	// mode is the permission mode set while open (modeSet; SetMode).
	mode    koewire.PermissionMode
	modeSet bool
}

// PermissionMode is the session's permission mode in force: the one set
// while open (SetMode), else the one it was launched with. What the
// engine allows on its side (files, commands, KoeCode tools) follows it.
func (s *ServerSession) PermissionMode() koewire.PermissionMode {
	mode, _ := s.ModeSet()
	return mode
}

// ModeSet is the mode in force and whether it was set while open.
func (s *ServerSession) ModeSet() (koewire.PermissionMode, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.modeSet {
		return s.mode, true
	}
	return s.Cfg.PermissionMode, false
}

// SetMode records mode as the session's mode in force, once the agent
// switched to it (provider.ModeSwitcher).
func (s *ServerSession) SetMode(mode koewire.PermissionMode) {
	s.mu.Lock()
	s.mode, s.modeSet = mode, true
	s.mu.Unlock()
}

// UseServer makes srv the session's server: Close and Abort release it
// (Server.Release) once its slot was closed.
func (s *ServerSession) UseServer(srv *Server) {
	s.mu.Lock()
	s.srv = srv
	s.mu.Unlock()
}

// server is the session's server, nil for none.
func (s *ServerSession) server() *Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.srv
}

// MCPServers are the MCP servers the session's agent gets
// (provider.UsableMCPServers with takes); the first time, the skipped ones
// are shown in the chat, one status line each, named for agent: once per
// session, not at every resume or /clear.
func (s *ServerSession) MCPServers(agent string, takes func(transport string) bool, log *slog.Logger) []provider.SessionMCPServer {
	use, skipped := provider.UsableMCPServers(s.Cfg.MCPServers, takes, log)
	s.mu.Lock()
	first := !s.mcpReported
	s.mcpReported = true
	s.mu.Unlock()
	if first {
		provider.ReportSkippedMCPServers(agent, skipped, s.AgentSessionID(), s.Emit)
	}
	return use
}

// StatusLine shows text in the chat as a line of the agent's, not a reply:
// an EvNotification whose Source is provider.StatusLineSource (the one the
// session's live state shows) and whose Error is the text, stamped with
// the conversation the session follows. Every status line of a provider
// with a server of its own goes through it.
func (s *ServerSession) StatusLine(text koewire.Text) {
	s.Emit(provider.StatusLineEvent(text, s.AgentSessionID()))
}

// NewServerSession is a session's shared part, open.
func NewServerSession(cfg provider.SessionConfig, host provider.Host, prompts *PromptIDs) *ServerSession {
	ctx, cancel := context.WithCancel(context.Background())
	return &ServerSession{Emitter: NewEmitter(), Cfg: cfg, Host: host, Prompts: prompts, Ctx: ctx, cancel: cancel}
}

// AgentSessionID implements provider.Session: the agent's own id of the
// conversation the session follows ("" before it has one).
func (s *ServerSession) AgentSessionID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.agentID
}

// SetAgentSessionID makes id the conversation the session follows.
func (s *ServerSession) SetAgentSessionID(id string) {
	s.mu.Lock()
	s.agentID = id
	s.mu.Unlock()
}

// EndContext ends Ctx, as Close does.
func (s *ServerSession) EndContext() { s.cancel() }

// Close implements provider.Session: it ends Ctx, stops the server and its
// children (the slot's process group) and closes Events.
func (s *ServerSession) Close() error {
	return s.Shutdown(func() error {
		s.cancel()
		err := s.Cfg.Spawner.Close(ServerSlot)
		s.server().Release()
		return err
	})
}

// Abort undoes an open that failed once its server started (Ctx ends, the
// server stops) and returns err as a provider.StartError: err itself when
// it is one, else msg with output's (nil: none), the end of what the
// server wrote, read once it stopped.
func (s *ServerSession) Abort(err error, msg koewire.Text, output func() string) error {
	s.cancel()
	_ = s.Cfg.Spawner.Close(ServerSlot)
	defer s.server().Release()
	if se := (*provider.StartError)(nil); errors.As(err, &se) {
		return err
	}
	se := &provider.StartError{Message: msg, Err: err}
	if output != nil {
		se.Output = output()
	}
	return se
}

// ServerExited is the event of a server (agent's name) that ended by
// itself with exit status code: an error item, for WatchServer.
func (s *ServerSession) ServerExited(agent string, code int) provider.Event {
	return provider.Event{Kind: provider.EvFailed, Error: texts.AgentServerExited(agent, code), AgentSessionID: s.AgentSessionID()}
}

// Cleared reports a /clear that made the session follow conversation id
// (model its model): the old one ends (EvEnded, reason clear) and the new
// one starts (EvStarted, source clear), as Claude Code's /clear, so the
// chat and the history start empty.
func (s *ServerSession) Cleared(old, id, model string) {
	s.Emit(provider.Event{Kind: provider.EvEnded, AgentSessionID: old, Reason: provider.SourceClear, Restart: true})
	s.Emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: id, Source: provider.SourceClear, Model: model})
}

// Prompt is a prompt a session is about to send, as BeginPrompt read it.
type Prompt struct {
	// Text is the prompt as the user wrote it.
	Text string
	// Slash is the command it is (provider.ClearCommand, CompactCommand),
	// "" for a prompt.
	Slash string
	// Voice, from the prompt or the engine's provenance: the agent is asked
	// to answer for text to speech.
	Voice bool
	// Origin is the engine's provenance of the prompt (only for a prompt).
	Origin provider.PromptContext
	// ClientID is the client's message id: the provenance's, else the
	// prompt's own.
	ClientID string

	// sent is the prompt as the engine gave it.
	sent provider.Prompt
}

// Context is what the agent gets with the prompt besides its text: the
// voice context and the provenance's Extra, "" for none and for a slash
// command.
func (p Prompt) Context() string {
	if p.Slash != "" {
		return ""
	}
	return agenttext.PromptContext(p.Voice, p.Origin.Language, p.Origin.Extra)
}

// BeginPrompt reads a prompt the session was given: ErrEmptyPrompt when
// it has nothing to send; else ready's error, when ready (what the session
// needs to send anything) fails; else a slash command, or a prompt with the
// engine's provenance, taken now by the prompt's id (Host.PromptSent)
// since its context travels with it. A slash command the provider sends
// to its agent as a prompt takes its provenance with SendsAsPrompt.
func (s *ServerSession) BeginPrompt(p provider.Prompt, ready func() error) (Prompt, error) {
	if Empty(p.Text) && len(p.Images) == 0 {
		return Prompt{}, ErrEmptyPrompt
	}
	if ready != nil {
		if err := ready(); err != nil {
			return Prompt{}, err
		}
	}
	out := Prompt{Text: p.Text, Slash: Slash(p.Text), sent: p}
	if len(p.Images) > 0 {
		out.Slash = ""
	}
	if out.Slash != "" {
		return out, nil
	}
	out.takeOrigin(s)
	return out, nil
}

// SendsAsPrompt takes the provenance of the slash command p, which the
// provider sends to its agent as a prompt (a turn of the agent's): by its
// id, as any prompt's, so its record does not stay behind to match a
// later prompt by its text. The command gets no context of its own (Context
// stays empty): only its origin and the client's message id.
func (s *ServerSession) SendsAsPrompt(p *Prompt) {
	p.takeOrigin(s)
}

// takeOrigin takes p's provenance by its id.
func (p *Prompt) takeOrigin(s *ServerSession) {
	p.Origin = s.Host.PromptSent(s.Cfg.SessionID, p.sent)
	p.Voice = p.Origin.Voice || p.sent.Voice
	p.ClientID = ClientID(p.Origin, p.sent)
}

// PromptItem is the provider's id of the prompt sent under messageID
// (provider.PromptItems): its history names an unpaired prompt by it.
func (s *ServerSession) PromptItem(messageID string) string {
	if s.Prompts == nil {
		return ""
	}
	return s.Prompts.Key(messageID)
}

// ResolvePromptID completes the EvPromptSubmitted ev with the client's
// message id: for a prompt the provider named promptID ("" when the agent
// gave none), the client's id it was sent with; else (typed in the
// agent's own terminal) the engine's provenance's id or the item's
// (TypedPromptID), so the live chat shows it.
func (s *ServerSession) ResolvePromptID(ev *provider.Event, promptID string) {
	if promptID != "" {
		if clientID, ours := s.Prompts.Get(promptID); ours {
			ev.MessageID = clientID
			return
		}
	}
	ev.MessageID = TypedPromptID(s.Host, s.Cfg.SessionID, ev.Text, ev.ID)
}
