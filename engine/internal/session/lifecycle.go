// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// CreateRequest describes a new session.
type CreateRequest struct {
	// ID is the new session's, when its client made it; empty is a new one.
	// A session of the project that already has it is the one Create
	// returns: the call was repeated.
	ID        string
	Name      string
	Cwd       string
	ProjectID string
	// Provider is the agent; empty, with no Agent either, is the project's
	// agent, else the manager's default (defaultAgent).
	Provider koewire.AgentProvider
	// Agent is the id of the session's agent in the catalogue
	// (Config.Agents): its kind is the provider, and an ACP session keeps
	// it (Session.agent). An unknown agent, or one whose kind is not
	// Provider, is a *provider.AgentError (ErrAgentUnknown,
	// ErrAgentProviderMismatch); one not installed wraps
	// provider.ErrAgentNotInstalled. Nothing is saved then.
	Agent          string
	PermissionMode koewire.PermissionMode
	// SystemPrompt replaces the default system prompt when not empty.
	SystemPrompt string
	// InitialPrompt, when not empty, is the first prompt; it goes on the
	// agent's command line when the provider allows it.
	InitialPrompt string
	// Origin of the initial prompt (provenance).
	Origin provenance.Origin
	// ResumeAgentSessionID continues this agent session (Claude Code's
	// --resume) instead of starting a new conversation.
	ResumeAgentSessionID string
	// Model is the agent's model (session.create.model); empty is the
	// project's when the session runs the project's agent
	// (projectDefault.modelFor), else the provider's own choice. Saved so a
	// resumed session keeps it.
	Model string
	// NoStart only saves the session.
	NoStart bool
	// Orchestrator makes the session Koe (role orchestrator), outside any
	// project: ErrOrchestratorExists when the engine has one (EnsureKoe is
	// the way to get it). Koe runs in KoePermissionMode: PermissionMode
	// may be empty or that one, any other is ErrKoePermissionMode.
	Orchestrator bool
}

// Create saves a new session and starts its agent.
func (m *Manager) Create(ctx context.Context, req CreateRequest) (Record, error) {
	def := m.projectDefaultFor(req)
	kind, agent, err := m.createAgent(ctx, req, def, m.cfg.Log)
	if err != nil {
		return Record{}, err
	}
	req.Model = def.modelFor(req.Model, kind, agent)
	if req.Orchestrator {
		m.koeMu.Lock()
		defer m.koeMu.Unlock()
		if _, ok := m.Orchestrator(); ok {
			return Record{}, ErrOrchestratorExists
		}
	}
	rec, err := m.newRecord(req, kind, agent)
	if err != nil {
		return Record{}, err
	}
	id := rec.ID()
	m.createMu.Lock()
	if have, ok := m.store.Session(id); ok {
		m.createMu.Unlock()
		if !sameProject(have, rec) {
			return Record{}, ids.ErrTaken
		}
		return have, nil
	}
	if err := m.store.PutSession(rec); err != nil {
		m.createMu.Unlock()
		return Record{}, err
	}
	m.rememberSession(rec, def)
	rec, _ = m.store.Session(id)
	m.upsertSession(recordSession(rec, m.planNeedsOf(rec.ID())))
	m.createMu.Unlock()
	if err := m.firstFolder(req.ProjectID, rec.Session.FullPath); err != nil {
		return rec, err
	}
	if req.NoStart {
		return rec, nil
	}
	if err := m.start(ctx, rec, rec.AgentSessionID != "", req.InitialPrompt, req.Origin); err != nil {
		return rec, err
	}
	rec, _ = m.store.Session(id)
	return rec, nil
}

