// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/discovery"
	"koecode.ai/engine/internal/domain/agentsettings"
	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/files"
	"koecode.ai/engine/internal/domain/foldertrust"
	"koecode.ai/engine/internal/domain/git"
	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/domain/mcpconfig"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/domain/processes"
	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/domain/voicevocab"
	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/enginename"
	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/localnet"
	"koecode.ai/engine/internal/localpages"
	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/mcp/catalog"
	mcptools "koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/plantemplates"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/builtin"
	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/selfcmd"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/textsave"
	"koecode.ai/engine/internal/turngate"
	"koecode.ai/engine/internal/wire/koewire"
)

// starting is what the phases of startEngine hand on to each other.
type starting struct {
	o     serveOptions
	hooks serveHooks
	// hostname is the machine's name, the engine's unless --name.
	hostname string
	// power is the machine's power source, whose watch starts with the plans.
	power *platform.PowerSource
}

// startEngine opens the data, then builds every service and wires each
// one to the others, and only then starts them: goroutines, bus
// subscriptions, the first sweeps, plan resumption, session reopening and
// listening. So every callback that can fire already reaches its target,
// and nothing guards against work that arrives «too early». Each step
// registers the closers of what it opened or started (onStop); a start
// that fails runs those registered so far, last first, as a stop does,
// and returns the error. What was only built needs no stop.
func startEngine(o serveOptions, hooks serveHooks, ub *updateBoot, stderr io.Writer) (*engine, error) {
	e := &engine{
		exitReq: make(chan engineExit, 1), shutdownReq: make(chan struct{}), gate: turngate.New(),
		appDir: platform.AppDir(o.dataDir), appPrefs: appimport.Configured(o.dataDir),
		importAtStart: !o.embedded,
	}
	if err := e.start(&starting{o: o, hooks: hooks}, ub, stderr); err != nil {
		if e.log != nil {
			e.log.Error("engine did not start", "err", err)
		}
		e.stop(stopFailedStart)
		return nil, err
	}
	return e, nil
}

// start runs the phases of startEngine in order: the build phases, which
// start nothing, then the start phases.
func (e *engine) start(st *starting, ub *updateBoot, stderr io.Writer) error {
	if err := e.openData(st.o); err != nil {
		return err
	}
	// The update's start, read by serveCommand: the
	// watchdog of a version on trial is armed here, with the log open.
	if err := e.armUpdate(ub, stderr); err != nil {
		return err
	}
	if err := e.startFault(); err != nil {
		return err
	}
	if path, err := platform.ConsoleRuntime(); err != nil {
		return fmt.Errorf("cannot load bundled ConPTY: %w", err)
	} else if path != "" {
		e.log.Info("using bundled ConPTY", "path", path)
	}
	phases := []func(*starting) error{
		// Build and wire.
		e.openHost, e.openServer, e.registerDomains, e.openMessages, e.buildPlans, e.buildWake, e.registerTools,
		// Start.
		e.startServices, e.listen,
	}
	for _, phase := range phases {
		if err := phase(st); err != nil {
			return err
		}
	}
	e.log.Info("engine running", "engine_id", e.id.EngineID(), "socket", e.socket, "listen", e.tcpAddr, "tcp", e.tcp.Status().State, "devices", len(e.devices.List()))
	return nil
}

// openData finds the data folders and the socket, takes the engine's lock
// and opens its log. Its closer, the last of a stop, closes the log and
// releases the lock.
func (e *engine) openData(o serveOptions) error {
	dirs, err := dataDirs(o.dataDir, true)
	if err != nil {
		return err
	}
	sock, err := socketPath(o.socket, dirs)
	if err != nil {
		return err
	}
	// Another engine must be found before the process host opens, which
	// ends the processes an earlier run left: on the same data by its lock,
	// held until this one stops, and on the same socket by a connection.
	lock, err := platform.LockFileWithin(filepath.Join(dirs.State, EngineLockName), engineLockWait)
	if errors.Is(err, platform.ErrLockBusy) {
		return fmt.Errorf("another engine is already running on %s", dirs.State)
	}
	if err != nil {
		return fmt.Errorf("cannot lock the data directory: %v", err)
	}
	e.dirs, e.socket, e.lock = dirs, sock, lock
	e.onStop("log", e.closeLog)
	if platform.LocalAnswers(sock, time.Second) {
		return fmt.Errorf("another engine is already running on %s", sock)
	}
	if e.logFile, e.logPath, err = openEngineLog(dirs.State); err != nil {
		return err
	}
	level := slog.LevelInfo
	if o.debug {
		level = slog.LevelDebug
	}
	e.log = slog.New(slog.NewJSONHandler(e.logFile, &slog.HandlerOptions{Level: level}))
	return nil
}

