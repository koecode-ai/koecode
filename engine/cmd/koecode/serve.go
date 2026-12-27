// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"tailscale.com/tailcfg"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/discovery"
	"koecode.ai/engine/internal/domain/agentsettings"
	"koecode.ai/engine/internal/domain/alerts"
	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/files"
	"koecode.ai/engine/internal/domain/foldertrust"
	"koecode.ai/engine/internal/domain/git"
	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/domain/mcpconfig"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/domain/processes"
	"koecode.ai/engine/internal/domain/subscription"
	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/enginename"
	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/localpages"
	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/mcp/catalog"
	mcptools "koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/builtin"
	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/remote"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/turngate"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/internal/wire/koewire"
)

// DefaultListen is the TCP address `koecode serve` listens on for devices
// (the app's port).
var DefaultListen = ":" + strconv.Itoa(pairlink.DefaultPort)

// serveSystem is the system serve behaves as (runtime.GOOS): only on macOS
// («darwin») does the engine of the app (--embedded) wait for the Mac app's
// hand-over (tcpDeferred, --handover-listen). The package's tests set it.
var serveSystem = runtime.GOOS

// handoverSystem is the only system with the Mac app's hand-over.
const handoverSystem = "darwin"

// listenNone disables the TCP listener (--listen none).
const listenNone = "none"

// SocketName is the local socket's file in the state directory
// (…/KoeCode/engine/engine.sock on macOS).
const SocketName = "engine.sock"

// EngineLogName is the engine's structured log in the logs folder of the
// state directory.
const EngineLogName = "engine.log"

// EngineLockName is the lock file, in the state directory, that an engine
// holds while it runs. A second engine on the same data finds it taken and
// does not start: it would end the first one's agents as left over.
const EngineLockName = "engine.lock"

// engineLockWait is how long a start waits for EngineLockName, so that an
// engine on its way out does not refuse the next start.
const engineLockWait = time.Second

// serveStopTimeout bounds the whole shutdown (under 10 s).
const serveStopTimeout = 9 * time.Second

// serveOptions are the flags of `koecode serve`.
type serveOptions struct {
	localFlags
	listen string
	// listenSet: --listen was given (an embedded engine listens at once
	// then, as the Mac app's test harness expects).
	listenSet bool
	// handoverListen is where the Mac app's engine (--embedded without
	// --listen, on macOS) listens once it holds the app's identity
	// (tcpDeferred).
	handoverListen string
	// system is serveSystem when the flags were read: tcpPlan's.
	system string
	name   string
	debug  bool
	// remoteHost seeds the additional address until one has been saved.
	remoteHost string
	// embedded: the engine of a KoeCode desktop app, which the app
	// updates (Sparkle on the Mac, the app's own updater on Linux): the
	// updater does nothing. Nor does it import the Mac app's data when it
	// starts: the app asks for each project with legacy.import. Off macOS
	// it listens from the start, as a headless engine does: there is no
	// hand-over to wait for.
	embedded bool
	// Remote access through Tailcat is on
	// unless the user turned it off (remote.json): tailcatDERP is a relay
	// of our own (host[:port]) instead of a map's, tailcatInsecure skips
	// its certificate check, and tailcatDERPMap is another relay map than
	// KoeCode's (over remote.json's derp_map_url).
	tailcatDERP     string
	tailcatInsecure bool
	tailcatDERPMap  string
	// relays is the relay map with none of these (cliEnv.relays).
	relays tailcatnet.RelayMap
}

