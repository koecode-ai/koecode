// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/wire/koewire"
)

// Name is the agent's name as the user sees it, never translated.
const Name = "Claude Code"

// InstallURL is Anthropic's page that tells how to install Claude Code.
const InstallURL = "https://code.claude.com/docs/en/setup"

// FolderTrust is how Claude Code is told the user trusts a folder:
// projects["<folder>"].hasTrustDialogAccepted in its ~/.claude.json (under
// $CLAUDE_CONFIG_DIR when it is set), the folder being the root of its git
// repository, or the folder outside one, as its documents say, spelled as
// the CLI spells it (folderkey.ClaudeProject: forward slashes on Windows).
// The CLI shows its folder-trust dialog in its interactive mode, the
// engine's, and no option skips it.
var FolderTrust = provider.FolderTrust{
	Kind:    provider.FolderTrustConfig,
	File:    provider.FolderTrustFile{DirEnv: "CLAUDE_CONFIG_DIR", Name: ".claude.json"},
	Path:    []string{"projects", provider.FolderTrustFolder, "hasTrustDialogAccepted"},
	Value:   true,
	GitRoot: true,
	Slashes: true,
	Doc:     "https://code.claude.com/docs/en/permissions",
	Fragile: "the CLI rewrites the whole file and may write back a stale copy (issue 97888, open: the flag back to false); " +
		"the file's name under CLAUDE_CONFIG_DIR is assumed; the key of a git worktree is the worktree's root (measured on 2.1.311); " +
		"on Windows the key is the folder it was started in with forward slashes, its links resolved and its case kept (measured on 2.1.346)",
}

// Options configure the Claude Code provider.
type Options struct {
	// Executable is the CLI; empty is DefaultExecutable. Tests point it at
	// fakeclaude.
	Executable string
	// Shell is the login shell; empty is the user's.
	Shell string
	// Home is where ~/.claude lives; empty is the user's home.
	Home string
	// Env is added to every CLI's environment.
	Env []string
	// Typing is how prompts and answers are typed; zero is DefaultTyping.
	Typing Typing
	// DialogPoll is how often the agent's terminal is looked at for the
	// CLI's own dialogs (dialogs.go); zero is DefaultDialogPoll.
	DialogPoll time.Duration
	// TranscriptPoll is how often a conversation's transcript is read for
	// what the CLI appended (TranscriptWatcher); zero is
	// DefaultTranscriptPoll.
	TranscriptPoll time.Duration
	// Models is the catalog Describe gives the models of; nil gives
	// FallbackModels.
	Models *ModelCatalog
	// Logger gets what the sessions log; nil is slog.Default().
	Logger *slog.Logger
}

// Provider is the Claude Code provider. Its hook server is shared by all
// its sessions and started with the first one.
type Provider struct {
	opts Options

	mu     sync.Mutex
	server *tuihooks.HookServer
	closed bool

	// prompts pairs the transcript lines of prompts with their clients'
	// message ids (promptids.go).
	prompts promptIDs
}

var (
	_ provider.Provider          = (*Provider)(nil)
	_ provider.HistoryReader     = (*Provider)(nil)
	_ provider.KnowledgeReloader = (*session)(nil)
	_ provider.Agent             = (*Provider)(nil)
)

// New returns the provider; nothing starts until the first Open.
func New(opts Options) *Provider {
	if opts.Home == "" {
		opts.Home, _ = os.UserHomeDir()
	}
	if opts.Typing == (Typing{}) {
		opts.Typing = DefaultTyping
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Provider{opts: opts}
}

// Kind implements provider.Provider.
func (p *Provider) Kind() koewire.AgentProvider { return koewire.AgentProviderClaudeCode }

// Capabilities implements provider.Provider. tool_deny is left out until
// the engine uses the PreToolUse extension point (tripwires).
func (p *Provider) Capabilities() []koewire.ProviderCapability {
	return []koewire.ProviderCapability{
		koewire.ProviderCapabilityPTYTerminal,
		koewire.ProviderCapabilityHooks,
		koewire.ProviderCapabilityCrossSessionMessaging,
		koewire.ProviderCapabilityBackgroundTurns,
		koewire.ProviderCapabilityAskUserQuestion,
		koewire.ProviderCapabilityResume,
		koewire.ProviderCapabilityAgentTerminal,
	}
}

// Describe implements provider.Agent. Claude Code is offered with a CLI
// of MinVersion or later, as it is now (checkCLI: the engine's catalogue
// describes it on each read, so nothing of this is kept from the engine's
// start); it applies the four permission modes, offers the models of its
// catalog and runs plan agents.
func (p *Provider) Describe(ctx context.Context) provider.AgentInfo {
	models := FallbackModels()
	if p.opts.Models != nil {
		models = p.opts.Models.Models()
	}
	info := provider.AgentInfo{
		Kind:            p.Kind(),
		Name:            Name,
		InstallURL:      InstallURL,
		FolderTrust:     FolderTrust,
		Available:       true,
		Capabilities:    p.Capabilities(),
		MCP:             true,
		PermissionModes: provider.AllPermissionModes(),
		// Its auto mode, a classifier, while the user saved no default.
		DefaultPermissionMode: provider.NewSessionMode(provider.AllPermissionModes()),
		AutoKind:              provider.AutoClassifier,
		ModelChoice:           true,
		Unattended:            true,
		InstructionFile:       "CLAUDE.md",
		// One plugin per scope (--plugin-dir), reloaded by /reload-skills.
		Skills: provider.SkillDelivery{Naming: provider.SkillsScoped, Reload: true, ReloadCommand: reloadSkillsCommand},
	}
	info.Models = AgentModels(models)
	info.Efforts = Efforts()
	v, err := p.checkCLI(ctx)
	info.Version = v.String()
	switch {
	case err == nil:
		return info
	case errors.Is(err, provider.ErrAgentNotInstalled):
		info.Unavailable = provider.AgentNotInstalled
	case errors.Is(err, errVersionTimeout):
		info.Unavailable = provider.AgentNoAnswer
	default:
		info.Unavailable = provider.AgentTooOld
	}
	info.Available = false
	var se *provider.StartError
	if errors.As(err, &se) {
		info.UnavailableText = se.Message
	}
	return info
}

// Efforts are the levels of the CLI's --effort option (low, medium,
// high, xhigh and max).
func Efforts() []provider.AgentEffort {
	return append(provider.StandardEfforts(),
		provider.AgentEffort{ID: "xhigh", Name: "Extra high"}, provider.AgentEffort{ID: "max", Name: "Max"})
}

// AgentModels are the catalogue's models of Claude Code (AgentInfo.Models)
// for the options of its model catalog.
func AgentModels(models []ModelOption) []provider.AgentModel {
	out := make([]provider.AgentModel, 0, len(models))
	for _, m := range models {
		out = append(out, provider.AgentModel{ID: m.Value, Name: m.DisplayName})
	}
	return out
}

// Server is the provider's hook server, started on first use.
func (p *Provider) Server() (*tuihooks.HookServer, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, errors.New("claudecode: provider closed")
	}
	if p.server == nil {
		s, err := tuihooks.StartHookServer()
		if err != nil {
			return nil, err
		}
		p.server = s
	}
	return p.server, nil
}

