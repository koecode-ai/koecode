// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/turngate"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Config configures a Manager.
type Config struct {
	// StateDir holds the registry, the process tracker and the providers'
	// per-session files.
	StateDir string
	// Providers are the agent providers, one per kind; the first is the
	// default for new sessions.
	Providers []provider.Provider
	// Host runs the sessions' terminals, owned by session/<id> in the
	// slots agent and shell. When nil the manager makes one with the
	// tracker in StateDir (host.OpenDir), which ends the groups a previous
	// run left, with Grace and Scrollback.
	Host *host.Host
	// Grace between SIGHUP/SIGTERM and SIGKILL when closing (term.DefaultGrace
	// when zero), for the host the manager makes.
	Grace time.Duration
	// Scrollback per terminal slot (term.DefaultScrollback when zero), for
	// the host the manager makes.
	Scrollback int
	// Cols and Rows are the agent PTY's size until a viewer drives it
	// (120×40 when zero).
	Cols, Rows uint16
	// UnwatchedGrace is how long an on-demand agent terminal (OpenCode's
	// TUI) goes on once nobody watches it, before it stops:
	// a viewer that comes back at once (a reconnection) finds it running.
	// DefaultUnwatchedGrace when zero.
	UnwatchedGrace time.Duration
	// ShellEnv is the environment of the shell slot (os.Environ when nil).
	ShellEnv []string
	// ProvenanceLifetime of an unaccepted prompt's record (provenance
	// default when zero).
	ProvenanceLifetime time.Duration
	// Now is the clock (time.Now when nil).
	Now func() time.Time
	// AfterFunc arms the timers of the manager's named deadlines (the end
	// of the typing window, RecentTyping); nil is time.AfterFunc. Tests
	// replace it and fire the deadline by hand.
	AfterFunc func(d time.Duration, f func()) Timer
	// OnError reports what does not stop a session but should be logged
	// (nil: dropped).
	OnError func(sessionID string, err error)
	// Log receives the engine's trace of turns and cancels (nil: dropped).
	Log *slog.Logger
	// OnHook receives every hook of a session's agent (the agent's
	// catalogue id, the hook's name and body), for logs; hooks do not go on
	// the bus (nil: dropped).
	OnHook func(sessionID, agent, name string, raw json.RawMessage, t time.Time)
	// OnAutoModeBlock receives each call the auto mode of a session's agent
	// blocked, when its tool item becomes denied, and again when a later
	// report of the same denial brings a new reason (nil: dropped). It is
	// called on the session's event loop, with no lock held.
	OnAutoModeBlock func(AutoModeBlock)
	// BootID names this run of the engine (welcome.boot_id) and goes in
	// chat cursors; a new UUID when empty.
	BootID string
	// ChatLimit is how many items each session's chat record holds
	// (DefaultChatLimit when zero).
	ChatLimit int
	// KnowledgeDirs gives the knowledge folders a session loads at launch
	// (provider.SessionConfig.KnowledgeDirs). projectID is the session's
	// project, "" for a session without one and for the orchestrator, which
	// loads only the global knowledge. Nil: the sessions load none, and
	// ReloadKnowledge does nothing.
	KnowledgeDirs func(projectID string) []string
	// KnowledgeIndex gives the knowledge entries a session's system prompt
	// lists at launch (KnowledgePrompt); projectID as in KnowledgeDirs. Nil:
	// the prompt says to list them with the knowledge tool.
	KnowledgeIndex func(projectID string) KnowledgeIndex
	// KoeCodeMCP is the `koecode` MCP server every session registers at
	// launch (provider.SessionConfig.KoeCodeMCP); nil for none.
	KoeCodeMCP *provider.MCPServer
	// KoeDir is the folder of a new Koe (EnsureKoe), absolute or under
	// "~/"; empty is ~/KoeCode/Koe (DefaultKoeFolder).
	KoeDir string
	// Home is the user's home for KoeDir; empty is os.UserHomeDir.
	Home string
	// KoeAgentSetting keeps Koe's agent next to «Pause Koe» (koeagent.go):
	// a new Koe starts on the saved agent, and the first agent of a new
	// Koe, or the one an existing Koe runs on, is saved. Nil: nothing is
	// kept and each new Koe picks its agent again.
	KoeAgentSetting KoeAgentSetting
	// KoeHandoffState is Koe's state kept outside the session manager (its
	// mode, the sessions it follows, its inbox, the plans it owns), read
	// for the handoff that opens Koe's conversation on a new agent
	// (koehandoff.go). Nil: the handoff tells only the previous
	// conversation.
	KoeHandoffState func(ctx context.Context, koeID string) KoeHandoffState
	// Agents is the agent catalogue: session.create's agent is looked up
	// in it before anything is saved (CreateRequest.Agent). Nil: a request
	// that names an agent is ErrNoProvider.
	Agents provider.AgentCatalog
	// DefaultAgent is the catalogue id of the agent of a new session that
	// names neither an agent nor a provider (agents.settings' session
	// agent): session.create and the MCP tool create_session. Koe does not
	// use it. Nil, empty, or an agent the catalogue (Agents) does not have
	// installed: the first provider.
	DefaultAgent func(ctx context.Context) string
	// RememberSession sees the agent after a user session is saved.
	RememberSession func(id string)
	// ProjectAgentChanged is called once a project has another agent or
	// another model of its own (Project.agent, Project.model), or none any
	// more, saved and published; was is the agent it had, "" for none. Nil:
	// nobody is told.
	ProjectAgentChanged func(projectID, was string)
	// LaunchDefaults are the default permission mode and model of an
	// agent (agents.settings), applied at each launch and resume of a
	// session without its own (Record.PermissionMode and Model empty). The
	// record keeps them empty, so a later change of the default applies.
	// Koe does not use them. Nil, or an empty value: the provider's own.
	LaunchDefaults func(info provider.AgentInfo) (koewire.PermissionMode, string)
	// LaunchEffort is the default effort of an agent (agents.settings),
	// applied at each launch and resume of a user session
	// (provider.SessionConfig.Effort). Nil, or "": the agent's own.
	LaunchEffort func(info provider.AgentInfo) string
	// Subscription receives what the sessions' agents report of their
	// subscription (the engine's meter), by the agent's catalogue id;
	// nil drops it.
	Subscription provider.SubscriptionSink
	// MCPServers are the MCP servers of a session of project projectID
	// ("" for none) in folder (mcpconfig.Resolver.ForSession), read at each
	// launch and resume of a session but Koe's
	// (provider.SessionConfig.MCPServers). Nil: none.
	MCPServers func(projectID, folder string) []provider.SessionMCPServer
	// FolderTrust grants a session's agent the user's trust in its folder
	// before the agent starts (foldertrust.Granter). Nil: none is granted.
	FolderTrust FolderTrust
	// DisableCommitAttribution tells whether every session, Koe too, gets
	// the «no AI attribution» rule (agents.settings' co-authorship off,
	// the default), read at each launch and resume. Nil: never.
	DisableCommitAttribution func() bool
	// EngineTag qualifies the sessions' native addresses
	// (provider.EngineTag, provider.NativeAddress): Claude Code's --name,
	// unique among the engines of the machine. "" leaves the names.
	EngineTag string
	// FormerEngineTags are tags the engine's sessions were launched with
	// before (provider.LegacyEngineTag): an address with one stands for
	// the same session as with EngineTag.
	FormerEngineTags []string
	// Gate is the engine's turn gate: every prompt typed and every message
	// delivered enters it, so a drain before an exit holds them
	// (turngate). Nil: nothing holds them.
	Gate *turngate.Gate
}