// openHost opens the identity, the trusted devices, the process host
// (which ends what a previous run left) and the session manager. They
// close in the drain (openServer).
func (e *engine) openHost(st *starting) error {
	st.hostname, _ = os.Hostname()
	def := st.o.name
	if def == "" {
		def = defaultEngineName(platform.MachineName(), st.hostname, st.o.dataDir)
	}
	// The name a client set (engine.rename) wins over --name.
	names, nameRecovered, err := enginename.Open(e.dirs.Config, def)
	if err != nil {
		return err
	}
	if nameRecovered != "" {
		e.log.Warn("engine name file corrupt, moved aside", "path", nameRecovered)
	}
	e.names, e.name = names, names.Name()
	e.log.Info("engine starting", "version", version, "name", e.name, "data_dir", e.dirs.State, "config_dir", e.dirs.Config, "pid", os.Getpid())
	if platform.TestAppBuild {
		e.log.Warn("test build (koecode_testapp): the Mac app's test host, signed ad hoc, is taken for the Mac app; never ship it")
	}

	if e.id, err = identity.LoadOrCreate(e.dirs.Config, e.name); err != nil {
		return err
	}
	var recovered string
	if e.devices, recovered, err = identity.OpenDevices(e.dirs.Config, nil); err != nil {
		return err
	}
	if recovered != "" {
		e.log.Warn("trusted devices file corrupt, moved aside", "path", recovered)
	}
	// After the devices: it finishes an import or an undo a previous run
	// left half done, so the engine never starts with a mix of the two.
	if e.handover, err = appimport.OpenHandover(e.dirs.Config, e.id, e.devices); err != nil {
		return err
	}
	if e.handover.Imported() {
		e.log.Info("identity handed over by the Mac app", "engine_id", e.id.EngineID())
	}
	e.cgroups = platform.DetectCgroups()
	if e.cgroups != nil {
		e.log.Info("delegated cgroups in use", "cgroup", e.cgroups.Path)
	} else {
		e.log.Info("no delegated cgroups; the engine's processes are told by ancestry")
	}

	log := e.log
	// Ends what a previous run left in the process tracker.
	procs, err := host.OpenDir(e.dirs.State, host.Config{
		Cgroups: e.cgroups,
		Grace:   st.hooks.grace,
		// Also the tracker's write failures (owner "").
		OnError: func(o host.Owner, err error) {
			log.Warn("process host", "owner", o.String(), "err", err)
		},
	})
	if err != nil {
		return err
	}
	e.host = procs
	e.jobs = plans.NewJobTable()
	e.updateProgress()
	// The agents: the sessions' providers and the agent catalogue, whose
	// changes reach the clients as agents.changed.
	e.models = e.newModelCatalog(st.hooks)
	agents, err := engineAgents(st.hooks.providers, st.hooks.agents, e.dirs.State, e.publishAgents, log)
	if err != nil {
		return err
	}
	// Claude Code's entry offers the models the engine knows now, not the
	// ones of its start.
	agents.Catalog.UseClaudeModels(e.models)
	e.agents = agents.Catalog
	e.agentProviders = agents.Providers
	// The agent settings, in <state>/agents next to the user's agents.
	e.agentSettings, err = agentsettings.Open(filepath.Join(e.dirs.State, AgentsDir), agents.Catalog, log)
	if err != nil {
		return err
	}
	e.importRestoreSessions(context.Background())
	e.meter = e.newMeter()
	e.buildUsagePoller(st.hooks)
	// The wake store, in <data>/autonomy, before the session manager: it
	// keeps Koe's agent (KoeAgentSetting) and the autonomy log the plans
	// and Koe's handoff write in.
	if e.autonomy, err = autonomy.OpenStore(autonomy.StoreConfig{Dir: filepath.Join(e.dirs.State, autonomy.DirName), Log: e.log}); err != nil {
		return err
	}
	e.koeAgentSet.store = e.autonomy
	// The user's trust in folders, granted to each agent at its start,
	// whole before the manager gets it: its writer is the one of the
	// agents' files, which the MCP configuration shares (registerDomains),
	// so one writer keeps their copies.
	trust, err := foldertrust.Open(e.dirs.State)
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	e.agentFiles = &mcpconfig.Writer{Files: mcpconfig.Files{Home: home}, BackupDir: mcpconfig.BackupDir(filepath.Join(e.dirs.State, mcpconfig.DirName)), Log: log}
	// The home of the files it grants in is read at each grant, as Koe's
	// folder is.
	e.folderTrust = &foldertrust.Granter{Store: trust, Writer: e.agentFiles, Log: log}
	e.mgr, err = session.NewManager(session.Config{
		Gate:      e.gate,
		StateDir:  e.dirs.State,
		Providers: agents.Providers,
		Agents:    agents.Catalog,
		Host:      procs,
		OnError: func(id string, err error) {
			log.Warn("session", "session", id, "err", err)
		},
		Log:       log,
		AfterFunc: st.hooks.sessionAfterFunc,
		OnHook:    builtin.HookLogger(log),
		// The knowledge store is built after the manager (it publishes on
		// it), and before any session launches.
		KnowledgeDirs: func(projectID string) []string { return e.know.PluginDirs(projectID) },
		KnowledgeIndex: func(projectID string) session.KnowledgeIndex {
			return knowledgeIndex(e.know, projectID)
		},
		KoeCodeMCP: koecodeMCPServer(e.socket, log),
		// Claude Code's own messaging reaches only this engine's sessions.
		EngineTag:        e.engineTag(),
		FormerEngineTags: e.formerEngineTags(st.hostname),
		// The agent settings: the agent of a session that names none, and
		// each agent's default mode and model at every launch.
		DefaultAgent:    e.agentSettings.SessionAgent,
		RememberSession: e.agentSettings.RememberSession,
		// The plans that waited for the agent the project had go on.
		ProjectAgentChanged: func(projectID, was string) { e.runs.ProjectAgentChanged(projectID, was) },
		// Koe's agent, next to «Pause Koe».
		KoeAgentSetting: &e.koeAgentSet,
		KoeHandoffState: e.koeHandoffState,
		LaunchDefaults:  e.agentSettings.LaunchDefaults,
		LaunchEffort:    e.agentSettings.LaunchEffort,
		// What the agents report of their subscription goes to the meter.
		Subscription: e.meter.Report,
		// The MCP servers each session gets, whatever its agent: its
		// project's own and what Claude Code resolves in its folder, from
		// the engine's one MCP configuration (mcpconfig.Service.ForSession),
		// built after the manager (it reads its projects) and before any
		// session launches.
		MCPServers: func(projectID, folder string) []provider.SessionMCPServer {
			return e.mcpConfig.ForSession(projectID, folder)
		},
		// Co-authorship off: every session gets the «no AI attribution»
		// rule (and Claude Code its --settings attribution key).
		DisableCommitAttribution: e.agentSettings.DisableCommitAttribution,
		FolderTrust:              e.folderTrust,
	})
	if err != nil {
		return err
	}
	if p := e.mgr.Recovered(); p != "" {
		e.log.Warn("session registry corrupt, moved aside", "path", p)
	}
	if err := trust.MigrateProjects(home, e.mgr); err != nil {
		return fmt.Errorf("migrate existing project trust: %w", err)
	}
	return nil
}

