// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import KoeWire
import Observation
import os

/// The one piece of the app that starts, adopts and relaunches the Mac's engine and opens its
/// KoeWire connection. Nothing happens
/// until something asks for the engine (`engine()`): with every project on `.app` it starts,
/// registers and connects nothing.
///
/// The connection is one `EngineClient` of the KoeWire client core for the life of the service: it
/// reconnects by itself, and the service only makes sure an engine listens on the socket
/// (adopting one that already does, or running the bundle's binary as a child).
@MainActor
@Observable
final class EngineService {
    /// What the settings section and the cut-over show.
    private(set) var state: EngineServiceState = .unused {
        didSet {
            let previous = presentation.status
            switch state {
            case .unused: presentation = EnginePresentation()
            case .starting, .updating: presentation.receive(.connecting)
            case .connected: presentation.receive(.connected, path: .computer)
            case .appTooOld(let mismatch), .versionMismatch(let mismatch):
                presentation.receive(HostConnectionStatus(.incompatible(mismatch)))
            case .failed, .stopped: presentation.receive(.localStartFailed)
            }
            presentation.notifyChange(from: previous, to: onPresentationChange)
        }
    }
    let settings = EngineConnectionSettings(role: .local)
    private(set) var presentation = EnginePresentation()
    @ObservationIgnored var onPresentationChange: ((EngineLiveState, EngineConnectionNotice?) -> Void)?
    /// Why the engine runs as a child rather than as the agent, when it does.
    private(set) var agentNotice: EngineAgentNotice?
    /// The agent's status as last read (nil until something read it).
    private(set) var agentStatus: EngineAgentStatus?
    /// The connected engine has a restart waiting for it to be idle (no turn, permission or
    /// plan running): the one the service asked for to run the bundle's newer binary, or one
    /// another client asked for. A new boot of the engine is that restart done.
    private(set) var restartWaitsForIdle = false

    #if DEBUG
    /// The whole window's view captures (macOSTests/ViewCaptureTests.swift): the window of an app
    /// whose engine is in `state` (connected, or failed for the welcome), with none behind it.
    /// The app never calls it.
    func showForCaptures(_ state: EngineServiceState, client: EngineClient? = nil) {
        self.state = state
        self.client = client
    }
    #endif

    @ObservationIgnored let configuration: EngineServiceConfiguration
    @ObservationIgnored private(set) var client: EngineClient?
    /// Who keeps the engine of the current connection running.
    @ObservationIgnored private(set) var runMode: EngineRunMode?
    /// The child engine, while there is one.
    @ObservationIgnored private(set) var child: EngineChildProcess?
    /// Every child pid this service launched, in order (the tests count them).
    @ObservationIgnored private(set) var launchedPIDs: [pid_t] = []

    /// The bring-up in flight (first start or a relaunch): every request waits on it, so
    /// concurrent requests share one start.
    @ObservationIgnored private var bringUp: Task<EngineClient, Error>?
    @ObservationIgnored private var connectionWatch: Task<Void, Never>?
    @ObservationIgnored private var consecutiveFailures = 0
    @ObservationIgnored private var lastExit: EngineExitStatus?
    @ObservationIgnored private var isShutDown = false
    /// `engine.shutdown` went out: the engine's exit or its dropped connection is that stop,
    /// and nothing brings up another engine.
    @ObservationIgnored private var stoppingForGood = false
    /// `register()` is tried once per run of the app; its error stays on view.
    @ObservationIgnored private var didTryRegister = false
    @ObservationIgnored private var registrationFailure: String?
    /// The child asked to restart when idle because the agent got approved: when it
    /// exits, the agent's engine takes over instead of a new child.
    @ObservationIgnored private weak var handingOver: EngineChildProcess?
    /// The child the user restarted from the settings: its exit is no failure, and
    /// it is launched again at once.
    @ObservationIgnored private weak var restartingOnRequest: EngineChildProcess?
    @ObservationIgnored private var activationObserver: NSObjectProtocol?
    /// The Mac as a device of the engine: installed on the connection when it is
    /// made, and announced in its `hello`. Set before anything asks for the engine.
    @ObservationIgnored var deviceRPCHandler: EngineDeviceRPCHandler?
    /// Voice mode between the Mac and the engine's devices (`voice.handoff`): given the
    /// connection when it is made. Set before anything asks for the engine.
    @ObservationIgnored var voiceHandoff: MacVoiceHandoff?