// newRecord is the record of a new session of req that runs the agent of
// kind (agent its kept catalogue id, createAgent), with a new id, not
// saved: its name, folder and permission mode checked.
func (m *Manager) newRecord(req CreateRequest, kind koewire.AgentProvider, agent string) (Record, error) {
	if req.Cwd == "" {
		return Record{}, errors.New("session: cwd required")
	}
	cwd, err := filepath.Abs(req.Cwd)
	if err != nil {
		return Record{}, err
	}
	p, ok := m.providers[kind]
	if !ok {
		return Record{}, ErrNoProvider
	}
	id := ids.Norm(req.ID)
	if id == "" {
		id = NewSessionID()
	}
	req.ProjectID = ids.Norm(req.ProjectID)
	if req.Orchestrator {
		if req.PermissionMode != "" && req.PermissionMode != KoePermissionMode {
			return Record{}, ErrKoePermissionMode
		}
		req.PermissionMode = KoePermissionMode
		req.ProjectID = ""
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = folderName(filepath.Base(cwd))
	} else if err := CheckName(name, req.Orchestrator); err != nil {
		return Record{}, err
	}
	rec := Record{
		Session: koewire.Session{
			ID:                   id,
			Name:                 name,
			Kind:                 koewire.SessionKindAgent,
			Path:                 filepath.Base(cwd),
			FullPath:             cwd,
			ProjectID:            koewire.OptString(req.ProjectID),
			Provider:             &kind,
			ProviderCapabilities: slices.Clone(p.Capabilities()),
			IsOrchestrator:       req.Orchestrator,
			Agent:                koewire.OptString(agent),
		},
		AgentSessionID: req.ResumeAgentSessionID,
		PermissionMode: req.PermissionMode,
		SystemPrompt:   req.SystemPrompt,
		Model:          strings.TrimSpace(req.Model),
	}
	rec.Session.PermissionMode, rec.Session.PermissionModeSaved = sessionMode(req.PermissionMode, req.PermissionMode)
	return rec, nil
}

// sameProject tells whether a and b are sessions of one project, neither of
// them Koe.
func sameProject(a, b Record) bool {
	pa, pb := a.Session.ProjectID, b.Session.ProjectID
	return pa != nil && pb != nil && *pa == *pb && !a.Session.IsOrchestrator && !b.Session.IsOrchestrator
}

func (m *Manager) rememberSession(rec Record, def projectDefault) {
	if !rec.Session.IsOrchestrator && m.cfg.RememberSession != nil && m.agentID(rec) != def.agent {
		m.cfg.RememberSession(m.agentID(rec))
	}
}

// defaultAgent is the kind and the kept id of a new session that names
// neither an agent nor a provider: the project's agent (project, "" for
// none), then the settings' session agent (Config.DefaultAgent), the first
// of them that is installed and whose kind the engine runs, else the first
// provider (firstProvider); log hears of each one passed over. Koe keeps the
// first provider (EnsureKoe picks Claude Code itself).
func (m *Manager) defaultAgent(ctx context.Context, req CreateRequest, project string, log *slog.Logger) (koewire.AgentProvider, string, error) {
	if req.Orchestrator || m.cfg.Agents == nil {
		return m.firstProvider(ctx, "")
	}
	runs := func(id string) (provider.AgentInfo, bool) {
		info, ok := provider.LookupAgent(ctx, m.cfg.Agents, id)
		_, runs := m.providers[info.Kind]
		return info, ok && info.Available && runs
	}
	if project != "" {
		if info, ok := runs(project); ok {
			return keptAgent(info, project)
		}
		log.Info("session.create: the project's agent cannot run; the default session agent starts", "agent", project)
	}
	if m.cfg.DefaultAgent == nil {
		return m.firstProvider(ctx, "")
	}
	id := m.cfg.DefaultAgent(ctx)
	if id == "" {
		return m.firstProvider(ctx, "")
	}
	info, ok := runs(id)
	if !ok {
		log.Info("session.create: the default session agent cannot run; the first provider starts", "agent", id)
		return m.firstProvider(ctx, id)
	}
	return keptAgent(info, id)
}