// Errors of the session API.
var (
	ErrNotRunning     = errors.New("session: not running")
	ErrRunning        = errors.New("session: already running")
	ErrNoProvider     = errors.New("session: unknown provider")
	ErrManagerClosed  = errors.New("session: manager closed")
	ErrNoPendingQuery = errors.New("session: nothing to answer")
	// ErrQuestionOpen is an allow for an open AskUserQuestion: its options
	// answer it (AnswerQuestion), never an allow.
	ErrQuestionOpen = errors.New("session: a question is open: answer it with one of its options")
	// ErrTerminalUnavailable is an agent terminal the session does not
	// have: its provider declares none (provider.TerminalNever, Codex), or
	// it needs one on demand but has no command for it.
	ErrTerminalUnavailable = errors.New("session: agent terminal not available")
)

// Manager is the engine's session API: it creates, resumes, closes,
// restarts and deletes sessions, sends prompts and answers, keeps the KoeWire
// Session of every session and publishes every change on its bus
// (session.upsert|patch|removed, project.upsert|removed, chat.upsert,
// engine.notice). It is safe for concurrent use.
type Manager struct {
	imageMu      sync.Mutex
	imageIndexes map[string]*imageIndex
	cfg          Config
	store        *Store
	// koeMarks are the marks of the messages delivered on Koe's behalf
	// (koemarks.go).
	koeMarks   *koeMarks
	recovered  string
	providers  map[koewire.AgentProvider]provider.Provider
	defaultPrv koewire.AgentProvider
	procs      *host.Host
	prov       *provenance.Registry
	host       *provenance.Host
	bus        bus
	tab        sessionTable
	chat       chats
	boot       string

	// typed follows what each origin types into a session's agent terminal
	// (TerminalInput), by session and origin.
	typedMu sync.Mutex
	typed   map[string]map[provenance.Origin]*typedLine
	// unsent holds the sessions with a line typed into their agent
	// terminal and not submitted (MayType).
	unsent map[string]bool
	// typing holds, per session, the timer of the typing window: present
	// from a key typed into its agent terminal until RecentTyping after
	// the last one (CanTakeInput's HoldTyping).
	typing map[string]Timer
	// inputs are the watchers of the input change signal (WatchInput).
	inputs fanout[string]
	// busy are the watchers of the busy change signal (WatchBusy).
	busy busyWatch
	// turns are the watchers of the turn-ended signal (WatchTurns).
	turns fanout[TurnEnded]
	// voiceActive reports a client's voice exchange with a session
	// (SetVoiceActive); nil: none.
	voiceActive atomic.Pointer[func(id string) bool]
	// joinedProject moves the tasks of a session that had no project to
	// its new one (OnJoinedProject).
	joinedProject atomic.Pointer[func(sessionID, projectID string, area *string) error]
	// koePaused reads Koe's pause (SetKoePaused); nil: never paused.
	koePaused atomic.Pointer[KoePaused]
	// addresses are the native addresses the sessions were launched with
	// (nativeaddress.go).
	addresses nativeAddresses

	// onDemand orders the start of a session's on-demand agent terminal
	// and its stop when nobody watches it, per session.
	onDemand keyedMutex
	// launchHandled, when set (tests), is called with the session's id once
	// an EvLaunchChanged has been acted on (launchChanged).
	launchHandled atomic.Pointer[func(id string)]
	// historyReads serialises, per session, the reads of a stopped
	// session's history that open it (one server at a time).
	historyReads keyedMutex

	// koeMu orders the creation of the orchestrator: there is one.
	koeMu sync.Mutex
	// createMu makes looking for the id of a new session or project, saving
	// it and publishing it one step, so a repeated creation finds the first
	// one already in the table.
	createMu sync.Mutex
	// sendMu guards sent: the message_ids session.send took (Deliver).
	sendMu sync.Mutex
	sent   map[string]*sendCall

	mu     sync.Mutex
	live   map[string]*liveSession
	waking map[string]*wakeCall
	// startFailed are the sessions whose last start failed, until the
	// next one begins: their input gate says HoldStartFailed.
	startFailed map[string]bool
	closed      bool

	// planMu guards planNeeds: the plans each session owns that need
	// something (SetPlanNeeds), by session id; in memory only.
	planMu    sync.Mutex
	planNeeds map[string]planNeed

	// life is the manager's lifetime, from NewManager to Shutdown, which
	// cancels it (endLife): the work a request starts but that outlives
	// it, such as Koe's handoff, ends with the engine.
	life    context.Context
	endLife context.CancelFunc
}