// openPushRelay opens the push relay compiled into the binary (a test's
// hook gives it a fake one). Without it the engine serves, it only
// announces no push_relay. The devices registered before get the permits
// they lack.
func (e *engine) openPushRelay(hook func(*pushrelay.Options)) {
	o := pushrelay.Options{
		Config:   pushrelay.Compiled(),
		Dir:      filepath.Join(e.dirs.State, pushrelay.DirName),
		Identity: e.id,
		EngineID: e.id.EngineID,
		Logger:   e.log,
	}
	if hook != nil {
		hook(&o)
	}
	if !o.Config.Configured() {
		return
	}
	r, err := pushrelay.Open(o)
	if err != nil {
		e.log.Error("push relay unavailable: its file cannot be opened", "err", err)
		e.srv.SetPushRelayUnavailable()
		return
	}
	e.relay = r
	e.srv.SetPushRelay(r)
	e.onStop("push relay", func(stopping) { r.Close() })
}

// openServer makes the server (not listening yet) with its pairing, TCP
// port, dispatcher (not started) and remote access, the device rpcs, the
// alerts and their routes, and the update service.
func (e *engine) openServer(st *starting) error {
	procs := e.host
	// A session's process is admitted with the session role, which may
	// call none of the clients' methods; so is a plan agent's (a run whose
	// job is alive), with its job instead of a session. Any other project's
	// or run's process is refused: it keeps the user's system permissions,
	// not the engine's.
	sessionOf := func(pid int) (string, bool) {
		o, ok := procs.OwnerOf(pid)
		if !ok || o.Kind != host.OwnerSession {
			return "", false
		}
		return o.ID, true
	}
	jobOf := func(pid int) (string, bool) {
		o, ok := procs.OwnerOf(pid)
		if !ok || o.Kind != host.OwnerRun {
			return "", false
		}
		if _, live := e.jobs.Job(o.ID); !live {
			return "", false
		}
		return o.ID, true
	}
	processOf := func(pid int) (string, bool) {
		o, ok := procs.OwnerOf(pid)
		if !ok || o.Kind == host.OwnerSession {
			return "", false
		}
		return string(o.Kind) + "/" + o.ID, true
	}
	var err error
	if e.pairing, err = pairing.New(pairing.Config{
		Identity:   e.id,
		Devices:    e.devices,
		EngineName: e.names.Name,
		Direct: func() (int, []string) {
			port, addresses := e.srv.DirectAddresses()
			return port, pairlink.HostsForLink(addresses, port)
		},
		OnWindowChanged: func() { e.srv.RefreshDirect() },
		Tailcat:         e.tailcatAddress,
		Window:          st.hooks.pairingWindow,
		// The tunnels of keys that came during the window and paired no
		// device are cut when it closes.
		OnWindowClosed: func() { e.remote.WindowClosed() },
		// A new code frees the places of the old window's keys too.
		OnWindowReplaced: func() { e.remote.WindowClosed() },
		// Remote access on by default runs while a device may be pairing.
		OnActiveChanged: func() { e.remote.PairingChanged() },
		Logger:          e.log,
	}); err != nil {
		return err
	}
	tcpMode, tcpAddr := st.o.tcpPlan()
	lan, err := localnet.Load(e.dirs.Config, st.o.remoteHost, e.log)
	if err != nil {
		return fmt.Errorf("cannot import --remote-host: %w", err)
	}
	e.tcp = newTCPPort(tcpMode, tcpAddr, e.handover.Imported, lan.On(st.o.system), e.dirs.Config, e.log)
	if lan.AdditionalAddress != nil {
		e.tcp.additional = *lan.AdditionalAddress
	}
	backend := st.hooks.backend
	if backend == nil && st.hooks.nativeDiscovery {
		backend = discovery.NewBackendWithLogger(e.log)
	}
	e.discovery = discovery.New(backend)
	e.disp = server.NewDispatcher(server.DispatcherConfig{Sessions: e.mgr, Logger: e.log})
	// What the engine types on its own waits for a voice exchange to end.
	e.mgr.SetVoiceActive(e.disp.VoiceActive)
	if e.srv, err = server.New(server.Config{
		Identity:      e.id,
		Devices:       e.devices,
		EngineName:    e.name,
		Names:         e.names,
		EngineVersion: version,
		EngineBuild:   engineBuild(),
		Machine:       engineMachine(platform.ReadHasBattery, e.log),
		Hostname:      st.hostname,
		SessionOf:     sessionOf,
		JobOf:         jobOf,
		ProcessOf:     processOf,
		// Detected once, above: a desktop_app client's origin follows it
		// while the engine lives.
		DelegatedCgroups: e.cgroups != nil,
		Handler:          e.disp,
		Pairing:          e.pairing,
		Direct: &server.DirectConfig{
			Read: e.tcp.read, Apply: e.tcp.apply,
			Announcement: func(d server.DirectState) *koewire.Announcement {
				e.discovery.Reconcile(discovery.Inputs{Enabled: d.Enabled, Port: d.Port, Window: e.pairing.WindowGeneration(), Name: e.names.Name()})
				return e.discovery.Status().Announcement()
			},
		},
		// e.remote is made below, before anything is served.
		TunnelRoute: func(nodeKey string) koewire.DeviceRoute { return e.remote.Route(nodeKey) },
		// The one read of the listening sockets, for loopback.ports and
		// the loopback tunnel: the system's, with the ports the engine
		// keeps in loopback.EngineReserved (its TCP port, e.tcp above; its
		// agents' servers, agentkit).
		Loopback: st.hooks.loopback,
		Tunnels:  st.hooks.tunnels,
		Logger:   e.log,
	}); err != nil {
		return err
	}
	// Remote access through Tailcat (remote.*), which the pairing and the
	// server above call into.
	if err := e.newRemote(st.o, st.hooks); err != nil {
		return err
	}
	appimport.RegisterIdentity(e.srv.Registry(), &appimport.Identity{
		Handover: e.handover, Identity: e.id, Devices: e.devices,
		Server: e.srv, Pairing: e.pairing, TCP: identityPort{e}, Log: e.log,
	})
	e.tcp.bind(e.srv, st.hooks.listenTCP)
	e.deviceRPC = devices.New(e.srv, e.srv.Registry())
	// The push relay takes the engine's alerts to every registered device:
	// without it the engine still serves, it only announces no push_relay.
	e.openPushRelay(st.hooks.pushRelay)
	if err := e.buildAlerts(); err != nil {
		return err
	}
	e.startUpdates(st.hooks.update)
	return nil
}