// savedDefaultAgent is the agent of a project's main session that names
// none when no agent can run now (notInstalled, defaultAgent's error), so
// the project is made all the same (NewProject): the default agent of
// sessions that the settings name, else the engine's first provider when
// it is a native one, else the catalogue's default agent, whichever the
// engine runs the kind of, installed or not. Starting the session then
// says what is missing, as for any session whose agent is not installed
// (start). notInstalled when the engine runs none of them.
func (m *Manager) savedDefaultAgent(ctx context.Context, notInstalled error) (koewire.AgentProvider, string, error) {
	kept := func(id string) (koewire.AgentProvider, string, bool) {
		info, ok := provider.LookupAgent(ctx, m.cfg.Agents, id)
		if _, runs := m.providers[info.Kind]; !ok || !runs {
			return "", "", false
		}
		kind, agent, _ := keptAgent(info, id)
		return kind, agent, true
	}
	if m.cfg.DefaultAgent != nil {
		if id := m.cfg.DefaultAgent(ctx); id != "" {
			if kind, agent, ok := kept(id); ok {
				return kind, agent, nil
			}
		}
	}
	if _, runs := m.providers[m.defaultPrv]; runs && m.defaultPrv != koewire.AgentProviderAcp {
		return m.defaultPrv, "", nil
	}
	if kind, agent, ok := kept(provider.DefaultAgent); ok {
		return kind, agent, nil
	}
	return "", "", notInstalled
}

// firstProvider is the kind of a new session that runs no agent of the
// catalogue: the engine's first provider, a native agent (Claude Code,
// which the engine always runs), while the catalogue says that agent can
// run now. When it cannot (no CLI the engine runs), or the engine has only
// the ACP provider, whose sessions run an agent of the catalogue
// (createAgent), no session can start and none is saved: the error is that
// of the agent the session was to run, as when session.create names it.
// That is the default agent of sessions, id, when the catalogue has it and
// it cannot run, else the first provider's (Claude Code,
// provider.DefaultAgent, for the ACP provider).
func (m *Manager) firstProvider(ctx context.Context, id string) (koewire.AgentProvider, string, error) {
	native := m.defaultPrv != koewire.AgentProviderAcp
	agent := provider.DefaultAgent
	if native {
		agent = string(m.defaultPrv)
	}
	first, known := provider.LookupAgent(ctx, m.cfg.Agents, agent)
	if native && (!known || first.Available) {
		return m.defaultPrv, "", nil
	}
	if id != "" && id != agent {
		if info, ok := provider.LookupAgent(ctx, m.cfg.Agents, id); ok && !info.Available {
			return "", "", provider.AgentNotInstalledError(info)
		}
	}
	if known && !first.Available {
		return "", "", provider.AgentNotInstalledError(first)
	}
	return "", "", provider.AgentUnknownError("")
}

// createAgent is the kind of a new session and the catalogue id it keeps
// (only an ACP session keeps one), from its provider and its agent, or from
// its project's default when it names neither (defaultAgent).
func (m *Manager) createAgent(ctx context.Context, req CreateRequest, def projectDefault, log *slog.Logger) (koewire.AgentProvider, string, error) {
	id := strings.TrimSpace(req.Agent)
	if id == "" {
		if req.Provider == "" {
			return m.defaultAgent(ctx, req, def.agent, log)
		}
		if req.Provider == koewire.AgentProviderAcp {
			// An ACP session runs an agent of the catalogue.
			return "", "", provider.AgentUnknownError("")
		}
		return req.Provider, "", nil
	}
	if m.cfg.Agents == nil {
		return "", "", ErrNoProvider
	}
	info, ok := provider.LookupAgent(ctx, m.cfg.Agents, id)
	if !ok {
		return "", "", provider.AgentUnknownError(id)
	}
	if req.Provider != "" && req.Provider != info.Kind {
		return "", "", provider.AgentProviderMismatchError(id, req.Provider)
	}
	if !info.Available {
		return "", "", provider.AgentNotInstalledError(info)
	}
	return keptAgent(info, id)
}

// keptAgent is the kind of a new session that runs info, the agent with
// catalogue id id, and the id it keeps: only an ACP session keeps one.
func keptAgent(info provider.AgentInfo, id string) (koewire.AgentProvider, string, error) {
	if info.Kind != koewire.AgentProviderAcp {
		return info.Kind, "", nil
	}
	return info.Kind, id, nil
}

// Resume starts the agent of a saved session, continuing its conversation
// (--resume) when it has one, and publishes its history.
func (m *Manager) Resume(ctx context.Context, id string) error {
	id = ids.Norm(id)
	if call := m.wake(id); call != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-call.done:
			return call.err
		}
	}
	return m.resume(ctx, id)
}