// serveHooks lets tests replace what `koecode serve` takes from the machine.
type serveHooks struct {
	planSteps       mcptools.Steps
	nativeDiscovery bool
	backend         discovery.Backend
	// providers replaces the built-in agent providers (fakeclaude).
	providers func() []provider.Provider
	// agents changes the options of the built-in agents (the ACP agents'
	// login shell and environment, the file of the user's agents).
	agents func(*builtin.Options)
	// grace between SIGTERM and SIGKILL when closing sessions.
	grace time.Duration
	// listenTCP, when set, opens the engine's TCP listeners instead of
	// listen (the server's ListenTLS), which it is given: a test counts
	// the attempts.
	listenTCP func(addr string, listen func(string) (net.Listener, error)) (net.Listener, error)
	// hosts replaces the discovery of the pairing link's addresses.
	hosts func(ctx context.Context) pairlink.LinkHosts
	// loopback sets up the engine's read of its listening sockets
	// (server.Config.Loopback): a test's reader or poll period. Zero: the
	// system's reader and loopback.EngineReserved.
	loopback loopback.ListenersConfig
	// tunnels sets up the loopback tunnels' registry (server.Config.
	// Tunnels): a test's dialer or shorter timeouts. Zero: the constants
	// and net.Dialer.
	tunnels loopback.TunnelsConfig
	// ready is called once the engine listens.
	ready func(e *engine)
	// stop, when closed, stops the engine as a signal would.
	stop <-chan struct{}
	// sessionRole replaces the catalogue role of a session (mcptools.Deps.
	// SessionRole), which is the session's own (orchestrator for Koe) when
	// nil.
	sessionRole func(sessionID string) catalog.Role
	// printExecutable and printEnv run the plan agents with fakeclaude
	// (builtin.PrintOptions.Executable and Env); printShell is their login
	// shell.
	printExecutable string
	printEnv        []string
	printShell      string
	// printStall replaces Claude Code's plan agents' stall limit
	// (printrun.DefaultStallLimit), checked ten times as often: a test
	// sees a stall in seconds. Zero keeps the defaults.
	printStall time.Duration
	// printClock replaces the plan agents' awake clock
	// (builtin.ClaudePrintOptions.Clock): a test moves their limits by
	// hand. Nil keeps platform.AwakeClock.
	printClock platform.Clock
	// noticeCoalesce shortens the [KoeCode] notices' coalescing window.
	noticeCoalesce time.Duration
	// readLoad replaces the reading of the machine's load the plans' load
	// guard waits on (a platform.LoadReader when nil): a test reads an
	// idle machine, or a busy one to see the guard work, never the real
	// load of a machine running other tests.
	readLoad func() platform.MachineLoad
	// freeSpace replaces the reading of a disk's free space the plans'
	// disk guard makes (platform.FreeSpace).
	freeSpace func(path string) (uint64, error)
	// network replaces the system's network (platform.StartNetwork): a
	// test sets a platform.FakeNetwork by hand, and no monitor starts.
	network platform.Network
	// sessionAfterFunc arms the sessions' named deadlines
	// (session.Config.AfterFunc; nil: time.AfterFunc): a test ends the
	// typing window by hand.
	sessionAfterFunc func(d time.Duration, f func()) session.Timer
	// pushRelay changes the push relay's options before it opens: a test
	// gives it a fake relay (its Config and HTTP client) and shorter
	// retries. Without a relay in Config the engine opens none.
	pushRelay func(o *pushrelay.Options)
	// update replaces the binary, version, start, deadline and exit of the
	// update's trial.
	update *updateHooks
	// reopenGap replaces session.ReopenGap when not zero.
	reopenGap time.Duration
	// listDir replaces workspace.ListDir for voice vocabulary.
	listDir func(string) []koewire.FileEntry
	// tailcatRegion is a fixed relay (a DERP server in the test).
	tailcatRegion *tailcfg.DERPRegion
	// remoteRetry is the first wait between tries of the tunnel, shorter
	// in tests.
	remoteRetry time.Duration
	// forwardDial bounds the wait for a forward's remote engine, shorter
	// in tests.
	forwardDial time.Duration
	// forwardRemote replaces the dial of a forward's remote engine
	// (remote.Config.ForwardDial).
	forwardRemote func(ctx context.Context) (net.Conn, error)
	// pairingWindow is how long a pairing window stays open, when not 0.
	pairingWindow time.Duration
	// tunnelListener wraps the Tailcat tunnel's listener before the
	// engine's caps and TLS (tests count what it accepts); keyOf is the
	// node key of a connection's remote address.
	tunnelListener func(l net.Listener, keyOf func(net.Addr) string) net.Listener
	// watch changes a watch of the session bus (watchSessions) named name
	// before it subscribes: a test lowers opts.Limit and wraps onEvent to
	// make it fall behind.
	watch func(name string, opts *session.SubscribeOptions, onEvent func(session.Event)) func(session.Event)
	// koeAgent replaces Koe's agent as the decision inbox's check of
	// Manager reads it (engine.koeAgent when nil).
	koeAgent func() (autonomy.KoeAgent, bool)
	// exiting is called once an update, a restart or engine.shutdown asked
	// the engine to exit (exitReq, shutdownReq), with the code it will exit
	// with, before it stops.
	exiting func(code int)
}