// registerDomains registers the areas on the server: git, files, project
// processes, MCP configuration, tasks and knowledge.
func (e *engine) registerDomains(*starting) error {
	saves := new(textsave.Saves)
	e.git = git.Register(e.srv.Registry(), git.Deps{Resolver: e.mgr, Saves: saves, Events: e.mgr, Log: e.log})
	e.openedFiles = files.NewOpened(e.mgr)
	e.files = files.Register(e.srv.Registry(), files.Deps{Resolver: e.mgr, Opened: e.openedFiles, Saves: saves, Events: e.mgr, Log: e.log})
	e.updateProgress()
	var err error
	if e.procs, err = processes.Register(e.srv.Registry(), processes.Deps{Dir: filepath.Join(e.dirs.State, processes.DirName), Host: e.host, Projects: e.mgr, Publisher: e.mgr, Events: e.mgr, Terminals: e.disp, Log: e.log}); err != nil {
		return err
	}
	// One writer of the agents' files, with their copies: the folder
	// trust's.
	if e.mcpConfig, err = mcpconfig.Register(e.srv.Registry(), mcpconfig.Deps{
		PendingSessions: e.mgr.PendingMCPSessions,
		Dir:             filepath.Join(e.dirs.State, mcpconfig.DirName), Projects: e.mgr, Events: e.mgr, Log: e.log, Writer: e.agentFiles,
	}); err != nil {
		return err
	}
	foldertrust.Register(e.srv.Registry(), e.folderTrust.Store)
	if e.tasks, err = tasks.Register(e.srv.Registry(), tasks.Deps{
		Dir: filepath.Join(e.dirs.State, tasks.DirName), Publisher: e.mgr, Sessions: e.mgr.Sessions, Log: e.log,
	}); err != nil {
		return err
	}
	e.mgr.OnJoinedProject(func(sessionID, projectID string, area *string) error {
		_, err := e.tasks.MoveToProject(sessionID, projectID, area)
		return err
	})
	e.know, err = knowledge.Register(e.srv.Registry(), knowledge.Deps{
		Dir: filepath.Join(e.dirs.State, knowledge.DirName), Publisher: e.mgr, Log: e.log,
		ProjectExists: func(id string) bool { _, ok := e.mgr.Project(id); return ok },
		Sessions:      e.mgr,
	})
	return err
}