func (m *Manager) resume(ctx context.Context, id string) error {
	rec, ok := m.store.Session(id)
	if !ok {
		return ErrNotFound
	}
	return m.start(ctx, rec, true, "", provenance.Origin{})
}

// Clear is session.clear: the agent clears its context
// (provider.ClearCommand: Claude Code types /clear, Codex and OpenCode
// start a new conversation on the same server) and the chat says so
// (context_cleared). The agent goes on in the same process; the new
// conversation's id comes with its EvStarted. A saved session that is not
// running is started first, continuing its conversation, and cleared once
// its agent takes input, as Deliver does with a prompt.
func (m *Manager) Clear(ctx context.Context, id string) error {
	id = ids.Norm(id)
	clear := func(ctx context.Context) error { return m.clear(ctx, id) }
	return m.startThen(ctx, id, clear, clear, nil)
}

// clear sends provider.ClearCommand to the running session's agent. It is
// no prompt: no turn opens and no user item shows, only the status item.
// Sent while idle, the session restarts in place from just before it goes
// (ClearSent): nothing else is sent it until the new conversation starts,
// so a clear's handoff reaches the new conversation and not a CLI still
// clearing. Sent mid-turn (session.clear from a client), the agent runs it
// after the turn: the session records it, and the turn's end restarts the
// session in place instead of making it idle, so nothing is typed into a
// CLI about to clear either (Context.ClearQueued).
func (m *Manager) clear(ctx context.Context, id string) error {
	l, err := m.running(ctx, id)
	if err != nil {
		return err
	}
	held := l.applyAccepted(ClearSent(), nil)
	state, _ := l.snapshot()
	p := provider.Prompt{Text: provider.ClearCommand, ClearContext: true, DiscardDraft: held && state == StateRestarting}
	if err := l.ps.SendPrompt(ctx, p); err != nil {
		if held {
			l.applyAccepted(ClearNotSent(), nil)
		}
		m.publishError(id, err)
		return err
	}
	m.cfg.Log.Info("session.clear", "session", id)
	m.resetUsage(id)
	l.apply(Input{}, nil, l.status(koewire.ChatStatusCodeContextCleared, "", m.cfg.Now()))
	return nil
}

// Close stops a session's agent and terminals (SIGHUP and SIGTERM to each
// process group, SIGKILL after the grace period). The session stays saved. When
// ctx ends first it returns ctx's error; the stop goes on in the
// background.
func (m *Manager) Close(ctx context.Context, id string) error {
	id = ids.Norm(id)
	m.mu.Lock()
	l := m.live[id]
	if l == nil && m.IsOpen(id) {
		if call := m.waking[id]; call != nil {
			call.cancel()
		}
		m.mu.Unlock()
		m.setOpen(id, false)
		m.clearBlock(id, anyBlock)
		return nil
	}
	m.mu.Unlock()
	if l == nil {
		// A stopped session that keeps a block (its agent ended by
		// itself): closing it is the user seeing that, and the block
		// leaves.
		if m.clearBlock(id, anyBlock) {
			return nil
		}
		return ErrNotRunning
	}
	// The user stops it: a block of a turn leaves (block.go).
	m.clearBlock(id, anyBlock)
	return stopWithin(ctx, l)
}

// stopWithin stops l, returning ctx's error if ctx ends before it is done.
func stopWithin(ctx context.Context, l *liveSession) error {
	errc := make(chan error, 1)
	go func() { errc <- l.stop() }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Delete closes a session if it runs and removes it from the registry;
// ErrOrchestratorDelete for Koe, which is left as it is.
// When ctx ends before the session stopped it returns ctx's error and the
// session stays saved.
func (m *Manager) Delete(ctx context.Context, id string) error {
	id = ids.Norm(id)
	if m.IsOrchestrator(id) {
		return ErrOrchestratorDelete
	}
	snapshot := m.store.Snapshot()
	if snapshot.isMain(id) {
		return ErrMainSession
	}
	if err := m.Close(ctx, id); err != nil && !errors.Is(err, ErrNotRunning) {
		return err
	}
	// No start may enter the session while its record goes (a Deliver or a
	// Resume since the close): the check and the delete hold the live
	// table's lock, which start takes to enter a session and to see that
	// its record is still saved (as ReplaceProject).
	m.mu.Lock()
	if m.live[id] != nil {
		m.mu.Unlock()
		return ErrRunning
	}
	err := m.store.DeleteSession(id)
	if err == nil {
		delete(m.startFailed, id)
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}
	m.forgetSession(id)
	if err := m.koeMarks.forget(id); err != nil {
		m.cfg.Log.Warn("koe delivery marks not deleted", "session", id, "err", err)
	}
	m.forgetPlanNeeds(id)
	m.removeSession(id)
	return nil
}

// Running lists the ids of the running sessions.
func (m *Manager) Running() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.live))
	for id := range m.live {
		ids = append(ids, id)
	}
	return ids
}