    /// The bundle's engine version (`koecode version`), read once per run.
    @ObservationIgnored private var bundleVersionProbe: Task<EngineVersions.Binary?, Never>?
    /// The (engine, bundle) version pairs `restart_when_idle` went out for: once per pair in
    /// each run of the app, so a reconnection to the same engine does not ask again.
    @ObservationIgnored private var restartRequestedFor: Set<VersionPair> = []
    /// The engine was already replaced for sharing no protocol line with the app: a second
    /// incompatibility in a row is a version error, not another relaunch.
    @ObservationIgnored private var replacedForIncompatibility = false

    init(configuration: EngineServiceConfiguration) {
        self.configuration = configuration
    }

    // MARK: The launchd agent

    /// Opens Login Items in System Settings, where the user approves the agent.
    func openLoginItems() {
        configuration.agent.openSystemSettingsLoginItems()
    }

    /// Reads the agent's status again: `SMAppService` does not notify, so this runs when the
    /// app comes to the front (once the engine is in use) and when the settings section
    /// appears. With nothing using the engine it only reads; with the engine running as a
    /// child and the agent now enabled, it hands over to the agent.
    func refreshAgent() {
        guard !isShutDown else { return }
        let status = configuration.agent.status
        agentStatus = status
        guard state != .unused else { return }
        agentNotice = notice(for: status)
        if status == .enabled { handOverToAgentIfNeeded() }
    }

    /// The agent's status for a bring-up: one not registered yet is registered, once. macOS says
    /// `.notFound`, not `.notRegistered`, of an agent it has never had a record of, which is every
    /// new install; where the build carries no agent, `register()` fails and it stays `.notFound`.
    private func resolveAgent() -> EngineAgentStatus {
        let agent = configuration.agent
        var status = agent.status
        if status == .notRegistered || status == .notFound, !didTryRegister {
            didTryRegister = true
            do {
                try agent.register()
                registrationFailure = nil
                status = agent.status
                Logger.engine.info("Registered the engine's launchd agent: \(String(describing: status), privacy: .public)")
            } catch {
                registrationFailure = String(describing: error)
                Logger.engine.error("Registering the engine's launchd agent failed: \(String(describing: error), privacy: .public)")
            }
        }
        agentStatus = status
        agentNotice = notice(for: status)
        return status
    }

    private func notice(for status: EngineAgentStatus) -> EngineAgentNotice? {
        switch status {
        case .enabled: return nil
        case .requiresApproval: return .requiresApproval
        case .notFound: return .notFound
        case .notRegistered: return registrationFailure.map(EngineAgentNotice.registrationFailed)
        }
    }

    /// Asks the child to restart once idle, without `force`, so no turn is cut: when it exits
    /// the service does not launch it again and connects to the agent's engine.
    private func handOverToAgentIfNeeded() {
        guard runMode == .child, bringUp == nil, handingOver == nil, state.isConnected,
              let child, child.isRunning, let client else { return }
        handingOver = child
        Logger.engine.info("The engine's agent is enabled: the child \(child.pid) restarts when idle and the agent takes over")
        Task { [weak self] in
            do {
                _ = try await client.call(RPCMethods.EngineRestartWhenIdle.self, .init(), timeout: .seconds(10))
            } catch {
                Logger.engine.error("engine.restart_when_idle for the hand-over failed: \(String(describing: error), privacy: .public)")
                // A later refresh tries again, unless the child is already on its way out.
                if child.isRunning, self?.handingOver === child { self?.handingOver = nil }
            }
        }
    }