// serveFlagSet is serve's flags, read into o. bootUpdates scans the same
// flags before they are parsed (scan), so it knows which ones take a value.
func serveFlagSet(o *serveOptions) *flag.FlagSet {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	o.define(fs, engineFlagUsage)
	fs.StringVar(&o.listen, "listen", DefaultListen, "TCP address (host:port) for devices, or «none» not to listen")
	fs.StringVar(&o.handoverListen, "handover-listen", DefaultListen, "macOS only, with --embedded and no --listen: TCP address (host:port) for devices once the Mac app has handed over its identity (identity.import), or «none»")
	fs.StringVar(&o.name, "name", "", "engine name (the machine's name by default, with the --data-dir folder's for an engine on one of its own)")
	fs.BoolVar(&o.debug, "debug", false, "also log debug messages")
	fs.StringVar(&o.remoteHost, "remote-host", "", "initial additional direct address (host or host:port), ignored after saving one")
	fs.StringVar(&o.tailcatDERP, "tailcat-derp", "", "remote access: a DERP relay of our own (host[:port]) instead of the relay map's")
	fs.BoolVar(&o.tailcatInsecure, "tailcat-derp-insecure", false, "with --tailcat-derp: do not check the relay's certificate; for local tests only, never for real use (KoeWire cannot set it)")
	fs.StringVar(&o.tailcatDERPMap, "tailcat-derp-map", "", "remote access: the URL of a relay (DERP) map instead of KoeCode's")
	fs.BoolVar(&o.embedded, "embedded", false, "engine of a KoeCode desktop app (the app updates it: no update nor import of its own; on macOS, without --listen, it waits for the Mac app's hand-over)")
	return fs
}

func parseServeFlags(env *cliEnv, args []string) (serveOptions, error) {
	o := serveOptions{system: serveSystem, relays: env.relays}
	fs := serveFlagSet(&o)
	fs.SetOutput(env.stderr)
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	handoverSet := false
	fs.Visit(func(f *flag.Flag) {
		o.listenSet = o.listenSet || f.Name == "listen"
		handoverSet = handoverSet || f.Name == "handover-listen"
	})
	if handoverSet && o.system != handoverSystem {
		err := errors.New("--handover-listen: the hand-over is only for the Mac app, on macOS")
		fmt.Fprintln(env.stderr, err)
		return o, err
	}
	if !noArgs(env, fs) {
		return o, errors.New("unexpected arguments")
	}
	return o, nil
}