// Wait returns when the session is no longer running.
func (m *Manager) Wait(ctx context.Context, id string) error {
	m.mu.Lock()
	l := m.live[ids.Norm(id)]
	m.mu.Unlock()
	if l == nil {
		return nil
	}
	select {
	case <-l.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// StopTimeoutError is Shutdown's error when its context ended before every
// session stopped; those sessions go on stopping in the background.
type StopTimeoutError struct {
	// Sessions are the ids of the sessions that had not stopped.
	Sessions []string
	// Err is the context's error.
	Err error
}

func (e *StopTimeoutError) Error() string {
	return fmt.Sprintf("session: %d session(s) did not stop (%s): %v", len(e.Sessions), strings.Join(e.Sessions, ", "), e.Err)
}

func (e *StopTimeoutError) Unwrap() error { return e.Err }

// Shutdown closes every running session and the providers. The manager
// accepts nothing after it. When ctx ends before every session stopped it
// returns a *StopTimeoutError naming them (their stops go on in the
// background).
func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	m.endLife()
	lives := make([]*liveSession, 0, len(m.live))
	for _, l := range m.live {
		lives = append(lives, l)
	}
	m.mu.Unlock()
	var errs []error
	if pending := stopAll(ctx, lives); len(pending) > 0 {
		errs = append(errs, &StopTimeoutError{Sessions: pending, Err: ctx.Err()})
	} else {
		m.awaitOnDemandStop(ctx)
	}
	for _, p := range m.providers {
		errs = append(errs, p.Close())
	}
	m.syncRoutes()
	return errors.Join(errs...)
}

// awaitOnDemandStop waits (until ctx ends) for an on-demand agent terminal
// being stopped as unwatched: Host.Close takes it out of its owner before
// its process is gone, so the owner's close does not wait for it, and its
// process group would still be leaving the tracker (a write in StateDir)
// after Shutdown returned.
func (m *Manager) awaitOnDemandStop(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		m.onDemand.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// stopAll stops lives in parallel and returns, sorted, the ids of those
// that had not stopped when ctx ended.
func stopAll(ctx context.Context, lives []*liveSession) []string {
	var wg sync.WaitGroup
	for _, l := range lives {
		wg.Add(1)
		go func(l *liveSession) {
			defer wg.Done()
			_ = l.stop()
		}(l)
	}
	all := make(chan struct{})
	go func() {
		wg.Wait()
		close(all)
	}()
	select {
	case <-all:
		return nil
	case <-ctx.Done():
	}
	var pending []string
	for _, l := range lives {
		select {
		case <-l.done:
		default:
			pending = append(pending, l.id)
		}
	}
	sort.Strings(pending)
	return pending
}

// running returns the running session id once its start has finished.
func (m *Manager) running(ctx context.Context, id string) (*liveSession, error) {
	id = ids.Norm(id)
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l == nil {
		if _, ok := m.store.Session(id); !ok {
			return nil, ErrNotFound
		}
		return nil, ErrNotRunning
	}
	if err := l.waitReady(ctx); err != nil {
		return nil, err
	}
	return l, nil
}

// start opens the provider session, starts the agent's PTY and the event
// pump.
func (m *Manager) start(ctx context.Context, rec Record, resume bool, initial string, origin provenance.Origin) error {
	id := ids.Norm(rec.ID())
	if err := m.koeStartError(ctx, rec); err != nil {
		// Koe's agent is no longer available: Koe stays on it, and says why.
		m.publishError(id, err)
		return err
	}
	p, err := m.providerOf(rec)
	if err != nil {
		return err
	}
	// A filesystem call can outlive shutdown. Keep the read phase separate
	// from ownership so cancellation leaves no live session waiting for ready.
	type preparation struct {
		path string
		cfg  provider.SessionConfig
	}
	prepared := make(chan preparation, 1)
	go func() {
		path := RealPath(rec.Session.FullPath)
		if ctx.Err() == nil && m.life.Err() == nil {
			prepared <- preparation{path, m.sessionConfig(ctx, rec, initial)}
		}
	}()
	var launchData preparation
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-m.life.Done():
		return ErrManagerClosed
	case launchData = <-prepared:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	realCwd := launchData.path
	m.mu.Lock()
	if err := ctx.Err(); err != nil {
		m.mu.Unlock()
		return err
	}
	if m.closed {
		m.mu.Unlock()
		return ErrManagerClosed
	}
	if m.live[id] != nil {
		m.mu.Unlock()
		return ErrRunning
	}
	if _, ok := m.store.Session(id); !ok {
		m.mu.Unlock()
		return ErrNotFound // deleted since rec was read
	}
	l := &liveSession{m: m, id: id, agent: m.agentID(rec), orchestrator: rec.Session.IsOrchestrator, cwd: rec.Session.FullPath, realCwd: realCwd, knowledge: knowledgeProject(rec), fsm: NewMachine(), ready: make(chan struct{}),
		done: make(chan struct{}), stopped: make(chan struct{}), pumpEnded: make(chan struct{})}
	m.live[id] = l
	delete(m.startFailed, id)
	// It starts again: the block of the agent that ended leaves, in the
	// start's own projection (block.go).
	m.dropBlock(id, endedBlock)
	m.mu.Unlock()

	fail := func(err error) error {
		m.mu.Lock()
		delete(m.live, id)
		m.startFailed[id] = true
		closing := m.closed
		m.mu.Unlock()
		if !closing {
			// An agent that did not start blocks the session, in the
			// projection below.
			var cause provider.ExternalCause
			if errors.Is(err, provider.ErrAgentNotSignedIn) {
				cause = provider.ExternalCredentials
			}
			if perr := m.putBlock(id, exitedBlock(cause)); perr != nil {
				m.cfg.Log.Warn("failed start: block not saved", "session", id, "err", perr)
			}
		}
		// An agent that did not start says why in the chat too.
		var items []koewire.ChatItem
		var se *provider.StartError
		if errors.As(err, &se) {
			it := l.item("", koewire.ChatItemKindError, m.cfg.Now())
			it.Error = &koewire.ChatError{Message: se.Message}
			items = append(items, it)
		}
		l.apply(SessionFailed(err.Error()), nil, items...)
		m.publishError(id, err)
		l.startErr = err
		close(l.ready)
		close(l.done)
		m.inputChanged(id)
		return err
	}

	l.apply(StartSession(), nil)
	// The initial prompt's record: a provider that sends it through its
	// protocol finds it by its id (SessionConfig.InitialPromptID), Claude
	// Code's prompt hook by its text.
	var initialID string
	if initial != "" {
		initialID = m.prov.Record(id, initial, provenance.Entry{Origin: origin}).ID
	}
	// The session's owner is open in the host before the provider session,
	// so whatever the provider starts through its Spawner is the session's.
	owner := host.SessionOwner(id)
	if err := m.procs.Open(owner); err != nil {
		return fail(err)
	}
	cfg := launchData.cfg
	cfg.Address = m.launchAddress(rec)
	l.userMCP = userMCPDigest(m.kindOf(rec), cfg.MCPServers)
	m.grantFolderTrust(ctx, rec, &cfg)
	cfg.InitialPromptID = initialID
	cfg.Spawner = m.procs.For(owner)
	ps, launch, err := m.openAgent(ctx, p, cfg, owner, rec.Session.FullPath)
	if err != nil {
		_ = m.procs.CloseOwner(context.Background(), owner)
		return fail(err)
	}
	l.ps = ps
	l.hosted = true
	// Only the fields start owns are written: the record read before
	// p.Open may be stale (a rename or a move made meanwhile).
	// The capabilities are the provider's now (a session saved by an
	// older engine gains what its agent learnt since), or, when they are
	// known only now (an ACP agent's, from its answer to initialize), the
	// session's.
	agentID := ps.AgentSessionID()
	caps := p.Capabilities()
	if oc, ok := ps.(provider.OpenedCapabilities); ok {
		caps = oc.OpenedCapabilities()
	}
	caps = WithAgentTerminal(caps, launch.Terminal)
	caps = WithModeSwitch(caps, ps)
	mode, saved := sessionMode(cfg.PermissionMode, rec.PermissionMode)
	if _, err := m.UpdateSaved(id, func(r *Record) bool {
		sameCaps := slices.Equal(r.Session.ProviderCapabilities, caps) && r.Session.ProviderCapabilities != nil
		sameMode := reflect.DeepEqual(r.Session.PermissionMode, mode) && reflect.DeepEqual(r.Session.PermissionModeSaved, saved)
		if r.AgentSessionID == agentID && r.Open && sameCaps && sameMode {
			return false
		}
		r.AgentSessionID, r.Open = agentID, true
		r.Session.ProviderCapabilities = slices.Clone(caps)
		r.Session.PermissionMode, r.Session.PermissionModeSaved = clonePtr(mode), clonePtr(saved)
		return true
	}); err != nil {
		m.publishError(id, err)
	}
	go l.pump()
	close(l.ready)
	m.inputChanged(id)
	go l.watchExit()
	return nil
}

// openAgent opens the provider session of cfg and starts its agent
// terminal when it needs one. A session whose agent terminal did not start
// in a way the provider can work around (provider.StartWatcher, a
// *provider.FallbackError) has that terminal stopped and is opened once
// more, with SessionConfig.StartFallback: the provider runs the same
// conversation another way. On error nothing of the session is left but
// its owner, which the caller closes.
func (m *Manager) openAgent(ctx context.Context, p provider.Provider, cfg provider.SessionConfig, owner host.Owner, cwd string) (provider.Session, provider.Launch, error) {
	for {
		ps, err := p.Open(ctx, cfg, m.host)
		if err != nil {
			return nil, provider.Launch{}, err
		}
		stop := func() {
			go drain(ps.Events())
			ps.Close()
		}
		launch := ps.Launch()
		if launch.Terminal != provider.TerminalAlways {
			return ps, launch, nil
		}
		agent, err := m.procs.Start(owner, string(term.SlotAgent), m.agentSpec(launch, cwd))
		if err != nil {
			stop()
			return nil, provider.Launch{}, err
		}
		ps.Attach(agent)
		w, ok := ps.(provider.StartWatcher)
		if !ok {
			return ps, launch, nil
		}
		err = w.WaitStarted(ctx)
		if err == nil {
			return ps, launch, nil
		}
		stop()
		// Close waits for Terminal.Done even on a readiness timeout, so
		// ExitCode below reads the final status without waiting for input.
		_ = cfg.Spawner.Close(string(term.SlotAgent))
		var fe *provider.FallbackError
		if !errors.As(err, &fe) || cfg.StartFallback != nil {
			return nil, provider.Launch{}, err
		}
		m.cfg.Log.Warn("the agent terminal did not start: opening the session another way",
			"session", cfg.SessionID, "err", err, "exit_code", agent.ExitCode(),
			"terminal_tail", agent.StartupTail(launch.Command))
		cfg.StartFallback = fe
	}
}

// agentSpec is the agent terminal's command, at the manager's size and in
// the session's folder unless the provider set them.
func (m *Manager) agentSpec(launch provider.Launch, cwd string) term.Spec {
	spec := launch.Command
	if spec.Cols == 0 || spec.Rows == 0 {
		spec.Cols, spec.Rows = m.cfg.Cols, m.cfg.Rows
	}
	if spec.Dir == "" {
		spec.Dir = cwd
	}
	return spec
}

func drain(ch <-chan provider.Event) {
	for range ch {
	}
}