// Close implements provider.Provider.
func (p *Provider) Close() error {
	p.mu.Lock()
	s := p.server
	p.server, p.closed = nil, true
	p.mu.Unlock()
	if s != nil {
		return s.Close()
	}
	return nil
}

// Open implements provider.Provider: it checks the CLI (checkCLI: an old
// one, or one whose version cannot be read, starts no session), decides
// --resume or --session-id, and starts the core's session
// (tuihooks.Session.Start): it registers the session's hook route with
// the status line's side path, writes its --settings file with the hooks
// that version knows (SettingsJSON), and builds the command through
// Claude Code's profile (claudeProfile, launch). Nothing is written in the
// project.
func (p *Provider) Open(ctx context.Context, cfg provider.SessionConfig, host provider.Host) (provider.Session, error) {
	if cfg.StateDir == "" || cfg.SessionID == "" {
		return nil, errors.New("claudecode: session id and state directory are required")
	}
	version, err := p.checkCLI(ctx)
	if err != nil {
		return nil, err
	}
	server, err := p.Server()
	if err != nil {
		return nil, err
	}
	agentID := cfg.AgentSessionID
	if agentID == "" {
		agentID = ids.UUID()
	}
	transcript := ExistingTranscript(p.opts.Home, cfg.Cwd, agentID)
	resume, newID := LaunchIDs(agentID, transcript != "")

	s := newSession(cfg, p.opts)
	s.p = p
	s.Host = host
	// The hooks it gets depend on the version of the CLI about to run.
	s.version = version
	side := map[string]tuihooks.SideHandler{statusSide: statusHandler(s.onStatusLine, s.onStatusContext)}
	settings := func(url string) ([]byte, error) {
		return SettingsJSON(url, s.version, cfg.DisableCommitAttribution, cfg.Orchestrator, UserStatusLine(p.opts.Home, cfg.Cwd), deniedMCPServers(cfg))
	}
	err = s.Start(server, agentID, side, settings, tuihooks.LaunchInput{
		Resume:     resume,
		New:        newID,
		Executable: startedCLI(p.opts.Shell, p.opts.Executable),
		Shell:      p.opts.Shell,
		Env:        p.opts.Env,
	})
	if err != nil {
		return nil, err
	}
	// The project's servers Claude Code cannot take (the launch logged
	// them), one status line each, once.
	_, skipped := ownMCPServers(cfg, nil)
	provider.ReportSkippedMCPServers(Name, skipped, agentID, s.Queue.Emit)
	if transcript != "" {
		// A resumed conversation's transcript is watched from its end as it
		// is now, before the agent runs. Watched from its SessionStart hook
		// on, what the CLI wrote before that hook was handled (a prompt
		// typed at once, and its reply) would be behind the watch's start
		// and never read. The hook then names the same file.
		s.watchTranscript(transcript)
	}
	return s, nil
}

// History implements provider.HistoryReader: the conversation of the
// session's transcript, read without opening the session (no hook route,
// no --settings file).
func (p *Provider) History(_ context.Context, cfg provider.SessionConfig) ([]koewire.ChatItem, error) {
	if cfg.AgentSessionID == "" {
		return nil, nil
	}
	return p.transcriptHistory(cfg.SessionID, cfg.Cwd, cfg.AgentSessionID), nil
}

// transcriptHistory is the conversation of agentID's transcript as the
// chat of the engine's session sessionID (history.go).
func (p *Provider) transcriptHistory(sessionID, cwd, agentID string) []koewire.ChatItem {
	return LoadHistory(TranscriptPath(p.opts.Home, cwd, agentID), sessionID, cwd, provider.HistoryItemLimit, TailWindowBytes, p.prompts.get)
}

// nativeName is the CLI's --name for cfg: the session's native address
// (provider.NativeAddress), its name when it has none.
func nativeName(cfg provider.SessionConfig) string {
	if cfg.Address != "" {
		return cfg.Address
	}
	return cfg.Name
}