// registerTools registers the koecode MCP tools, imports the app's tasks
// and knowledge once, and answers legacy.import and engine.shutdown.
func (e *engine) registerTools(st *starting) error {
	// koecode mcp: the tools of a session's agent, on the areas.
	// A session's role is its own, found by ancestry: orchestrator for Koe,
	// standard for the rest.
	sessionRole := func(id string) catalog.Role {
		if e.mgr.IsOrchestrator(id) {
			return catalog.RoleOrchestrator
		}
		return catalog.RoleStandard
	}
	if st.hooks.sessionRole != nil {
		sessionRole = st.hooks.sessionRole
	}
	// The local files and folders open_webview opens, served while needed;
	// their ports are the only ones of the engine the loopback tunnel
	// admits. Nothing listens until an agent opens one.
	e.pages = localpages.New(localpages.Config{Offer: loopback.EngineReserved.Offer, Log: e.log})
	// A session that stops no longer serves its page; one deleted also
	// leaves no record of where its page was, nor of the files it opened.
	e.disp.OnSessionEnded(func(id string, removed bool) {
		e.pages.Stop(id)
		if removed {
			e.deviceRPC.Forget(id)
			e.openedFiles.Forget(id)
		}
	})
	steps := st.hooks.planSteps
	if steps == nil {
		steps = e.runs
	}
	e.tools = mcptools.Register(e.srv.Registry(), mcptools.Deps{
		Log: e.log, Sessions: e.mgr, Tasks: e.tasks, Knowledge: e.know, Processes: e.procs, MCPConfig: e.mcpConfig, Lifecycle: e.mgr, Input: e.mgr,
		Agents: e.agents, AgentSettings: e.agentSettings,
		Loopback: e.srv.Loopback(),
		Devices:  e.deviceRPC, Pages: e.pages, Files: e.openedFiles, WebViews: e.mgr, Voice: e.mgr, Plans: e.planSvc, Jobs: e.jobs, Launcher: e.runs, Steps: steps,
		TemplatesDir: filepath.Join(e.dirs.State, plantemplates.DirName),
		SessionRole:  sessionRole, Organizer: e.mgr, Chats: e.mgr,
		Decisions: e.decisions, TurnOpening: e.mgr.TurnOpening, KoeMessages: e.alerts,
		PlanActions: e.decisions, Pause: e.decisions,
		Messages: e.messages, KoeSends: e.koeSends, NativeAddress: e.mgr.NativeAddress,
		ContextChanged: e.wake.ProjectContextChanged, Questions: e.mgr, Approvals: e.mgr,
	})
	// The app's data, imported once (before any client can see the store).
	if src := e.appPrefs; e.importAtStart && src != nil {
		prefs, err := appimport.Load(context.Background(), src)
		if err == nil {
			_, _, err = (appimport.Tasks{Store: e.tasks, Log: e.log}).Import(prefs, nil)
		}
		if err != nil {
			e.log.Error("app tasks not imported", "err", err)
		}
	}
	// The app's data on request.
	e.legacy = &appimport.Legacy{
		AppDir: e.appDir, Prefs: e.appPrefs, Log: e.log,
		Sessions: e.mgr, Plans: e.planSvc, Processes: e.procs, Tasks: e.tasks,
		Autonomy: e.autonomy, Decisions: e.decisions, Trust: e.folderTrust.Store,
	}
	appimport.RegisterLegacyImport(e.srv.Registry(), e.legacy)
	// «Quit and stop sessions».
	e.registerShutdown()
	// The agent catalogue (agents.*): the native agents, the ACP agents the
	// engine ships with and the user's.
	server.RegisterAgents(e.srv.Registry(), e.agents, server.AgentsOptions{
		Defaults: e.agentDefaults,
		Removed:  e.forgetAgentSettings,
		// The first read of the list asks Claude Code for its models, in
		// the background; agents.changed brings them.
		Listed: e.models.RefreshIfNeeded,
		// The subscription meter, in memory.
		SubscriptionUsage: e.subscriptionUsage,
	})
	// The agent settings (agents.settings, agents.update_settings and the
	// Mac app's agents.import_settings).
	agentsettings.Register(e.srv.Registry(), e.agentSettings, agentsettings.Events{
		Publish:        enginePublisher(e.mgr),
		CatalogChanged: e.publishAgents,
		Changed:        e.agentSettingsChanged,
	})
	return nil
}