// NewManager opens the registry in cfg.StateDir and, unless a tracker is
// given, ends the process groups a previous run of the engine left.
func NewManager(cfg Config) (*Manager, error) {
	if cfg.StateDir == "" {
		return nil, errors.New("session: state directory required")
	}
	if len(cfg.Providers) == 0 {
		return nil, ErrNoProvider
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.Cols == 0 || cfg.Rows == 0 {
		cfg.Cols, cfg.Rows = 120, 40
	}
	if cfg.UnwatchedGrace <= 0 {
		cfg.UnwatchedGrace = DefaultUnwatchedGrace
	}
	if cfg.AfterFunc == nil {
		cfg.AfterFunc = func(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }
	}
	store, recovered, err := OpenStore(cfg.StateDir, cfg.Now)
	if err != nil {
		return nil, err
	}
	marks, err := openKoeMarks(cfg.StateDir)
	if err != nil {
		return nil, err
	}
	// At most one orchestrator, whatever the registry holds.
	if err := store.Update(func(reg *Registry) error {
		if !oneOrchestrator(reg) {
			return jsonfile.ErrUnchanged
		}
		return nil
	}); err != nil {
		return nil, err
	}
	procs := cfg.Host
	if procs == nil {
		hc := host.Config{Grace: cfg.Grace, Scrollback: cfg.Scrollback}
		if onError := cfg.OnError; onError != nil {
			hc.OnError = func(o host.Owner, err error) { onError(o.ID, err) }
		}
		if procs, err = host.OpenDir(cfg.StateDir, hc); err != nil {
			return nil, err
		}
	}
	m := &Manager{
		cfg:         cfg,
		store:       store,
		koeMarks:    marks,
		recovered:   recovered,
		providers:   map[koewire.AgentProvider]provider.Provider{},
		procs:       procs,
		prov:        provenance.New(cfg.ProvenanceLifetime),
		live:        map[string]*liveSession{},
		startFailed: map[string]bool{},
		planNeeds:   map[string]planNeed{},
		typed:       map[string]map[provenance.Origin]*typedLine{},
		unsent:      map[string]bool{},
		typing:      map[string]Timer{},
		chat:        chats{limit: cfg.ChatLimit},
		boot:        cfg.BootID,
	}
	m.life, m.endLife = context.WithCancel(context.Background())
	if m.boot == "" {
		m.boot = ids.UUID()
	}
	for i, p := range cfg.Providers {
		m.providers[p.Kind()] = p
		if i == 0 {
			m.defaultPrv = p.Kind()
		}
	}
	m.host = &provenance.Host{Registry: m.prov, Accepted: m.promptAccepted, Tools: m.nativeToolUse}
	if err := m.restoreMains(); err != nil {
		m.endLife()
		return nil, err
	}
	m.loadSessions()
	m.dropHeldInFlight()
	return m, nil
}

// Store is the persistent registry.
func (m *Manager) Store() *Store { return m.store }

// Recovered is the path a corrupt registry was moved to at start, if any.
func (m *Manager) Recovered() string { return m.recovered }

// Provenance is the prompt provenance registry.
func (m *Manager) Provenance() *provenance.Registry { return m.prov }

// ProvenanceHost is the host the agents' hooks ask (provenance.Host), where
// Koe's sends set their question hook.
func (m *Manager) ProvenanceHost() *provenance.Host { return m.host }

// PermissionMode is the mode the session is launched with (empty: the
// default); false for an unknown session.
func (m *Manager) PermissionMode(id string) (koewire.PermissionMode, bool) {
	rec, ok := m.store.Session(ids.Norm(id))
	if !ok {
		return "", false
	}
	return rec.PermissionMode, true
}

// Host is the process host the sessions' terminals run in.
func (m *Manager) Host() *host.Host { return m.procs }

// Subscribe returns a subscription to the events published from now on.
func (m *Manager) Subscribe(opts SubscribeOptions) *Subscription { return m.bus.subscribe(opts) }

// HasProvider reports whether the manager runs sessions of kind.
func (m *Manager) HasProvider(kind koewire.AgentProvider) bool {
	_, ok := m.providers[kind]
	return ok
}

// realPaths tells whether the session's provider goes by its folders'
// real paths (provider.RealPaths).
func (m *Manager) realPaths(rec Record) bool {
	p, err := m.providerOf(rec)
	if err != nil {
		return false
	}
	rp, ok := p.(provider.RealPaths)
	return ok && rp.RealPaths()
}

// kindOf is the provider kind the session runs with.
func (m *Manager) kindOf(rec Record) koewire.AgentProvider {
	if rec.Session.Provider != nil {
		return *rec.Session.Provider
	}
	return m.defaultPrv
}

func (m *Manager) providerOf(rec Record) (provider.Provider, error) {
	p, ok := m.providers[m.kindOf(rec)]
	if !ok {
		return nil, ErrNoProvider
	}
	return p, nil
}

// agentID is the catalogue id of the session's agent: an ACP session
// keeps it, a native agent's id is its kind.
func (m *Manager) agentID(rec Record) string {
	if rec.Session.Agent != nil && *rec.Session.Agent != "" {
		return *rec.Session.Agent
	}
	return string(m.kindOf(rec))
}

// launchDefaults fills the mode and the model a user session without its
// own takes from the settings of its agent (Config.LaunchDefaults), and
// the effort (Config.LaunchEffort); agent is nil for one the catalogue
// does not have. Koe keeps its rules.
func (m *Manager) launchDefaults(rec Record, agent *provider.AgentInfo, cfg *provider.SessionConfig) {
	if rec.Session.IsOrchestrator || agent == nil {
		return
	}
	if m.cfg.LaunchEffort != nil {
		cfg.Effort = m.cfg.LaunchEffort(*agent)
	}
	if m.cfg.LaunchDefaults == nil || (cfg.PermissionMode != "" && cfg.Model != "") {
		return
	}
	mode, model := m.cfg.LaunchDefaults(*agent)
	if cfg.PermissionMode == "" {
		cfg.PermissionMode = mode
	}
	if cfg.Model == "" {
		cfg.Model = model
	}
}

func (m *Manager) sessionConfig(ctx context.Context, rec Record, initial string) provider.SessionConfig {
	// A provider whose agent goes by real paths gets the folder's
	// (provider.RealPaths); the others keep the folder as given.
	real := m.realPaths(rec)
	cwd := rec.Session.FullPath
	if real {
		cwd = RealPath(cwd)
	}
	cfg := provider.SessionConfig{
		SessionID:      ids.Norm(rec.ID()),
		Name:           rec.Session.Name,
		Cwd:            cwd,
		AgentSessionID: rec.AgentSessionID,
		SystemPrompt:   rec.SystemPrompt,
		PermissionMode: rec.PermissionMode,
		Model:          rec.Model,
		InitialPrompt:  initial,
		KnowledgeDirs:  m.knowledgeDirs(rec),
		KoeCodeMCP:     m.cfg.KoeCodeMCP,
		StateDir:       m.cfg.StateDir,
	}
	// The session's agent as the catalogue has it now, read once for all
	// the launch takes from it: nil without a catalogue or for an agent
	// not in it.
	var agent *provider.AgentInfo
	if info, ok := provider.LookupAgent(ctx, m.cfg.Agents, m.agentID(rec)); ok {
		agent = &info
	}
	cfg.PromptBlocks, cfg.InjectedMemory = m.promptBlocks(rec, agent, real, cwd)
	cfg.CurrentPromptBlocks = func() []string {
		now := rec
		if saved, ok := m.store.Session(rec.ID()); ok {
			now = saved
		}
		blocks, _ := m.promptBlocks(now, agent, real, cwd)
		return blocks
	}

	if rec.Session.Agent != nil {
		cfg.Agent = *rec.Session.Agent
	}
	if rec.Session.IsOrchestrator {
		cfg.Orchestrator = true
		// Always its agent's auto mode, whatever the record says.
		cfg.PermissionMode = KoePermissionMode
		cfg.KoeCodeMCP = koeMCP(m.cfg.KoeCodeMCP)
	} else if m.cfg.MCPServers != nil {
		cfg.MCPServers = m.sessionServers(rec)
	}
	if m.engineQuestions(rec) {
		cfg.KoeCodeMCP = cfg.KoeCodeMCP.WithEnv(catalog.AskUserEnv, "1")
	}
	if m.cfg.DisableCommitAttribution != nil {
		cfg.DisableCommitAttribution = m.cfg.DisableCommitAttribution()
	}
	m.launchDefaults(rec, agent, &cfg)
	return cfg
}

// knowledgeProject is the project whose knowledge the session loads: its
// own, unless it is the orchestrator; "" when only the global one.
func knowledgeProject(rec Record) string {
	if rec.Session.IsOrchestrator || rec.Session.ProjectID == nil {
		return ""
	}
	return ids.Norm(*rec.Session.ProjectID)
}

func (m *Manager) knowledgeDirs(rec Record) []string {
	if m.cfg.KnowledgeDirs == nil {
		return nil
	}
	return m.cfg.KnowledgeDirs(knowledgeProject(rec))
}

// reportError hands err to Config.OnError.
func (m *Manager) reportError(sessionID string, err error) {
	if m.cfg.OnError != nil {
		m.cfg.OnError(sessionID, err)
	}
}

// Publish puts ev on the bus (Publisher): the domain stores publish their
// events next to the sessions'.
func (m *Manager) Publish(ev Event) {
	if ev.Time.IsZero() {
		ev.Time = m.cfg.Now()
	}
	m.bus.publish(ev)
}

// publishError tells the clients a session's call failed (engine.notice).
func (m *Manager) publishError(sessionID string, err error) {
	sid := ids.Norm(sessionID)
	m.bus.publish(Event{Topic: Topic{Kind: TopicEngine, SessionID: sid}, Time: m.cfg.Now(), Frame: &koewire.EngineNotice{
		Level: koewire.EngineNoticeLevelError, Message: texts.SessionActionFailed(err.Error()), SessionID: &sid,
	}})
}

// NewSessionID is a new session id: a random UUID in lower case (KoeWire).
func NewSessionID() string { return ids.UUID() }

// FolderTrust grants an agent the user's trust in a folder, as the agent
// declares it (provider.FolderTrust): it writes the agent's config and
// gives the launch options. koe: the folder is Koe's, which the engine
// trusts itself outside a git repository.
type FolderTrust interface {
	Grant(agent provider.AgentInfo, folder string, koe bool) ([]string, error)
}

// grantFolderTrust grants the agent of rec the user's trust in cfg's
// folder, before the agent starts: an agent not in the catalogue gets none.
func (m *Manager) grantFolderTrust(ctx context.Context, rec Record, cfg *provider.SessionConfig) {
	if m.cfg.FolderTrust == nil {
		return
	}
	agent, ok := provider.LookupAgent(ctx, m.cfg.Agents, m.agentID(rec))
	if !ok {
		return
	}
	folder, koe := cfg.Cwd, rec.Session.IsOrchestrator
	if agent.FolderTrust.TerminalOnly {
		cfg.GrantTerminalTrust = func(configDir string) error {
			// Use precisely the directory checked by the terminal provider.
			resolved := agent
			resolved.FolderTrust.File.Dir = configDir
			_, err := m.cfg.FolderTrust.Grant(resolved, folder, koe)
			return err
		}
		return
	}
	cfg.FolderTrustArgs, _ = m.cfg.FolderTrust.Grant(agent, folder, koe)
}