// engine is a running `koecode serve`: the session manager served on the
// local socket and, unless disabled, on TCP with mTLS.
type engine struct {
	dirs platform.Dirs
	// folderTrust grants the agents the user's trust in folders.
	folderTrust *foldertrust.Granter
	// agentFiles is the one writer of the agents' files, with their
	// copies: the folder trust's grants and the MCP configuration's.
	agentFiles *mcpconfig.Writer
	// models is the list of Claude Code's models, asked to the installed
	// CLI (newModelCatalog): its catalogue entry, the Settings and New
	// Session pickers, and the Plan tab's.
	models *builtin.ModelCatalog
	// agents is the agent catalogue (agents.*, session.create.agent).
	agents *builtin.Catalog
	// agentProviders are the sessions' providers, which also run the plan
	// agents of the agents other than Claude Code.
	agentProviders []provider.Provider
	// agentSettings are the agent settings (agents.settings): each agent's
	// defaults, the default agents and the co-authorship.
	agentSettings *agentsettings.Store
	// lock is EngineLockName, held from the start until the engine has
	// stopped: one engine per data folder.
	lock    *platform.FileLock
	log     *slog.Logger
	logFile *os.File
	logPath string
	id      *identity.Identity
	devices *identity.Devices
	// handover is the hand-over of the Mac app's identity (identity.import),
	// kept in the identity store.
	handover *appimport.Handover
	mgr      *session.Manager
	// closers are what the phases of the start opened, closed last first
	// by stop (onStop).
	closers []closer
	procs   *processes.Service
	// mcpConfig is the MCP configuration, which Koe's MCP server tools
	// share with the mcp_config.* methods.
	mcpConfig *mcpconfig.Service
	// tasks and know are the task lists and the knowledge base, which
	// legacy.import replaces a project's copy of.
	tasks   *tasks.Store
	know    *knowledge.Store
	cgroups *platform.Cgroups
	pairing *pairing.Pairing
	disp    *server.Dispatcher
	git     *git.Area
	files   *files.Area
	srv     *server.Server
	// deviceRPC makes the device rpcs (webview.*, clipboard.copy…) of a
	// session on the client where the user is: what koecode mcp's device
	// tools call.
	deviceRPC *devices.Service
	// pages serves the local files and folders open_webview opens.
	pages *localpages.Pages
	// openedFiles are the files outside their session's folder that
	// open_file opened, which files.* reaches.
	openedFiles *files.Opened
	// alerts is the engine's one point of alert (docs/alerts.md): what to
	// tell the user, through the connection and the push relay.
	alerts *alerts.Service
	// host runs the engine's processes: sessions, project processes and
	// plan agents.
	host *host.Host
	// jobs are the live plan agents' jobs: their processes, and what those
	// start, reach koecode mcp with their job's part.
	jobs *plans.JobTable
	// planSvc is the plans' service.
	planSvc *plans.Service
	// runs carries out the launched plans: scheduler and agents.
	runs *plans.RunService
	// meter is the agents' subscription meter (agents.subscription_usage).
	meter *subscription.Meter
	// usage asks the agents for the usage of their accounts, one poller
	// each (buildUsagePoller); none in the tests with fakeclaude.
	usage usagePollers
	// network is the engine's one reading of the system's network
	// (platform.Network), for the plan agents and their holds.
	network platform.Network
	// keepAwake holds the machine awake while plan agents work.
	keepAwake *platform.KeepAwake
	// sleepCtx is the life of the run service's watch of the machine's
	// sleeps and of the Plan tab's power source; stopSleepWatch ends it.
	sleepCtx       context.Context
	stopSleepWatch context.CancelFunc
	// wake wakes Koe with a digest when something it should know happens.
	wake *autonomy.Service
	// autonomy is the store of the wake settings, followed sessions,
	// delegation policy and decisions, which legacy.import {global}
	// replaces.
	autonomy *autonomy.Store
	// koeAgentSet is Koe's agent in the autonomy store, for the manager.
	koeAgentSet koeAgentSetting
	// decisions is Koe's decision inbox, which types the user's answers
	// into Koe through the wake.
	decisions *autonomy.DecisionService
	// koeSends runs Koe's sends (send_message, answer_question) with its
	// log and the pause.
	koeSends *autonomy.KoeSendService
	// tools run the koecode MCP tools; closing them ends what their calls
	// left waiting (a first message, a handoff).
	tools *mcptools.Tools
	// notices are the plans' events for the sessions that drive a plan.
	notices *plans.Notices
	// messages carries the messages between sessions, with a queue per
	// target session.
	messages *messages.Service
	// watchdog guards a version on trial until it confirms; nil when no
	// update is on trial.
	watchdog *updater.Watchdog
	// updateOff says why the updater does nothing for this engine (the
	// Mac app's, a development build, no release key: updater.Disabled);
	// nil when it is enabled.
	updateOff error
	// updateExe and updateVersion are the binary the updater replaces and its
	// version (bootUpdates).
	updateExe, updateVersion string
	// updateStarted is when this engine started, for an update swapped in
	// by another process meanwhile (updater.PendingFor).
	updateStarted time.Time
	// supervised: started by the unit or LaunchAgent of `koecode service
	// install`, so an update is applied on its own once idle.
	supervised bool
	// updates checks the channel and keeps the update's status.
	updates *updater.Service
	// relay is the push relay, nil when the binary has none.
	relay *pushrelay.Relay
	// gate is the turn gate every turn opening goes through (a prompt, a
	// message the engine delivers, a plan agent launched): the applier
	// drains it before an exit.
	gate *turngate.Gate
	// apply carries out the updates and restarts asked by the clients or
	// due on the engine's own; exitReq is how it asks serveCommand to stop
	// the engine and exit.
	apply   *applier
	exitReq chan engineExit
	// shutdownReq is closed when a client asked engine.shutdown
	// (shutdownAsked): the engine stops and exits with 0.
	shutdownReq   chan struct{}
	shutdownAsked atomic.Bool
	// restarting: the engine stops for an update or a restart of its own
	// (exitReq), so the next start reopens its sessions whatever the app's
	// «Restore sessions on launch» says (restartMarker).
	restarting atomic.Bool
	socket     string
	discovery  *discovery.Controller
	// tcp is the TCP port for devices; tcpAddr is where it
	// listened when the engine started, empty when it did not (--listen
	// none, or waiting for the Mac app's identity).
	tcp     *tcpPort
	tcpAddr string
	// remote is the remote access through Tailcat (remote.*).
	remote *remote.Service
	// name is the engine's name when it started (it tags the native
	// addresses of its agents for the whole run); names is its name now,
	// which engine.rename changes.
	name  string
	names *enginename.Names
	// appDir and appPrefs are the Mac app's data folder and preferences,
	// where the engine imports from (platform.AppDir, appimport.Configured):
	// a fixture's in the tests, none with --data-dir unless the environment
	// names them. "" and nil when there is none.
	appDir   string
	appPrefs appimport.Source
	// importAtStart: the app's data is imported once when the engine starts.
	// Not for the Mac app's engine (serve --embedded), which the app hands
	// each project with legacy.import.
	importAtStart bool
	// legacy answers legacy.import from appDir and appPrefs.
	legacy *appimport.Legacy
}