// startServices starts what the build phases made and wired, in an order
// in which every callback that can fire reaches a service already running,
// and registers each one's closer: the drain (the server's connections,
// the processes, the plan agents and the sessions), the git and file watches, the
// dispatcher, the plans, the bus watches, Koe's wake and escalations, the
// delegation, the message queue and, the first to stop, the engine's
// alerts (before the drain). The first sweep of the plans' owners runs
// once its watch is subscribed and everything it reaches runs: the owner
// changes it makes are logged and the events it raises reach Koe and the
// escalations.
func (e *engine) startServices(st *starting) error {
	e.onStop("drain", e.drain)
	e.git.FollowRemovals()
	e.onStop("git", func(stopping) { e.git.Close() })
	e.files.FollowRemovals()
	e.onStop("files", func(stopping) { e.files.Close() })
	e.procs.FollowRemovals()
	e.mcpConfig.FollowRemovals()
	e.onStop("mcp-servers", func(stopping) { e.mcpConfig.Close() })
	e.forgetSessionMCPFiles(st)
	e.disp.Start(e.srv)
	e.onStop("dispatcher", func(stopping) { e.disp.Close() })
	e.onStop("plans", func(stopping) { e.stopPlans() })
	// The plans of a deleted session are Koe's, as they go; a watch cut off
	// for being behind checks every plan's owner again.
	e.watchSessions(st, "plan-owners", func(ev session.Event) {
		if r, ok := ev.Frame.(*koewire.SessionRemoved); ok {
			e.runs.OwnerGone(r.SessionID)
		}
	}, func() { e.runs.OwnerGone("") })
	e.wake.Start()
	e.onStop("wake", func(stopping) { e.wake.Close() })
	e.decisions.Start()
	e.onStop("decisions", func(stopping) { e.decisions.Close() })
	e.onStop("delegation", func(stopping) { e.koeSends.Close() })
	// The deliveries start once the services their reports go to run: an
	// entry found in flight is reported then. Before the sessions are
	// reopened (listen): a session stopped at load keeps its queue while it
	// is open (session.Manager.IsOpen: it stopped with the engine), and
	// drops it once the engine closes it. It closes before the sessions
	// stop, so a shutdown drops nothing.
	e.messages.Start()
	e.onStop("messages", func(stopping) { e.messages.Close() })
	// The plans record the machine's sleeps, and the Plan tab watches the
	// power source.
	go e.runs.WatchSleep(e.sleepCtx, 0)
	go st.power.Run(e.sleepCtx)
	// The plans whose owner was deleted while the engine was off are Koe's
	// now.
	e.runs.OwnerGone("")
	e.onStop("local-pages", func(stopping) { e.pages.Close() })
	e.onStop("tools", func(stopping) { e.tools.Close() })
	e.startVoiceVocabulary(st)
	// The engine's alerts, last: its watch stops first, before the drain,
	// so the sessions a shutdown stops withdraw nothing still open after
	// the restart.
	e.watchAttention(st)
	return nil
}

// startVoiceVocabulary starts the follower that keeps every session's
// voice vocabulary (Session.voice_vocabulary) in step with its project,
// its sessions, its knowledge and its root folder. Only saved metadata is needed before listening.
// Directory terms follow once a session runs in the project root.
func (e *engine) startVoiceVocabulary(st *starting) {
	listDir := st.hooks.listDir
	if listDir == nil {
		listDir = workspace.ListDir
	}
	follower := voicevocab.Start(voicevocab.Deps{
		Engine: e.mgr,
		Knowledge: func(projectID string) []koewire.KnowledgeEntry {
			entries, err := e.know.List(knowledge.Project(projectID))
			if err != nil {
				e.log.Debug("voice vocabulary: the project's knowledge was not read", "project", projectID, "err", err)
			}
			return entries
		},
		ListDir: listDir,
	})
	e.onStop("voice-vocabulary", func(stopping) { follower.Close() })
}

// publishAgents sends the catalogue, with each agent's effective defaults,
// to the clients (agents.changed), and has the plans tell again what it
// changes in them. The catalogues change only on the
// clients' calls, a session's start (which reads its agent's entry) and
// the sessions' reports, once openHost has made the catalogue, the agent
// settings and the session manager.
func (e *engine) publishAgents() {
	enginePublisher(e.mgr)(&koewire.AgentsChanged{Agents: server.CatalogAgents(e.agents.Snapshot(), e.agentDefaults)})
	// The plans' steps say which agent and model they will be launched with.
	if e.planSvc != nil {
		e.planSvc.AgentsChanged()
	}
}

// agentDefaults are the default mode, model and effort of the agent info
// describes: the user's settings over the catalogue's own.
func (e *engine) agentDefaults(info provider.AgentInfo) (koewire.PermissionMode, string, string) {
	c := e.agentSettings.For(info)
	return c.EffectivePermissionMode, c.EffectiveModel, c.EffectiveEffort
}

// forgetAgentSettings deletes the settings of the agent the user removed
// (agents.remove); the clients get agents.settings_changed when it had any.
func (e *engine) forgetAgentSettings(id string) {
	changed, err := e.agentSettings.Forget(id)
	if err != nil {
		e.log.Warn("agent settings: the removed agent's settings were not deleted", "agent", id, "err", err)
		return
	}
	if changed {
		enginePublisher(e.mgr)(&koewire.AgentsSettingsChanged{Settings: e.agentSettings.Settings(context.Background()).KoeWire()})
		e.agentSettingsChanged()
	}
}

// agentSettingsChanged applies a change of the agent settings to the
// plans: the default agent of plans and the agents they may use.
func (e *engine) agentSettingsChanged() { e.runs.AgentSettingsChanged() }