    private func observeActivation() {
        guard activationObserver == nil else { return }
        activationObserver = NotificationCenter.default.addObserver(
            forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.refreshAgent() }
        }
    }

    // MARK: The app's launch

    /// At launch, even without projects, since Koe needs it. Returns
    /// once the engine is up or failed.
    func prepareAtLaunch() async {
        do {
            _ = try await engine()
        } catch {
            Logger.engine.error("The engine is not available at launch: \(String(describing: error), privacy: .public)")
        }
    }

    // MARK: «Restart the engine now»

    /// `engine.restart_when_idle {force: true}`: the engine cuts what runs and exits with the
    /// restart code; launchd (the agent) or this service (the child) starts it again and the
    /// core reconnects. Only with the engine connected.
    func restartNow() async throws {
        guard !isShutDown, state.isConnected, let client else { throw EngineRPCError.notConnected }
        let child = runMode == .child ? self.child : nil
        restartingOnRequest = child
        Logger.engine.info("Restarting the engine now (asked from the settings)")
        do {
            _ = try await client.call(RPCMethods.EngineRestartWhenIdle.self, .init(force: true),
                                      timeout: .seconds(10))
        } catch {
            if restartingOnRequest === child { restartingOnRequest = nil }
            Logger.engine.error("engine.restart_when_idle {force} failed: \(String(describing: error), privacy: .public)")
            throw error
        }
    }

    // MARK: «Give me the engine»

    /// The connection to the engine, open and authenticated, starting the engine first when
    /// nothing listens on its socket. Throws `EngineServiceError`.
    func engine() async throws(EngineServiceError) -> EngineClient {
        guard !isShutDown, !configuration.refusesEngine else { throw .shutDown }
        observeActivation()
        if let client, state.isConnected { return client }
        let task = bringUp ?? startBringUp(after: nil)
        do {
            return try await task.value
        } catch let error as EngineServiceError {
            throw error
        } catch {
            throw isShutDown ? .shutDown : .start(.connectionFailed(.disconnected(nil)))
        }
    }

    // MARK: «Quit and stop the sessions»

    /// `engine.shutdown`: the engine stops its sessions, its projects' processes and its plan
    /// agents, exits with 0 and does not reopen those sessions when it starts again. Nothing
    /// starts it again until the app asks for it (launchd restarts only a failed agent, and
    /// this service relaunches no engine that stops for good). Returns once the engine is gone,
    /// or after `stopTimeout` when it accepted and is still closing; throws when it refused.
    func stopForGood() async throws {
        guard !isShutDown, state.isConnected, let client else { throw EngineRPCError.notConnected }
        stoppingForGood = true
        let child = runMode == .child ? self.child : nil
        // The listener closes before sessions finish. Remember the process while
        // LOCAL_PEERPID is still available, before asking it to shut down.
        let peer = child == nil ? await EngineSocketProbe.peerPIDOffMain(configuration.socketPath) : nil
        Logger.engine.info("Stopping the engine and its sessions («Quit and stop the sessions»)")
        do {
            _ = try await client.call(RPCMethods.EngineShutdown.self, .init(), timeout: .seconds(10))
        } catch EngineRPCError.connectionLost {
            // The engine went before its answer arrived.
        } catch {
            stoppingForGood = false
            Logger.engine.error("engine.shutdown failed: \(String(describing: error), privacy: .public)")
            throw error
        }
        let timeout = configuration.timing.stopTimeout
        if let child {
            _ = await child.waitForExit(within: timeout)
            return
        }
        let deadline = ContinuousClock.now + timeout
        while ContinuousClock.now < deadline && !Task.isCancelled {
            if let peer {
                if Darwin.kill(peer, 0) == -1 && errno == ESRCH { return }
            } else if !(await EngineSocketProbe.acceptsOffMain(configuration.socketPath)) {
                return
            }
            try? await Task.sleep(for: configuration.timing.readyPollInterval)
        }
    }

    /// Stops the engine the app runs as its child, and closes the connection. For the app
    /// quitting: it blocks until that engine is gone, since nobody would watch it afterwards.
    /// The child is the one this run launched, or one a previous run left behind and this
    /// one adopted (`EngineLeftBehind`). An engine run by launchd (the agent), or by anyone
    /// else, keeps running.
    func shutDown() {
        guard !isShutDown else { return }
        isShutDown = true
        if let activationObserver {
            NotificationCenter.default.removeObserver(activationObserver)
            self.activationObserver = nil
        }
        bringUp?.cancel()
        bringUp = nil
        connectionWatch?.cancel()
        connectionWatch = nil
        if let client {
            Task { await client.disconnect() }
        }
        if let child {
            Logger.engine.info("Stopping the engine child \(child.pid) (the app quits)")
            child.terminateAndWait(grace: configuration.timing.terminateGrace)
        } else if runMode == .child, !configuration.refusesEngine,
                  let pid = EngineSocketProbe.peerPID(configuration.socketPath),
                  EngineLeftBehind.isAppChild(pid) {
            // Read now, not at adoption: the adopted engine may have been replaced since.
            EngineLeftBehind.terminateAndWait(pid, grace: configuration.timing.terminateGrace)
        }
        child = nil
    }

    // MARK: Bring-up

    private func startBringUp(after delay: Duration?) -> Task<EngineClient, Error> {
        let task = Task { [weak self] () async throws -> EngineClient in
            guard let self else { throw EngineServiceError.shutDown }
            defer { self.bringUp = nil }
            return try await self.runBringUp(after: delay)
        }
        bringUp = task
        return task
    }

    private func runBringUp(after delay: Duration?) async throws -> EngineClient {
        if let delay {
            try await Task.sleep(for: delay)
        }
        while true {
            do {
                return try await bringUpEngine()
            } catch let replacement as IncompatibleEngine {
                // The engine is older than the app's protocol; the bundle's binary takes
                // its place once, and this bring-up (which every request waits on) goes on.
                try await replace(replacement)
            }
        }
    }

    private func bringUpEngine() async throws -> EngineClient {
        try checkNotShutDown()
        showStarting(runMode)

        // A child of ours still running (an incompatibility seen on the open connection):
        // connect to it again rather than launching another.
        if let child, child.isRunning, let client = try await connect(mode: .child, child: child) {
            return client
        }

        // With the agent enabled launchd runs the engine and the service only connects.
        // Otherwise (approval pending, no agent in this build, a failed register) a child.
        if resolveAgent() == .enabled {
            return try await bringUpAgent()
        }

        // Adopt before launching: an engine already on the socket (a child a previous
        // run of the app left behind) is used as is.
        if child?.isRunning != true, await EngineSocketProbe.acceptsOffMain(configuration.socketPath) {
            try checkNotShutDown()
            Logger.engine.info("Adopting the engine already on \(self.configuration.socketPath, privacy: .public)")
            if let client = try await connect(mode: .child, child: nil) { return client }
        }

        while true {
            try checkNotShutDown()
            let child = try launchChild()
            showStarting(.child)
            switch try await waitUntilReady(child) {
            case .ready:
                if let client = try await connect(mode: .child, child: child) { return client }
                // The child went away during the handshake: counted below like any exit.
                let status = await child.waitForExit()
                try await afterEarlyExit(child, status)
            case .exited(let status):
                try await afterEarlyExit(child, status)
            }
        }
    }

    /// The agent's engine: launchd starts it (at register, or again after an exit), so the
    /// service waits for its socket and connects, retrying while launchd brings it up (its
    /// throttle can hold a relaunch for 10 s).
    private func bringUpAgent() async throws -> EngineClient {
        showStarting(.agent)
        let deadline = ContinuousClock.now + configuration.timing.readyTimeout
        var requested = false
        var requestedPID: pid_t?
        while true {
            try checkNotShutDown()
            let inTime = ContinuousClock.now < deadline
            if await EngineSocketProbe.acceptsOffMain(configuration.socketPath) {
                try checkNotShutDown()
                if let client = try await connect(mode: .agent, child: nil, retry: inTime) { return client }
            } else if !requested {
                try checkNotShutDown()
                requested = true
                requestedPID = try? await configuration.agent.startOrReregisterIfMissing()
            } else if let pid = requestedPID, Darwin.kill(pid, 0) == -1, errno == ESRCH {
                // launchd can satisfy kickstart with the process still shutting down.
                // SuccessfulExit:false leaves it down. Renew demand once after it exits.
                try checkNotShutDown()
                requestedPID = nil
                _ = try? await configuration.agent.startOrReregisterIfMissing()
            }
            guard inTime else {
                await client?.disconnect()
                throw fail(.socketNotReady(path: configuration.socketPath))
            }
            try await Task.sleep(for: configuration.timing.readyPollInterval)
        }
    }

    /// «Starting», except while the engine is being replaced: that shows «updating» until it
    /// ends in a connection or an error.
    private func showStarting(_ mode: EngineRunMode?) {
        if state != .updating { state = .starting(mode) }
    }

    private nonisolated enum Readiness { case ready, exited(EngineExitStatus) }

    /// The child can be waiting for folder access while its socket is unavailable.
    private func waitUntilReady(_ child: EngineChildProcess) async throws -> Readiness {
        let path = configuration.socketPath
        while true {
            try checkNotShutDown()
            if let status = child.exitStatus { return .exited(status) }
            if await EngineSocketProbe.acceptsOffMain(path) {
                // A stale socket file refuses; an accepting socket could still be another
                // engine's if this child failed to bind, so its exit is checked once more.
                if let status = child.exitStatus { return .exited(status) }
                return .ready
            }
            try await Task.sleep(for: configuration.timing.readyPollInterval)
        }
    }

    /// A child that ended before the app was connected to it: stop on 0, give up after too
    /// many failures in a row, otherwise wait the back-off and let the loop launch again.
    private func afterEarlyExit(_ child: EngineChildProcess, _ status: EngineExitStatus) async throws {
        if self.child === child { self.child = nil }
        if status.isSuccess {
            state = .stopped
            throw EngineServiceError.stopped
        }
        let failures = countFailure(child, status)
        if failures >= configuration.timing.maxConsecutiveFailures {
            throw fail(.exitedRepeatedly(failures: failures, lastExit: status))
        }
        let delay = configuration.timing.relaunchDelay(failure: failures)
        Logger.engine.info("Engine child exited (\(status.description, privacy: .public)) before connecting; relaunch \(failures) in \(String(describing: delay), privacy: .public)")
        try await Task.sleep(for: delay)
    }

    private func countFailure(_ child: EngineChildProcess, _ status: EngineExitStatus) -> Int {
        let uptime = ContinuousClock.now - child.launchedAt
        consecutiveFailures = uptime >= configuration.timing.stableUptime ? 1 : consecutiveFailures + 1
        lastExit = status
        return consecutiveFailures
    }

    private func launchChild() throws -> EngineChildProcess {
        do throws(EngineStartFailure) {
            let child = try EngineChildProcess.launch(
                binary: configuration.binary, arguments: configuration.childArguments,
                environment: configuration.childEnvironment, workingDirectory: configuration.dataDir,
                outputURL: configuration.childOutputURL)
            self.child = child
            launchedPIDs.append(child.pid)
            watch(child)
            return child
        } catch {
            throw fail(error)
        }
    }

    // MARK: Connecting

    /// Opens (or reopens) the connection. Returns nil when the connection dropped and
    /// `child` exited meanwhile, so the caller counts it as the child's failure, or when it
    /// failed and `retry` lets the caller try again.
    private func connect(mode: EngineRunMode, child: EngineChildProcess?,
                         retry: Bool = false) async throws -> EngineClient? {
        let client: EngineClient
        if let existing = self.client {
            client = existing
        } else {
            client = makeClient()
            if let observer = configuration.rpcObserver { await client.setRPCObserver(observer) }
            if let deviceRPCHandler { await deviceRPCHandler.install(on: client) }
            voiceHandoff?.adopt(client)
        }
        var result = await client.connect()
        if result == .connecting {
            // The core's own reconnection was already under way: wait for its outcome.
            for await update in await client.stateUpdates() where update != .connecting {
                result = update
                break
            }
        }
        try checkNotShutDown()

        switch result {
        case .connected(let info):
            runMode = mode
            replacedForIncompatibility = false
            let runInfo = Self.runInfo(mode: mode, info)
            state = .connected(runInfo)
            startConnectionWatch(client)
            restartIfOlderThanBundle(runInfo, client: client)
            return client
        case .unauthenticated:
            await client.disconnect()
            throw fail(.notAuthenticated)
        case .incompatible(let mismatch):
            throw incompatibility(mismatch, mode: mode, child: child)
        case .closed(code: .protocolIncompatible, _):
            // The engine refused the `hello` the core thought compatible: its ranges, read
            // again, tell which side is older.
            throw incompatibility(await closedMismatch(), mode: mode, child: child)
        default:
            if retry { return nil }
            if let child, await child.waitForExit(within: .seconds(1)) != nil {
                return nil
            }
            await client.disconnect()
            throw fail(.connectionFailed(result))
        }
    }

    private func makeClient() -> EngineClient {
        let client = EngineClient(configuration: EngineClientConfiguration(
            transportFactory: EngineUnixTransport.factory(socketPath: configuration.socketPath),
            client: configuration.client,
            capabilities: deviceRPCHandler == nil ? [] : EngineDeviceRPCHandler.capabilities,
            deviceCapabilities: deviceRPCHandler?.deviceCapabilities ?? [],
            protocolRange: configuration.protocolRange,
            timing: configuration.clientTiming,
            pulse: configuration.clientPulse), settings: settings)
        self.client = client
        return client
    }

    private static func runInfo(mode: EngineRunMode, _ info: EngineConnectionInfo) -> EngineRunInfo {
        EngineRunInfo(mode: mode, engineVersion: info.engineAppVersion, engineBuild: info.engine.engineBuild,
                      engineProtocol: EngineProtocolRange(min: Int(info.authStatus.minProtocolVersion),
                                                          max: Int(info.authStatus.protocolVersion)),
                      engineID: info.engineID, bootID: info.bootID)
    }

    // MARK: Versions

    private nonisolated struct VersionPair: Hashable {
        let engine: EngineVersions.Binary
        let bundle: EngineVersions.Binary
    }

    /// Raised inside a bring-up when the engine is older than the app's protocol and has not
    /// been replaced yet: the bring-up replaces it and goes on.
    private struct IncompatibleEngine: Error {
        let mode: EngineRunMode
        let child: EngineChildProcess?
    }

    /// No common protocol line. The app newer: «updating» and the bundle's binary replaces the
    /// engine, once; still none after that: «version error». The app older: «update KoeCode»,
    /// and nothing else (the core does not reconnect on its own).
    private func incompatibility(_ mismatch: EngineProtocolMismatch, mode: EngineRunMode,
                                 child: EngineChildProcess?) -> Error {
        switch EngineVersions.incompatibility(app: mismatch.client, engine: mismatch.engine) {
        case .appOlder:
            Logger.engine.info("Engine protocol \(mismatch.engine.description, privacy: .public) is newer than the app's \(mismatch.client.description, privacy: .public): update the app")
            state = .appTooOld(mismatch)
            return EngineServiceError.appTooOld(mismatch)
        case .engineOlder where !replacedForIncompatibility:
            Logger.engine.info("Engine protocol \(mismatch.engine.description, privacy: .public) is older than the app's \(mismatch.client.description, privacy: .public): updating the engine")
            state = .updating
            return IncompatibleEngine(mode: mode, child: child)
        case .engineOlder:
            Logger.engine.error("Engine protocol \(mismatch.engine.description, privacy: .public) still does not overlap the app's \(mismatch.client.description, privacy: .public) after the update")
            state = .versionMismatch(mismatch)
            return EngineServiceError.versionMismatch(mismatch)
        }
    }

    /// The ranges of an engine that closed with `protocol_incompatible`, from a fresh
    /// `auth_status`. Unknown (0–0, an engine gone meanwhile) counts as an old engine.
    private func closedMismatch() async -> EngineProtocolMismatch {
        let status = await EngineVersions.probeAuthStatus(socketPath: configuration.socketPath)
        let engine = status.map { EngineProtocolRange(min: Int($0.minProtocolVersion), max: Int($0.protocolVersion)) }
        return EngineProtocolMismatch(client: configuration.protocolRange,
                                      engine: engine ?? EngineProtocolRange(min: 0, max: 0),
                                      engineAppVersion: status?.appVersion ?? "")
    }

    /// Makes the bundle's binary take the place of an engine that shares no protocol line with
    /// the app: its own child is stopped and the bring-up launches the configured binary;
    /// launchd restarts the agent's from the plist; an adopted one is stopped by its pid.
    /// Requests meanwhile wait on the bring-up and no second engine is launched.
    private func replace(_ replacement: IncompatibleEngine) async throws {
        replacedForIncompatibility = true
        state = .updating
        let grace = configuration.timing.terminateGrace
        if let child = replacement.child ?? child, child.isRunning {
            Logger.engine.info("Updating the engine: stopping the child \(child.pid)")
            child.signal(SIGTERM)
            if await child.waitForExit(within: grace) == nil {
                child.signal(SIGKILL)
                _ = await child.waitForExit()
            }
            if self.child === child { self.child = nil }
        } else if replacement.mode == .agent {
            Logger.engine.info("Updating the engine: launchd restarts the agent from the bundle")
            do {
                try await configuration.agent.restartRunningEngine()
            } catch {
                Logger.engine.error("Restarting the engine's agent failed: \(String(describing: error), privacy: .public)")
            }
        } else if let pid = await EngineSocketProbe.peerPIDOffMain(configuration.socketPath) {
            Logger.engine.info("Updating the engine: stopping the adopted engine \(pid)")
            await stopAdopted(pid, grace: grace)
        }
        try checkNotShutDown()
    }

    /// SIGTERM, then SIGKILL after the grace, for an engine the app did not launch: gone once
    /// its socket stops accepting (it may not be reaped yet if a test launched it).
    private func stopAdopted(_ pid: pid_t, grace: Duration) async {
        let path = configuration.socketPath
        Darwin.kill(pid, SIGTERM)
        let deadline = ContinuousClock.now + grace
        while ContinuousClock.now < deadline {
            if Darwin.kill(pid, 0) != 0 { return }
            if await !EngineSocketProbe.acceptsOffMain(path) { return }
            try? await Task.sleep(for: configuration.timing.readyPollInterval)
        }
        Darwin.kill(pid, SIGKILL)
    }

    func bundleEngineVersion() async -> EngineVersions.Binary? {
        switch configuration.bundleVersion {
        case .fixed(let version):
            return .init(version: version, build: nil)
        case .probe:
            let probe = bundleVersionProbe ?? {
                let binary = configuration.binary
                let environment = configuration.childEnvironment
                let task = Task {
                    await EngineVersions.probeBundleVersionOffMain(binary: binary, environment: environment)
                }
                bundleVersionProbe = task
                return task
            }()
            return await probe.value
        }
    }

    /// An engine older than the bundle's binary is asked, without `force`, to
    /// restart once idle (launchd or this service then runs the bundle's binary); once per
    /// (engine, bundle) pair in each run, including both build numbers.
    private func restartIfOlderThanBundle(_ info: EngineRunInfo, client: EngineClient) {
        if restartWaitBootID != info.bootID { restartWaitsForIdle = false }
        Task { [weak self] in
            guard let self, let bundle = await self.bundleEngineVersion(), !self.isShutDown,
                  EngineVersions.isEngine(info.engineVersion, olderThan: bundle.version,
                                          runningBuild: info.engineBuild, bundleBuild: bundle.build) else { return }
            let pair = VersionPair(engine: .init(version: info.engineVersion, build: info.engineBuild), bundle: bundle)
            guard self.restartRequestedFor.insert(pair).inserted else { return }
            Logger.engine.info("Engine \(info.engineVersion, privacy: .public) is older than the bundle's \(bundle.version, privacy: .public): restart when idle")
            do {
                let result = try await client.call(RPCMethods.EngineRestartWhenIdle.self, .init(), timeout: .seconds(10))
                if result.outcome == .scheduled { self.restartWaits(bootID: info.bootID) }
            } catch {
                Logger.engine.error("engine.restart_when_idle for the update failed: \(String(describing: error), privacy: .public)")
                // Never sent: the next connection to this engine may ask again.
                if error as? EngineRPCError == .notConnected { self.restartRequestedFor.remove(pair) }
            }
        }
    }

    @ObservationIgnored private var restartWaitBootID: String?

    private func restartWaits(bootID: String?) {
        guard case .connected(let info) = state, info.bootID == bootID else { return }
        restartWaitBootID = bootID
        restartWaitsForIdle = true
    }

    /// Reads from the engine (`engine.update_status`) whether a restart waits for it to be
    /// idle: when the settings show the engine, since another client may have asked for one.
    func refreshRestartWait() async {
        guard !isShutDown, case .connected(let info) = state, let client else { return }
        do {
            let status = try await client.call(RPCMethods.EngineUpdateStatus.self, .init(), timeout: .seconds(5))
            guard case .connected(let now) = state, now.bootID == info.bootID else { return }
            if status.restartRequested == true || status.waitingIdle == true {
                restartWaits(bootID: info.bootID)
            } else {
                restartWaitsForIdle = false
            }
        } catch {
            Logger.engine.error("engine.update_status failed: \(String(describing: error), privacy: .public)")
        }
    }

    // MARK: Watching

    /// Follows the connection once up: a new `welcome` (the core reconnected, maybe to a
    /// relaunched engine) refreshes the state; a drop shows «starting» while it comes back;
    /// the drop of an engine nobody here launched brings one up (no one else would).
    private func startConnectionWatch(_ client: EngineClient) {
        guard connectionWatch == nil else { return }
        connectionWatch = Task { [weak self] in
            for await update in await client.stateUpdates() {
                guard let self, !Task.isCancelled else { return }
                self.connectionChanged(update, client: client)
            }
        }
    }

    private func connectionChanged(_ update: EngineConnectionState, client: EngineClient) {
        guard !isShutDown, !stoppingForGood, bringUp == nil else { return }
        switch update {
        case .connected(let info):
            guard let runMode else { return }
            replacedForIncompatibility = false
            let runInfo = Self.runInfo(mode: runMode, info)
            state = .connected(runInfo)
            restartIfOlderThanBundle(runInfo, client: client)
        case .incompatible, .closed(code: .protocolIncompatible, _):
            // The core reconnected, after a drop, to an engine it cannot speak to (launchd or
            // someone else started another binary): a bring-up sorts it out as a first request
            // would. Only from «starting»: a late copy of the state a bring-up already
            // turned into «update KoeCode» or «version error» must not start another one.
            guard case .starting = state else { return }
            _ = startBringUp(after: nil)
        case .connecting, .unauthenticated:
            break
        case .disconnected(nil):
            break
        case .disconnected, .closed:
            guard state.isConnected else { return }
            state = .starting(runMode)
            if child == nil {
                // An adopted engine or a cleanly exited agent needs our help.
                _ = startBringUp(after: configuration.timing.relaunchDelay(failure: 1))
            }
        }
    }

    /// Relaunches the child when it exits non-zero after the app connected to it.
    private func watch(_ child: EngineChildProcess) {
        Task { [weak self] in
            let status = await child.waitForExit()
            self?.childExited(child, status)
        }
    }

    private func childExited(_ child: EngineChildProcess, _ status: EngineExitStatus) {
        // While a bring-up runs, it handles the exits of the child it launched.
        guard !isShutDown, bringUp == nil, self.child === child else { return }
        self.child = nil
        if stoppingForGood {
            Logger.engine.info("Engine child exited (\(status.description, privacy: .public)): stopped for good")
            state = .stopped
            return
        }
        if handingOver === child, !status.isSuccess {
            handingOver = nil
            consecutiveFailures = 0
            Logger.engine.info("Engine child exited (\(status.description, privacy: .public)) for the hand-over: the agent's engine takes over")
            state = .starting(.agent)
            _ = startBringUp(after: nil)
            return
        }
        if restartingOnRequest === child, !status.isSuccess {
            restartingOnRequest = nil
            consecutiveFailures = 0
            Logger.engine.info("Engine child exited (\(status.description, privacy: .public)) for the restart asked from the settings: launching it again")
            state = .starting(.child)
            _ = startBringUp(after: nil)
            return
        }
        if status.isSuccess {
            Logger.engine.info("Engine child exited 0: stopped, not relaunched")
            state = .stopped
            if let client { Task { await client.disconnect() } }
            return
        }
        let failures = countFailure(child, status)
        if failures >= configuration.timing.maxConsecutiveFailures {
            _ = fail(.exitedRepeatedly(failures: failures, lastExit: status))
            if let client { Task { await client.disconnect() } }
            return
        }
        let delay = configuration.timing.relaunchDelay(failure: failures)
        Logger.engine.info("Engine child exited (\(status.description, privacy: .public)); relaunch \(failures) in \(String(describing: delay), privacy: .public)")
        state = .starting(.child)
        _ = startBringUp(after: delay)
    }

    // MARK: Failing

    private func fail(_ failure: EngineStartFailure) -> EngineServiceError {
        Logger.engine.error("Engine not available: \(String(describing: failure), privacy: .public)")
        state = .failed(failure, logPath: configuration.engineLogURL.path)
        return .start(failure)
    }

    private func checkNotShutDown() throws {
        if isShutDown || Task.isCancelled { throw EngineServiceError.shutDown }
    }
}