// serveCommand is `koecode serve`: it runs the engine until SIGTERM or
// SIGINT, then stops it cleanly.
func serveCommand(env *cliEnv, args []string) int {
	hooks := env.serveHooks()
	// The update marker first of all, even before the flags: a new
	// version that fails at any later step of its start has counted it.
	ub := bootUpdates(args, hooks.update)
	if r := ub.rolledBack(); r != nil {
		// A version that kept failing to start was rolled back: the
		// service manager starts the previous one.
		ub.logRollback()
		fmt.Fprintln(env.stderr, rolledBackMessage(r))
		return 1
	}
	if flagsFault(env.stderr) {
		return 2
	}
	o, err := parseServeFlags(env, args)
	if err != nil {
		return 2
	}
	// Signals are caught from the start, so a SIGTERM during start-up
	// still ends in a clean stop.
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigs)

	e, err := startEngine(o, hooks, ub, env.stderr)
	if err != nil {
		// A version that kept failing to start was rolled back: the
		// service manager starts the previous one.
		var rb *rolledBackError
		if errors.As(err, &rb) {
			fmt.Fprintln(env.stderr, rolledBackMessage(rb.r))
			return 1
		}
		fmt.Fprintf(env.stderr, "cannot start the engine: %v\n", err)
		return 1
	}
	// It listens and has recovered its sessions: a new version confirms.
	e.confirmUpdate(env.stderr)
	fmt.Fprintf(env.stderr, "Engine «%s» running (engine_id %s)\n", e.name, e.id.EngineID())
	fmt.Fprintf(env.stderr, "Local socket: %s\n", e.socket)
	switch st := e.tcp.Status(); {
	case e.tcpAddr != "":
		fmt.Fprintf(env.stderr, "TCP with mTLS: %s\n", e.tcpAddr)
	case st.State == koewire.TcpStateNone:
		fmt.Fprintln(env.stderr, "TCP disabled (--listen none)")
	case st.State == koewire.TcpStateAwaitingPort:
		fmt.Fprintf(env.stderr, "TCP with mTLS: waiting for %s to be free\n", *st.Address)
	default:
		fmt.Fprintf(env.stderr, "TCP with mTLS: %s once the Mac app hands over its identity\n", *st.Address)
	}
	fmt.Fprintf(env.stderr, "Log: %s\n", e.logPath)
	if hooks.ready != nil {
		hooks.ready(e)
	}

	exitCode := 0
	select {
	case s := <-sigs:
		e.log.Info("signal received, stopping", "signal", s.String())
	case <-hooks.stop:
		e.log.Info("stop requested, stopping")
	case x := <-e.exitReq:
		// An update installed or a restart asked: the service manager
		// starts the engine again.
		e.log.Info("exiting for an update or a restart", "code", x.code)
		e.restarting.Store(true)
		fmt.Fprintln(env.stderr, x.message)
		exitCode = x.code
		if hooks.exiting != nil {
			hooks.exiting(exitCode)
		}
	case <-e.shutdownReq:
		// «Quit and stop sessions»: stopped for good.
		e.log.Info("shutdown asked, stopping")
		fmt.Fprintln(env.stderr, "Shutdown asked: the engine stops its sessions and exits")
		if hooks.exiting != nil {
			hooks.exiting(0)
		}
	}
	fmt.Fprintln(env.stderr, "Stopping the engine…")
	go func() {
		// A second signal while stopping ends the process at once.
		select {
		case <-sigs:
			e.log.Warn("second signal, exiting without waiting")
			os.Exit(1)
		case <-time.After(serveStopTimeout + time.Second):
		}
	}()
	e.stop(stopAsked)
	if e.shutdownAsked.Load() {
		// A shutdown asked while a restart or an update was on its way
		// out wins: the user asked to stop.
		exitCode = 0
	}
	fmt.Fprintln(env.stderr, "Engine stopped")
	return exitCode
}