// listen serves the local socket and the TCP port, then carries on the
// launched plans, reopens the sessions and starts the update checks.
func (e *engine) listen(st *starting) error {
	e.updateProgress()
	ul, err := e.srv.ListenUnix(e.socket)
	if err != nil {
		return err
	}
	stopDirect := e.watchDirect(st.hooks.hosts)
	e.onStop("pairing", func(stopping) { e.pairing.Close() })
	e.onStop("tcp", func(stopping) {
		e.tcp.close()
		stopDirect()
		e.discovery.Close()
	})
	e.onStop("tailcat", func(s stopping) {
		if s.kind == stopAsked {
			ctx, cancel := context.WithTimeout(s.ctx, tunnelGoodbye)
			e.srv.CloseTunnels(ctx, stoppingReason)
			cancel()
		}
		e.remote.Close()
	})
	// The Mac app's engine opens it only once it holds the app's identity:
	// now if it already does, else after identity.import. Before
	// any agent is relaunched: a port in use fails the start, and a service
	// manager that restarts it would relaunch them on every try.
	if err := e.tcp.start(); err != nil {
		_ = ul.Close()
		return err
	}
	e.srv.RefreshDirect()
	e.tcpAddr = e.tcp.address()
	// Remote access never fails the start: it tries in the background.
	e.remote.Start()
	// Resolve restoration before any client sees the session list.
	restarting := os.Remove(filepath.Join(e.dirs.State, restartMarker)) == nil
	if restore, _ := e.agentSettings.RestoreSessions(); !restore && !restarting {
		e.mgr.ForgetOpen()
	} else if e.agentSettings.StartOnUse() {
		e.mgr.RestoreOnUse(e.messages.Pending)
	}
	// A local client may open a window as soon as the socket is served.
	go e.serve(ul)
	// The usage of Claude Code's account, asked of its CLI.
	e.startUsagePoller()
	// The launched plans carry on: agents do not survive a restart, so a
	// fresh agent takes over each interrupted step.
	// After the socket listens, so their first MCP call is answered.
	e.runs.ResumeAfterStart()
	// The sessions open when the engine stopped come back, as with the app.
	e.reopenSessions(st.hooks.reopenGap)
	e.runUpdates()
	return nil
}

// reopenSessions starts, in the background, the sessions that were open
// when the engine stopped (session.Manager.ReopenSessions); its closer,
// "reopen", ends it.
func (e *engine) reopenSessions(gap time.Duration) {
	if gap <= 0 {
		gap = session.ReopenGap
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	e.onStop("reopen", func(stopping) {
		cancel()
		<-done
	})
	go func() {
		defer close(done)
		if ids := e.mgr.ReopenSessions(ctx, gap); len(ids) > 0 {
			e.log.Info("sessions reopened", "sessions", ids)
		}
	}()
}

// restartMarker, in the state folder, is left by an engine that stopped
// for an update or a restart of its own: the next start reopens its
// sessions as they were, since the user did not quit.
const restartMarker = "reopen-after-restart"

// markRestart leaves restartMarker for the next start.
func (e *engine) markRestart() {
	if err := os.WriteFile(filepath.Join(e.dirs.State, restartMarker), nil, 0o600); err != nil { //nolint:gosec // G703: the state folder comes from the user's own --data-dir
		e.log.Warn("restart mark not saved", "err", err)
	}
}

// Import before serving settings so the first client sees the migrated value.
func (e *engine) importRestoreSessions(ctx context.Context) {
	if _, saved := e.agentSettings.RestoreSessions(); saved || e.appPrefs == nil {
		return
	}
	plist, err := e.appPrefs(ctx)
	if err != nil {
		e.log.Debug("restore preference unavailable", "err", err)
		return
	}
	on, found, err := appimport.Bool(plist, appimport.RestoreSessionsKey)
	if err != nil {
		e.log.Warn("restore preference unreadable", "err", err)
		return
	}
	if _, _, err := e.agentSettings.Update(ctx, agentsettings.Update{RestoreSessions: new(on || !found)}); err != nil {
		e.log.Warn("restore preference not imported", "err", err)
	}
}

func (e *engine) serve(l net.Listener) {
	if err := e.srv.Serve(l); err != nil && !errors.Is(err, server.ErrServerClosed) {
		e.log.Error("listener stopped", "addr", l.Addr().String(), "err", err)
	}
}

// koecodeMCPServer is the `koecode` MCP server of the sessions: this binary
// with `mcp`, told the local socket by SocketEnv and nothing about the
// session. nil (sessions without it, logged) when the binary is not found.
func koecodeMCPServer(sock string, log *slog.Logger) *provider.MCPServer {
	exe, err := selfcmd.Path()
	if err != nil {
		log.Warn("koecode mcp not available to the sessions: engine binary not found", "err", err)
		return nil
	}
	return &provider.MCPServer{Command: exe, Args: []string{"mcp"}, Env: map[string]string{SocketEnv: sock}}
}

// knowledgeIndex is what a session's system prompt lists of the knowledge
// base: the project's entries (projectID "" for none) and the global ones.
func knowledgeIndex(k *knowledge.Store, projectID string) session.KnowledgeIndex {
	idx := session.KnowledgeIndex{Loaded: true}
	idx.Global, _ = k.List(knowledge.Global())
	if projectID != "" {
		idx.Project, _ = k.List(knowledge.Project(projectID))
	}
	return idx
}

// AgentsDir is the folder, in the state directory, of the agent
// catalogue's file of the user's agents (builtin.Options.Catalog).
const AgentsDir = "agents"

// engineAgents are the agents of serve and run: the providers (the tests'
// replacement of the native ones when set, else the built-in ones; the
// first is the default) and the agent catalogue, whose user's agents are
// kept in the state directory. edit, when not nil, changes the options
// (tests: the ACP agents' login shell and environment); onChange is
// called after the catalogue changed.
func engineAgents(replace func() []provider.Provider, edit func(*builtin.Options), stateDir string,
	onChange func(), log *slog.Logger) (*builtin.Engine, error) {
	opts := builtin.Options{}
	opts.ACP.Logger = log
	opts.ClaudeCode.Logger = log
	opts.Catalog = builtin.CatalogOptions{
		File:     filepath.Join(stateDir, AgentsDir, builtin.UserAgentsFile),
		OnChange: onChange,
		Logger:   log,
	}
	if edit != nil {
		edit(&opts)
	}
	return builtin.New(opts, replace)
}

// engineLogMaxBytes is the size from which openEngineLog starts a new log:
// the engine runs for months, and logs every change of a session's state.
const engineLogMaxBytes = 10 << 20

// openEngineLog opens logs/engine.log (0600, appended) in the state
// directory. One that reached engineLogMaxBytes is first moved to
// engine.log.1, replacing the one before: the log and the previous one are
// all that is kept.
func openEngineLog(stateDir string) (*os.File, string, error) {
	dir := filepath.Join(stateDir, LogsDir)
	if err := platform.EnsureDir(dir); err != nil {
		return nil, "", err
	}
	path := filepath.Join(dir, EngineLogName)
	if st, err := os.Stat(path); err == nil && st.Size() >= engineLogMaxBytes { //nolint:gosec // G703: the state folder comes from the user's own --data-dir
		// One that cannot be moved is appended to: no reason not to start.
		_ = os.Rename(path, path+".1") //nolint:gosec // G703: the same folder
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, platform.FileMode) //nolint:gosec // G703: the state folder comes from the user's own --data-dir
	if err != nil {
		return nil, "", err
	}
	_ = platform.Secure(path)
	return f, path, nil
}

// forgetSessionMCPFiles removes the files of the project's own MCP servers
// the agents' sessions get (builtin.SweepSessionFiles), which hold their
// credentials: at the start, those of every session that does not run
// (an engine that stopped without closing them left them), and the file
// of each session deleted. A session that closes removes its own.
func (e *engine) forgetSessionMCPFiles(st *starting) {
	running := func(id string) bool { return slices.Contains(e.mgr.Running(), id) }
	if gone := builtin.SweepSessionFiles(e.dirs.State, running); len(gone) > 0 {
		e.log.Info("the MCP server files of sessions that do not run removed", "files", len(gone))
	}
	e.watchSessions(st, "session-mcp-files", func(ev session.Event) {
		if r, ok := ev.Frame.(*koewire.SessionRemoved); ok {
			if err := builtin.ForgetSessionFiles(e.dirs.State, r.SessionID); err != nil {
				e.log.Warn("cannot remove the MCP server file of a deleted session", "session", r.SessionID, "err", err)
			}
		}
	}, func() { builtin.SweepSessionFiles(e.dirs.State, running) })
}

// engineTag qualifies the native addresses of the engine's sessions and
// plan agents (provider.EngineTag): its name.
func (e *engine) engineTag() string {
	return provider.EngineTag(e.name)
}

// formerEngineTags are the tags the engine's sessions got before the tag
// lost the engine id (provider.LegacyEngineTag): with its name now, and
// with the host name, its default name then.
func (e *engine) formerEngineTags(hostname string) []string {
	var tags []string
	for _, name := range []string{e.name, hostname} {
		if t := provider.LegacyEngineTag(name, e.id.EngineID()); t != "" && t != e.engineTag() && !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	return tags
}

// defaultEngineName is the engine's name when none was given nor set
// (engine.rename): the machine's friendly name (platform.MachineName),
// else the host name without its domain. An engine on a data folder of its
// own (--data-dir, a dev or test engine) names it too, «MacBook Pro 14
// (koe-dev)», so its sessions' addresses (provider.EngineTag) differ from
// those of the user's engine of the machine.
func defaultEngineName(machine, hostname, dataDir string) string {
	name := machine
	if name == "" {
		name = platform.CleanMachineName(hostname)
	}
	if label := dataDirLabel(dataDir); label != "" {
		if name == "" {
			name = label
		} else {
			name += " (" + label + ")"
		}
	}
	if clean, err := enginename.Clean(name); err == nil {
		return clean
	}
	return platform.CleanMachineName(hostname)
}

// engineMachine is the kind of computer the engine runs on
// (EngineInfo.machine), from whether it has a battery of its own: read
// once, since the hardware does not change. Nil when the system does not
// say, and clients then draw a desktop.
func engineMachine(hasBattery func() (bool, error), log *slog.Logger) *koewire.MachineKind {
	has, err := hasBattery()
	if err != nil {
		log.Warn("cannot read whether this computer has a battery; the clients are not told its kind", "err", err)
		return nil
	}
	machine := koewire.MachineKindDesktop
	if has {
		machine = koewire.MachineKindLaptop
	}
	return &machine
}

// dataDirLabel names a --data-dir: its folder, or the folder that holds it
// when it is a generic one («/tmp/koe-dev/data» → «koe-dev»); "" for none
// or the engine's default.
func dataDirLabel(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return ""
	}
	if def, err := platform.DefaultDirs(""); err == nil && (abs == def.State || abs == def.Config) {
		return ""
	}
	label := filepath.Base(abs)
	if g := strings.ToLower(label); g == "data" || g == "engine" || g == "state" || g == "koecode" {
		label = filepath.Base(filepath.Dir(abs))
	}
	if label == "/" || label == "." || label == string(filepath.Separator) {
		return ""
	}
	return label
}
