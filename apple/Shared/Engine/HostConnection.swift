// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os
#if canImport(UIKit)
import UIKit
#endif

/// Where a host's connection stands, as the views show it. A
/// failure stays the status while the core retries, so the screen does not
/// flicker between «connecting» and the reason.
enum HostConnectionStatus: Sendable, Equatable {
    case disconnected
    case connecting
    case connected
    /// TLS done with the pinned certificate but the engine does not know this device
    /// (`welcome.authenticated == false`), or a connection in pairing mode.
    case notPaired
    /// A Mac still on the app's old server: its `auth_status` is the old protocol's. Only that
    /// answer says so; a handshake that does not finish in time is the network's, `unreachable`.
    /// The pairing stays in place while the user updates the engine.
    case macNeedsUpdate
    /// `auth_status` with no common protocol line, or a `close` with `protocol_incompatible`:
    /// no reconnection.
    case updateRequired(EngineProtocolMismatch?)
    /// A `close` with `revoked`: no reconnection. What to do with the pairing is up to the
    /// pairing flow.
    case revoked
    /// The Mac's certificate is not the pinned one: refused in TLS, nothing sent.
    case certificateRejected
    /// Nobody answered, or the handshake did not finish in time (the Mac asleep, another
    /// network, a path that stalls…); the core retries.
    case unreachable
    case localStartFailed

    init(_ state: EngineConnectionState) {
        switch state {
        case .disconnected(nil): self = .disconnected
        case .disconnected(.transport(.serverCertificateRejected)), .disconnected(.noCertificate): self = .certificateRejected
        case .disconnected(.legacyHost): self = .macNeedsUpdate
        case .disconnected(.notPaired): self = .notPaired
        case .disconnected(.connectionLost), .disconnected(.keepAliveTimedOut): self = .connecting
        case .disconnected: self = .unreachable
        case .connecting: self = .connecting
        case .incompatible(let mismatch):
            self = mismatch.engine.max < mismatch.client.min ? .macNeedsUpdate : .updateRequired(mismatch)
        case .unauthenticated: self = .notPaired
        case .connected: self = .connected
        case .closed(code: .revoked, _): self = .revoked
        case .closed(code: .protocolIncompatible, _): self = .updateRequired(nil)
        case .closed: self = .connecting
        }
    }

    /// Whether this is the reason of a failure (kept while the core retries).
    var isFailure: Bool {
        switch self {
        case .disconnected, .connecting, .connected: return false
        case .notPaired, .macNeedsUpdate, .updateRequired, .revoked, .certificateRejected, .unreachable, .localStartFailed: return true
        }
    }

    /// The Mac no longer takes this device's pairing as it is: another certificate (its key
    /// could not be handed over), a device it does not know, or one it revoked. The entry is
    /// kept; the views offer to pair again with its host.
    var needsRepairing: Bool {
        switch self {
        case .notPaired, .revoked, .certificateRejected: return true
        default: return false
        }
    }

    /// The line the views show; nil when connected.
    var message: String? {
        switch self {
        case .connected: return nil
        case .disconnected: return L10n.disconnected
        case .connecting: return L10n.connecting
        case .notPaired, .revoked, .certificateRejected: return L10n.hostStatusRepairNeeded
        case .macNeedsUpdate: return L10n.hostStatusMacNeedsUpdate
        case .updateRequired: return L10n.hostStatusUpdateKoecode
        case .localStartFailed: return L10n.engineStateFailed
        case .unreachable: return L10n.hostStatusUnreachable
        }
    }

    /// What the user can do about it, for the views that explain an engine without connection.
    var remedy: String? {
        switch self {
        case .connected, .connecting: return nil
        case .localStartFailed: return L10n.engineRemedyLocalStart
        case .disconnected, .unreachable: return L10n.engineRemedyUnreachable
        case .notPaired, .revoked, .certificateRejected: return L10n.engineRemedyRepair
        case .macNeedsUpdate: return L10n.engineRemedyUpdateEngine
        case .updateRequired: return L10n.engineRemedyUpdateApp
        }
    }

    /// A second line: the protocol ranges for «Update KoeCode», or why the Mac has to be paired
    /// again.
    var detail: String? {
        switch self {
        case .updateRequired(let mismatch?):
            return L10n.engineProtocolMismatch(app: mismatch.client.description, engine: mismatch.engine.description)
        case .notPaired: return L10n.hostStatusNotPaired
        case .revoked: return L10n.hostStatusRevoked
        case .certificateRejected: return L10n.hostStatusCertificateRejected
        default: return nil
        }
    }
}

/// One host (a Mac running the engine) as this device sees it: its own KoeWire core over TCP + mutual TLS, the
/// connection's state for the views, and the engine's data it puts into `AppState` (projects
/// and sessions from the core's mirror). No singleton: each instance has its own core, state
/// and data, and two can live side by side.
@MainActor @Observable
final class HostConnection {
    nonisolated struct Configuration: Sendable {
        var direct: [EngineTCPEndpoint]
        var hasTunnelAddress: @Sendable () -> Bool = { true }
        var identity: EngineDeviceIdentity
        /// `.pinned(engine_certificate)` for a paired Mac.
        var trust: EngineServerTrust
        /// `hello.client`: an iPhone or an iPad, its name, OS and model.
        var client: ClientInfo
        /// `hello.capabilities`: what this client may or may not do.
        var capabilities: [Capability] = HostConnection.clientCapabilities
        /// `hello.device_capabilities`: what this device does for an agent.
        var deviceCapabilities: [DeviceCapability] = HostDeviceRPCs.deviceCapabilities
        var timing = HostConnection.defaultTiming
        var transportTiming = EngineTCPTransport.Timing()
        var connectionTrace: EngineConnectionTrace?
        /// The tunnel to the engine (Tailcat), raced with the direct hosts in the order of
        /// `EngineDialTransport`; nil: the direct hosts only.
        var tunnel: (any EngineTunnel)?
        /// The bridge the loopback tunnels dial while the connection goes through Tailcat, when
        /// it is not `tunnel`'s: the Mac's local engine opens a forward of tunnels of its own
        /// (`remote.forward` with `tunnels`), apart from the KoeWire connection's. Nil: `tunnel`'s
        /// bridge, which takes each tunnel as a flow next to the KoeWire one (the iPhone and the iPad).
        var loopbackTunnelBridge: (any EngineTunnel)?
        /// This device's Tailcat node key for the engine and where its address is kept:
        /// `remote.tailcat` registers the key and refreshes the address. Nil: no `remote.*` call.
        var remoteAccess: HostRemoteAccess?
        /// Called once when the engine revokes this device: removes the engine's Tailcat address
        /// and this device's node key for it, so nothing is left to dial or retry with.
        var forgetRemoteRoute: (@Sendable () -> Void)?
        var expectedEngineID: String?
        /// The loopback tunnels' timing (`tunnelDialer`); the tests shorten it.
        var tunnelTiming = EngineTunnelDialer.Timing()
        /// The addresses the port mirror listens on: both in the app; IPv4 alone in the scenarios,
        /// where the engine's test server holds `[::1]` on the same Mac.
        var loopbackMirrorFamilies = EngineLoopbackMirror.Families.both
        /// Tests can record or replace each TCP candidate, including the bridge.
        var wrapTransport: (@Sendable (EngineTCPTransport) -> any EngineTransport)?
        /// The app's push registrar and the paired entry it files this connection under; nil: this
        /// connection never registers a push channel.
        var push: HostPushRegistration?
        /// Awaited with the device rpcs' handlers, before the first connection may open (the
        /// tests hold a `connect()` there); nil waits for nothing more.
        var holdsHandlerInstall: (@Sendable () async -> Void)?
        /// Makes this connection's own device sinks (the Mac's for a remote engine): their
        /// capabilities are announced instead of `deviceCapabilities`. Nil: the iPhone's and
        /// the iPad's `HostDeviceRPCs`, over `deviceSinks`.
        var makeDeviceSinks: (@MainActor @Sendable (HostDeviceContext) -> any EngineDeviceSinks)?

        init(primary: EngineTCPEndpoint, fallback: EngineTCPEndpoint? = nil, identity: EngineDeviceIdentity,
             trust: EngineServerTrust, client: ClientInfo,
             capabilities: [Capability] = HostConnection.clientCapabilities) {
            self.init(direct: [primary, fallback].compactMap { $0 }, identity: identity, trust: trust,
                      client: client, capabilities: capabilities)
        }

        init(direct: [EngineTCPEndpoint], identity: EngineDeviceIdentity, trust: EngineServerTrust,
             client: ClientInfo, capabilities: [Capability] = HostConnection.clientCapabilities) {
            self.direct = direct
            self.identity = identity
            self.trust = trust
            self.client = client
            self.capabilities = capabilities
        }
    }

    nonisolated static let defaultTiming = EngineClientConfiguration.Timing()

    /// What a device announces, and the Mac to a remote engine: the agent's device tools, which
    /// the engine sends this device (`device_rpc`), and the loopback tunnels to the engine's
    /// computer (`tunnelDialer`, `loopback.ports`: `localhost_tunnel`), which the engine lets in
    /// only while a connection that announced them is up.
    nonisolated static let clientCapabilities: [Capability] = [.deviceRPC, .localhostTunnel, .deflate]

    let configuration: Configuration
    let client: EngineClient
    var settings: EngineConnectionSettings { client.settings }
    /// The engine's sessions, as the core's mirror follows them.
    let sessionList: SessionList
    var sessionMirror: EngineSessionMirror { sessionList.mirror }
    /// The sessions' events, the shown chat and the session actions.
    let sessionFeed: HostSessionFeed

    /// The projects' tasks, knowledge, plans and processes, the same as on the Mac.
    let projectData: EngineProjectData
    // The registries the tabs read: this host's, fed by its core.
    let fileExplorers = EngineFileExplorerRegistry()
    let gitDiffs = EngineGitDiffRegistry()
    let autonomyLog = EngineAutonomyLog()
    /// The agents this host's engine can run (`agents.list`), for «New session» and the names
    /// of its sessions' agents.
    let agentCatalog = EngineAgentCatalog()
    /// The engine's agent settings: which agents «New session» offers and which one it starts
    /// on, the same rules as the Mac's.
    let agentSettings = EngineAgentSettings()
    /// The agent the engine starts a new session on in each project, for the same forms.
    let startingAgents = EngineStartingAgents()
    /// The use of each agent's subscription, for the status bar's line and its warning.
    let subscriptionUsage = EngineSubscriptionUsage()
    private let noticesWorker = EngineMirrorWorker()
    /// The engine's name, followed live with `engine.changed` so a rename shows without
    /// reconnecting.
    let engineName = EngineName()
    /// The terminals' output the views and the overlay read, fed by `terminals`.
    var terminalStreams: TerminalStreamService { terminals.streams }
    /// The terminals subscribed through this host.
    let terminals: HostTerminals
    /// The device rpcs this host answers, shared with the Mac.
    let deviceRPCs: EngineDeviceRPCHandler
    /// What those rpcs do on this device.
    let deviceEffects: HostDeviceRPCs
    /// Voice mode between this device and the others of the host.
    let voice: HostVoiceHandoff
    /// Opens loopback tunnels to this engine's computer, by the way the connection that is up
    /// took (`tunnelRoute`).
    let tunnelDialer: EngineTunnelDialer
    /// The port mirror of this engine for its web preview on an iPhone or iPad, on top of
    /// `tunnelDialer`. It listens only while the preview's views say it is on screen, in the
    /// foreground and on a page of loopback; the connection sets the rest (`apply`).
    let loopbackMirror: EngineLoopbackMirror
    /// The mirror as it last changed, for the preview's error page and its reload.
    private(set) var loopbackMirrorSnapshot = EngineLoopbackMirror.Snapshot()
    /// This engine's previews on screen, which hold its mirror open.
    @ObservationIgnored private var loopbackPreviews = LoopbackPreviewViews()

    /// Where the device rpcs take effect: the system's in the app, doubles in the tests.
    var deviceSinks: HostDeviceSinks? {
        get { deviceEffects.sinks }
        set { deviceEffects.sinks = newValue }
    }

    /// The core's state, as it last changed.
    private(set) var state: EngineConnectionState = .disconnected(nil)
    /// The state for the views; a failure stays while the core retries.
    private(set) var presentation = EnginePresentation()
    var status: HostConnectionStatus { presentation.status }
    @ObservationIgnored var onPresentationChange: ((EngineLiveState, EngineConnectionNotice?) -> Void)?
    @ObservationIgnored private var sampleID = UUID()
    @ObservationIgnored private weak var authenticatedDial: EngineDialTransport?
    /// The handshake of the connection that is up, or of the last one.
    private(set) var info: EngineConnectionInfo?
    /// The engine's projects, as `project.list` and its events say.
    let hostProjects = HostProjects()

    /// The first session list and the first project list both arrived on some connection of
    /// this instance: what it holds stays known through a reconnection.
    private(set) var hasLists = false
    /// The engine's session list arrived on some connection of this instance and is in
    /// `AppState`: before it, a session missing there may just not be listed yet.
    private(set) var hasSessionList = false

    /// What this engine has said about its lists, for the screen with no session open
    /// (`NoSessionPlaceholder`). A failed attempt counts as unreachable while the core retries.
    var listsState: NoSessionPlaceholder.EngineLists {
        #if DEBUG
        // The screenshots' lists are filled without an engine to send them.
        if showsConnectedForScreenshots { return .loaded }
        #endif
        if !isConnected && hasFailedAttempt { return .unreachable }
        return hasLists ? .loaded : .waiting
    }

    private func noteListsLoaded() {
        if !hasLists, sessionMirror.isLoaded, hostProjects.status == .ready { hasLists = true }
    }

    var isConnected: Bool {
        #if DEBUG
        if showsConnectedForScreenshots { return true }
        #endif
        return state.isConnected
    }
    var isConnecting: Bool { state == .connecting }
    var statusMessage: String? { status.message }
    /// The pairing is kept but the Mac has to be paired again.
    var needsRepairing: Bool { status.needsRepairing }
    /// The status line as the views print it: «Conectado» when connected.
    var statusText: String { isConnected ? L10n.connected : (status.message ?? L10n.disconnected) }
    /// A whole attempt failed and the core is retrying: the connection screen offers another Mac.
    var hasFailedAttempt: Bool { status.isFailure }
    /// The host (local or remote) of the connection that is up, or of the last one; a
    /// connection through the tunnel keeps the last direct one.
    private(set) var currentHost: String?
    /// How the connection that is up, or the last one, reaches the engine.
    var connectionPath: EngineConnectionPath? { presentation.route }
    /// The iPhone's list instead of the chat of the shown session (the navigation the views
    /// share).
    var userWantsSessionList = false

    #if DEBUG
    /// Replaying a scene must also allow recovery from a previous refusal.
    func showForScreenshots(_ scene: EnginePresentation) {
        presentation = scene
        showsConnectedForScreenshots = scene.liveState.isConnected
    }

    /// The App Store screenshots show a connected app without opening any connection.
    var showsConnectedForScreenshots = false
    /// The open plans the screenshots show on a project's page, with no engine to read them from.
    var openPlansForScreenshots: [UUID: [ProjectPlanSummary]]?
    /// The agents of «New session» and «New project» in the screenshots, with no engine to read
    /// them from.
    var sessionAgentsForScreenshots: SessionAgents?
    /// Whether the engine of the screenshots announces `localhost_tunnel`, with no `welcome` to
    /// read it from; nil leaves the port mirror to the connection.
    private var loopbackTunnelForScreenshots: Bool?

    /// The web preview's error pages in the screenshots: the port mirror as if the engine had
    /// (or had not) announced `localhost_tunnel` and listed `ports` (nil: no list yet), with no
    /// engine to ask. The preview on screen then decides its page as with a real engine.
    func showLoopbackMirrorForScreenshots(offersTunnel: Bool, ports: [Int64]?) {
        loopbackTunnelForScreenshots = offersTunnel
        updateMirrorConnection(usable: true)
        if let ports { loopbackMirror.applyPortsForScreenshots(ports) }
    }
    #endif

    /// A project's open plans as its page shows them, the one most in need of the user first
    /// (none until they are loaded; `projectData.holdPlans` follows them).
    func openPlans(of projectId: UUID) -> [ProjectPlanSummary] {
        #if DEBUG
        if let plans = openPlansForScreenshots { return plans[projectId] ?? [] }
        #endif
        return projectData.openPlanSummaries(forProject: projectId)
    }

    /// Whether the last `welcome` announced `localhost_tunnel`; false before any: a page of the engine's localhost is never loaded on a guess.
    var offersLoopbackTunnel: Bool { info?.capabilities.contains(.localhostTunnel) == true }

    /// Whether the engine serves `session.move`: an older one does not announce it.
    var offersSessionMove: Bool { info?.capabilities.contains(.sessionMove) == true }

    /// Whether the engine lets this device's loopback tunnels in now: an authenticated
    /// connection is up, and this device is neither revoked nor let go of.
    var tunnelsUsable: Bool {
        state.isConnected && info?.authenticated == true && status != .revoked && !isStopped
    }

    @ObservationIgnored private var learnAddresses: ((String, [DirectAddress]) -> Void)?
    /// Told of each new authenticated handshake (the registry remembers the engine's ids).
    @ObservationIgnored var onAuthenticated: (@MainActor (EngineConnectionInfo) -> Void)?

    /// The app's state this host feeds while it is the active one (one host at a time).
    /// Nil: the host keeps its own data only.
    @ObservationIgnored private weak var appState: AppState?
    @ObservationIgnored private let stateWorker = EngineMirrorWorker()

    @ObservationIgnored private let registryEventsWorker = EngineMirrorWorker()
    @ObservationIgnored private let registryFilesWorker = EngineMirrorWorker()
    @ObservationIgnored private let registryLifecycleWorker = EngineMirrorWorker()
    @ObservationIgnored private let decisionsWorker = EngineMirrorWorker()
    @ObservationIgnored private var followsDecisions = false
    /// The engine's alerts, followed while `onAlerts` is set (`followAlerts`).
    @ObservationIgnored private var alertFeed: EngineAlertFeed?
    /// The engine's alert switches, followed with its alerts into `EngineAlertSwitches.shared`.
    @ObservationIgnored private var alertSwitchesFeed: EngineAlertSwitchesFeed?
    /// The engine's «Lo que te espera», followed with its alerts into `EngineWaitingBoard.shared`.
    @ObservationIgnored private var waitingFeed: EngineWaitingFeed?
    /// Where this engine's alerts go: the app's presenter. Nil: the connection does not follow them
    /// (tests, captures).
    @ObservationIgnored var onAlerts: (@Sendable (EngineAlertList) async -> Void)?
    /// Loads the engine's decisions again after a write the engine refused, or when this
    /// connection starts writing Koe's pause.
    @ObservationIgnored private let decisionReloads = AsyncStream.makeStream(of: Void.self, bufferingPolicy: .bufferingNewest(1))
    @ObservationIgnored private var isStopped = false

    // MARK: Several engines

    /// The engine this connection is for when the device works with several at once
    /// (`HostConnections`): its sessions and projects merge into `AppState` next to the other
    /// engines' instead of replacing them. Nil: the only engine, which owns all of `AppState`.
    @ObservationIgnored var engineId: UUID?
    /// Every session of this engine takes an alias, not only one whose id another engine
    /// already shows. On the Mac the local engine keeps its sessions' plain ids and may start
    /// after a remote one, so a remote engine never takes a plain id (Koe's fixed one included).
    @ObservationIgnored var aliasesEverySession = false
    /// Whether this connection follows its engine's escalations itself. The Mac
    /// keeps one `EngineDecisionSource` per engine instead and turns it off, so each engine's
    /// `decision.list` is followed once.
    @ObservationIgnored var mirrorsDecisions = true
    /// Whether this connection writes what `AppState` holds once for the whole device (Koe's
    /// pause). With several engines only the focused one does, so a background engine never overwrites it.
    @ObservationIgnored var writesDeviceState = true {
        didSet {
            guard writesDeviceState, !oldValue, !isStopped else { return }
            decisionReloads.continuation.yield()
        }
    }
    /// The connection of the engine a session belongs to, when it is another one; asked by
    /// `selectSession` so a session always opens on its own engine.
    @ObservationIgnored var connectionForSession: ((UUID) -> HostConnection?)?
    /// Called when a session of this engine is opened: the device works with this engine now.
    @ObservationIgnored var onSessionOpened: ((HostConnection) -> Void)?
    /// Called with the app's ids of every session the engine lists, each time its loaded list
    /// reaches `AppState`: never before the first list, nor while the engine is not connected.
    @ObservationIgnored var onSessionList: ((Set<UUID>) -> Void)?
    @ObservationIgnored private var currentPairing: (String) -> Bool = { _ in true }
    @ObservationIgnored private let endpoints: HostEndpoints
    /// The device rpcs' handlers go on the core before its first connection.
    @ObservationIgnored private var handlersInstalled: Task<Void, Never>?
    /// The last of the lifecycle's requests (`connectIfNeeded()`, `requestDisconnect()`): the next
    /// one waits for it, so they reach the core in the order they were made.
    @ObservationIgnored private var lastLifecycleRequest: Task<Void, Never>?

    /// What the device handlers and the project data call back into. They are built before every
    /// stored property is set, when no closure may hold `self` yet, so they call through this box,
    /// filled in at the end of `init`. A box, not captured `var`s: those closures are `Sendable`.
    @MainActor
    private final class LateHooks {
        weak var host: HostConnection?
        var knows: (UUID) -> Bool = { _ in false }
        var appSessionID: (String) -> UUID? = { EngineID.app($0) }
        var offersLoopbackTunnel: () -> Bool = { false }
        var engineID: () -> String? = { nil }
        var tunnelsUsable: () -> Bool = { false }
        var setWebView: @MainActor (UUID, WebView) async -> Void = { _, _ in }
        var select: (UUID) -> Void = { _ in }
        var engine: () throws -> EngineClient = { throw HostDetached() }
    }

    /// Where a loopback tunnel goes now: the endpoint of the connection that is up, read at each
    /// dial so a reconnection by another way is followed at once (the host it dialled, or the
    /// Tailcat bridge, which takes the tunnels as flows next to the KoeWire one). Nil while no
    /// authenticated connection is up or its engine does not announce `localhost_tunnel`.
    private nonisolated static func tunnelRoute(_ configuration: Configuration, client: EngineClient,
                                                endpoints: HostEndpoints) -> EngineTunnelDialer.Route {
        let identity = configuration.identity, trust = configuration.trust
        let bridge = tunnelBridge(of: configuration)
        return {
            let state = await client.state
            guard state.isConnected, let info = state.info, info.authenticated else { return nil }
            let endpoint = await tunnelEndpoint(capabilities: info.capabilities, path: endpoints.latestPath,
                                                direct: endpoints.latest?.connectedEndpoint) {
                try? await bridge?.openBridge()
            }
            return endpoint.map {
                EngineTunnelRoute(endpoint: $0, identity: identity, trust: trust, engineLabel: info.engineID)
            }
        }
    }

    /// What the loopback tunnels dial through Tailcat: a bridge of their own when the
    /// configuration has one, never then the KoeWire connection's.
    nonisolated static func tunnelBridge(of configuration: Configuration) -> (any EngineTunnel)? {
        configuration.loopbackTunnelBridge ?? configuration.tunnel
    }

    /// The endpoint a tunnel dials, given the authenticated connection that is up: its `welcome`'s
    /// capabilities, its path and the direct host it reached. Through Tailcat, the bridge's port,
    /// asked only then (the bridge is already open for the KoeWire connection).
    nonisolated static func tunnelEndpoint(capabilities: [Capability], path: EngineConnectionPath?,
                                           direct: EngineTCPEndpoint?,
                                           bridgePort: @Sendable () async -> UInt16?) async -> EngineTCPEndpoint? {
        guard capabilities.contains(.localhostTunnel), let path else { return nil }
        if path.isTailcat {
            return await bridgePort().map { EngineTCPEndpoint(host: "127.0.0.1", port: $0) }
        }
        return direct
    }

    /// The transports of one engine's configuration: each attempt reads the hosts anew from
    /// `endpoints`, so a learned list applies on the next attempt.
    private nonisolated static func transportFactory(_ configuration: Configuration,
                                                     endpoints: HostEndpoints) -> EngineTransportFactory {
        let identity = configuration.identity, trust = configuration.trust
        let transportTiming = configuration.transportTiming
        let wrap = configuration.wrapTransport
        return {
            let tunnel = configuration.hasTunnelAddress() ? configuration.tunnel : nil
            let transport = EngineDialTransport(direct: endpoints.current, tunnel: tunnel,
                                                expectedID: configuration.expectedEngineID) { endpoint in
                let tcp = EngineTCPTransport(primary: endpoint, identity: identity, trust: trust, timing: transportTiming)
                return wrap?(tcp) ?? tcp
            }
            endpoints.latest = transport
            return transport
        }
    }

    init(configuration: Configuration, appState: AppState?, refusal: EngineConnectionState? = nil) {
        self.configuration = configuration
        self.appState = appState
        let endpoints = HostEndpoints(configuration.direct)
        self.endpoints = endpoints
        let factory = Self.transportFactory(configuration, endpoints: endpoints)
        let hooks = LateHooks()
        // The connection's own sinks come before the core: `hello` announces what they do.
        // The dialer is made after the core it reads; the sinks' tunnels go through it then.
        let dialerBox = OSAllocatedUnfairLock<EngineTunnelDialer?>(initialState: nil)
        var context = HostDeviceContext()
        context.engineID = { hooks.engineID() }
        context.offersLoopbackTunnel = { hooks.offersLoopbackTunnel() }
        context.tunnelsUsable = { hooks.tunnelsUsable() }
        context.openTunnel = { port in
            guard let dialer = dialerBox.withLock({ $0 }) else { throw EngineTunnelError.unavailable }
            return try await dialer.open(port: port)
        }
        context.setWebView = { sessionId, webView in await hooks.setWebView(sessionId, webView) }
        let ownSinks = configuration.makeDeviceSinks?(context)
        var core = EngineClientConfiguration(
            transportFactory: factory,
            client: configuration.client,
            capabilities: configuration.capabilities,
            deviceCapabilities: ownSinks.map(\.deviceCapabilities) ?? configuration.deviceCapabilities,
            timing: configuration.timing)
        let tunnel = configuration.tunnel != nil
        let hasAddress = configuration.hasTunnelAddress
        core.hasRoute = { !endpoints.current.isEmpty || (tunnel && hasAddress()) }
        if case .pinned = configuration.trust {
            if let registration = configuration.remoteAccess {
                core.nodeKey = { id in
                    guard let host = hooks.host, !host.isStopped, host.currentPairing(id) else { return nil }
                    return registration.nodeKey()
                }
                core.learnTunnel = { id, address in
                    guard let host = hooks.host, !host.isStopped, host.currentPairing(id) else { return }
                    registration.saveAddress(address)
                    for bridge in [host.configuration.tunnel, host.configuration.loopbackTunnelBridge] {
                        (bridge as? EngineTunnelGate)?.invalidateObsoleteBridge()
                    }
                }
            }
            core.learnAddresses = { id, rows in hooks.host?.learnAddresses?(id, rows) }
        }
        // Capture the authenticated winner before another round can replace it.
        let (updates, sink) = AsyncStream.makeStream(of: ConnectionUpdate.self)
        core.observeConnection = { state, transport in
            let path = (transport as? EngineDialTransport)?.path ?? (transport as? EngineTCPTransport)?.directPath
            sink.yield(.state(state, path, transport as? EngineDialTransport))
        }
        core.trace = configuration.connectionTrace
        core.refreshPath = { sink.yield(.refresh) }
        if let refusal {
            state = refusal
            var initial = EnginePresentation()
            initial.receive(HostConnectionStatus(refusal))
            presentation = initial
        }
        let role: EngineConnectionSettings.Role
        if case .pinned = configuration.trust {
            role = .paired { id in
                guard let host = hooks.host, !host.isStopped else { return false }
                return host.currentPairing(id)
            }
        } else {
            role = .unavailable
        }
        client = EngineClient(configuration: core, refusal: refusal, settings: EngineConnectionSettings(role: role))
        sessionList = SessionList(client: client)
        sessionFeed = sessionList.feed
        sessionFeed.appState = appState
        terminals = sessionList.terminals
        voice = HostVoiceHandoff(client: client)
        let tunnelDialer = EngineTunnelDialer(timing: configuration.tunnelTiming,
                                              route: Self.tunnelRoute(configuration, client: client, endpoints: endpoints))
        self.tunnelDialer = tunnelDialer
        dialerBox.withLock { $0 = tunnelDialer }
        loopbackMirror = EngineLoopbackMirror(families: configuration.loopbackMirrorFamilies,
                                              openTunnel: { try await tunnelDialer.open(port: $0) },
                                              portsFeed: EngineLoopbackMirror.portsFeed(client: client))
        let rpcClient = client
        let setWebView: @MainActor (UUID, WebView) async -> Void = { sessionId, webView in
            do {
                _ = try await rpcClient.call(RPCMethods.SessionSetWebView.self,
                                             .init(sessionID: EngineID.wire(sessionId), webView: webView),
                                             timeout: .seconds(5))
            } catch {
                Logger.engine.info("session.set_web_view failed: \(String(describing: error), privacy: .public)")
            }
        }
        hooks.setWebView = setWebView
        let deviceEffects = HostDeviceRPCs(
            offersLoopbackTunnel: { hooks.offersLoopbackTunnel() },
            setWebView: setWebView,
            selectSession: { hooks.select($0) })
        self.deviceEffects = deviceEffects
        deviceRPCs = EngineDeviceRPCHandler(sinks: ownSinks ?? deviceEffects, knowsSession: { hooks.knows($0) },
                                            appSessionID: { hooks.appSessionID($0) })
        projectData = EngineProjectData(remote: true) { try hooks.engine() }
        fileExplorers.engine = engineProvider
        gitDiffs.engine = engineProvider
        fileExplorers.gitDiffs = gitDiffs
        autonomyLog.engine = engineProvider
        startFollowing(updates)
        // After `startFollowing`: every stored property is set, so the closures may hold self.
        hooks.host = self
        hooks.engine = { [weak self] in
            guard let self, !self.isStopped else { throw HostDetached() }
            return self.client
        }
        projectData.isConnected = { [weak self] in self?.isConnected ?? false }
        projectData.agents = { [weak self] in self?.agentCatalog.list ?? EngineAgentCatalogList() }
        projectData.onProcessesChanged = { [weak self] id in
            guard let self, !self.isStopped, let source = self.projectData.followedProcesses(of: id) else { return }
            self.applyProcesses(source.summaries, to: id)
        }
        autonomyLog.isConnected = { [weak self] in self?.isConnected ?? false }
        hooks.knows = { [weak self] id in self?.knowsSession(id) ?? false }
        hooks.appSessionID = { [weak self] wire in EngineSessionAliases.shared.local(wire, engine: self?.engineId) }
        sessionFeed.engineId = { [weak self] in self?.engineId }
        hooks.offersLoopbackTunnel = { [weak self] in self?.offersLoopbackTunnel ?? false }
        hooks.engineID = { [weak self] in self?.info.flatMap { $0.authenticated ? $0.engineID : nil } }
        hooks.tunnelsUsable = { [weak self] in self?.tunnelsUsable ?? false }
        hooks.select = { [weak self] id in
            guard let self, !self.isStopped else { return }
            self.selectSession(id)
        }
        let deviceRPCs = deviceRPCs
        let hold = configuration.holdsHandlerInstall
        handlersInstalled = Task {
            await deviceRPCs.install(on: rpcClient)
            if let hold { await hold() }
        }
        loopbackMirror.setObserver { [weak self] snapshot in
            // The main queue keeps the snapshots in order.
            DispatchQueue.main.async {
                MainActor.assumeIsolated { self?.loopbackMirrorSnapshot = snapshot }
            }
        }
        // The engine closed a terminal (`terminal.closed`): its view goes back.
        terminals.onClosed = { [weak self] key in
            guard let self, !self.isStopped else { return }
            self.appState?.forcedTerminalClose = AppState.TerminalCloseEvent(sessionId: key.sessionId, slot: key.slot)
        }
        terminals.onPasteFailed = { [weak self] problem in
            guard let self, !self.isStopped, let engine = self.info else { return }
            EngineNotices.shared.showFailure(problem, engineID: engine.engineID, engineName: engine.engine.engineName)
        }
    }

    /// The engine welcomed this app at least once: until then it shows nothing that is the engine's.
    var hasWelcomed: Bool {
        #if DEBUG
        if showsConnectedForScreenshots { return true }
        #endif
        return info != nil
    }

    /// How the registries and the forms reach the engine.
    var engineProvider: EngineClientProvider {
        let client = client
        return { [weak self] in
            // A host let go of serves nothing more: its registries cannot load its data again.
            guard let self, !self.isStopped else { throw HostDetached() }
            return client
        }
    }

    // MARK: ActionDispatcher

    /// Sends the events of the engine's sessions through `dispatcher` (state, voice, session
    /// FSM) and its session callbacks to the engine: prompt, permission, question and cancel,
    /// one rpc each.
    /// Only this engine's session events reach the dispatcher (its state machines and the
    /// notifications); what the user does goes elsewhere. With several engines every one's
    /// events come in, while the user's actions go to the engine of their session.
    func attachEvents(to dispatcher: ActionDispatcher) {
        sessionFeed.dispatcher = dispatcher
    }

    func attach(dispatcher: ActionDispatcher) {
        attachEvents(to: dispatcher)
        dispatcher.onTranscriptionReady = { [weak self] text, isVoice in
            self?.sendPrompt(text, isVoice: isVoice)
        }
        dispatcher.onRespondPermission = { [weak self] sessionId, granted, always in
            self?.respondPermission(sessionId: sessionId, granted: granted, always: always)
        }
        dispatcher.onRespondPermissionOption = { [weak self] sessionId, granted, always, optionId in
            self?.respondPermission(sessionId: sessionId, granted: granted, always: always, optionId: optionId)
        }
        dispatcher.onAnswerAskUserQuestion = { [weak self] sessionId, questionIndex, optionIndex in
            self?.answerQuestion(sessionId: sessionId, questionIndex: questionIndex, optionIndex: optionIndex)
        }
        dispatcher.onCancelExecution = { [weak self] sessionId in
            self?.cancelExecution(sessionId: sessionId)
        }
        dispatcher.onRetryPrompt = { [weak self] sessionId, messageId in
            self?.retryPrompt(messageId, in: sessionId)
        }
    }

    // MARK: Session actions

    /// A prompt for the shown session; returns its message id (nil with no session shown).
    @discardableResult
    func sendPrompt(_ text: String, isVoice: Bool, images: [PromptImage] = []) -> String? {
        if let sessionId = appState?.activeSessionId, let owner = otherOwner(of: sessionId) {
            return owner.sendPrompt(text, isVoice: isVoice, images: images)
        }
        return sessionFeed.sendPrompt(text, isVoice: isVoice, images: images)
    }

    /// A prompt for a given session, on its own engine.
    @discardableResult
    func sendPrompt(_ text: String, to sessionId: UUID, isVoice: Bool, images: [PromptImage] = []) -> String? {
        if let owner = otherOwner(of: sessionId) {
            return owner.sendPrompt(text, to: sessionId, isVoice: isVoice, images: images)
        }
        return sessionFeed.sendPrompt(text, to: sessionId, isVoice: isVoice, images: images)
    }

    /// «Reintentar» of a prompt not sent, on its session's own engine.
    @discardableResult
    func retryPrompt(_ messageId: String, in sessionId: UUID) -> Bool {
        if let owner = otherOwner(of: sessionId) {
            return owner.retryPrompt(messageId, in: sessionId)
        }
        return sessionFeed.retryPrompt(messageId, in: sessionId)
    }

    func respondPermission(sessionId: UUID, granted: Bool, always: Bool, optionId: String? = nil) {
        if let owner = otherOwner(of: sessionId) {
            return owner.respondPermission(sessionId: sessionId, granted: granted, always: always, optionId: optionId)
        }
        sessionFeed.respondPermission(sessionId: sessionId, granted: granted, always: always, optionId: optionId)
    }

    func answerQuestion(sessionId: UUID, questionIndex: Int, optionIndex: Int) {
        if let owner = otherOwner(of: sessionId) {
            return owner.answerQuestion(sessionId: sessionId, questionIndex: questionIndex, optionIndex: optionIndex)
        }
        sessionFeed.answerQuestion(sessionId: sessionId, questionIndex: questionIndex, optionIndex: optionIndex)
    }

    func cancelExecution(sessionId: UUID) {
        if let owner = otherOwner(of: sessionId) { return owner.cancelExecution(sessionId: sessionId) }
        sessionFeed.cancel(sessionId: sessionId)
    }

    /// «Approve the plan and go on» from the chat's plan-mode card, on the session's own
    /// engine, with its agent's default mode from that engine's catalogue.
    func approvePlan(sessionId: UUID) async {
        if let owner = otherOwner(of: sessionId) { return await owner.approvePlan(sessionId: sessionId) }
        let agent = appState?.sessions[sessionId]?.agent
        let agentDefault = agent.flatMap { PlanApproval.agentDefault(of: $0, in: agentCatalog.list) }
        await sessionFeed.approvePlan(sessionId: sessionId, agentDefault: agentDefault)
    }

    /// The connection of another engine when the session is that engine's. With several
    /// engines the views act through the focused connection, which may not be the session's
    /// (Settings moved the focus, a notification of a background engine): every session action
    /// goes on to the session's own engine instead of reaching one that does not know it.
    private func otherOwner(of sessionId: UUID) -> HostConnection? {
        guard let owner = connectionForSession?(sessionId), owner !== self else { return nil }
        return owner
    }

    /// Shows a session: its chat is the one watched and loaded.
    func selectSession(_ sessionId: UUID) {
        if let owner = connectionForSession?(sessionId), owner !== self {
            owner.selectSession(sessionId)
            return
        }
        onSessionOpened?(self)
        userWantsSessionList = false
        appState?.activeSessionId = sessionId
        if appState?.sessions[sessionId]?.agentFinishedWhileAway == true {
            appState?.sessions[sessionId]?.agentFinishedWhileAway = false
        }
    }

    /// Closes a session; the screen moves to another running one, or back to the list.
    func closeSession(_ sessionId: UUID) {
        if let owner = otherOwner(of: sessionId) { return owner.closeSession(sessionId) }
        sessionFeed.closeSession(sessionId)
        if appState?.activeSessionId == nil { userWantsSessionList = true }
    }

    func clearSession(_ sessionId: UUID) {
        if let owner = otherOwner(of: sessionId) { return owner.clearSession(sessionId) }
        sessionFeed.clearSession(sessionId)
    }

    /// The user asked for the agent's terminal of a session (its button, «Ver terminal», the
    /// iPad's chat/terminal switch): the one action that starts a stopped session. `session.start` goes out and
    /// the view's `terminal.subscribe` waits for its answer; a session that runs sends nothing.
    /// When the engine cannot start it, the chat says why and `forcedTerminalClose` takes the
    /// view back to it. Nothing is queued while disconnected.
    func openAgentTerminal(_ sessionId: UUID) {
        if let owner = otherOwner(of: sessionId) { return owner.openAgentTerminal(sessionId) }
        guard !isStopped, state.isConnected, !terminals.isStarting(sessionId),
              let session = sessionMirror.sessions[EngineID.wire(sessionId)],
              !session.isRunning else { return }
        startForAgentTerminal(sessionId)
    }

    /// `session.start`, then the agent terminal's subscribe. Apart from `openAgentTerminal` for
    /// the tests: a session another device started meanwhile answers `conflict`, which counts
    /// as started.
    func startForAgentTerminal(_ sessionId: UUID) {
        guard let start = sessionList.startForTerminal(sessionId) else { return }
        Task { [weak self] in
            let started = await start.value
            guard let self, !self.isStopped else { return }
            if !started {
                self.appState?.forcedTerminalClose = AppState.TerminalCloseEvent(sessionId: sessionId,
                                                                                 slot: .agent)
            }
        }
    }

    /// The engine's agents as the forms that start sessions need them (`SessionAgentForm`).
    var sessionAgents: SessionAgents {
        #if DEBUG
        if let sessionAgentsForScreenshots { return sessionAgentsForScreenshots }
        #endif
        return SessionAgents(catalog: agentCatalog.list, settings: agentSettings.settings,
                             starting: startingAgents.list)
    }

    /// `session.create` in one of the engine's projects, then shows the new session. `agent`
    /// is the one «New session» chose, with its model (nil: the engine picks both, the
    /// project's or its defaults). The engine picks the
    /// folder (the project's) and the permission mode (the agent's, from its settings); this
    /// device has no mode of its own to send. `id` is the form's (`CreationID`). Throws what the
    /// engine answered.
    @discardableResult
    func createSession(id: UUID = UUID(), projectId: UUID, name: String?, agent: AgentChoice?,
                       model: String? = nil) async throws -> UUID {
        guard !isStopped else { throw HostDetached() }
        let request = EngineSessionCreate(kind: .agent, agent: agent, model: model)
        let session = try await request.create(on: client, id: id, projectId: projectId, name: name?.trimmedNonBlank)
        guard !isStopped else { throw HostDetached() }
        sessionMirror.adopt(session)
        guard let id = appSessionId(wire: session.id) else {
            throw EngineRPCError.invalidResult("session id \(session.id)")
        }
        if !isStopped { selectSession(id) }
        return id
    }

    /// `project.create` for a folder of the engine's machine (absolute, or relative to its home;
    /// created if missing), with its main session: `mainSession`, by default the one «New
    /// project» asks for (`ProjectMainSession.newProject`: at that folder, started). Throws what
    /// the engine answered, with nothing created.
    /// `agent` and `model` are the project's own, when they were chosen; `id` is its draft's.
    func createProject(id: UUID = UUID(), name: String, folder: String, color: String? = nil, icon: String? = nil,
                       agent: String? = nil, model: String? = nil,
                       mainSession: ProjectMainSession = .newProject) async throws -> (project: UUID, mainSession: UUID) {
        guard !isStopped else { throw HostDetached() }
        let result = try await hostProjects.create(id: id, name: name, folder: folder, color: color, icon: icon,
                                                   agent: agent, model: model, mainSession: mainSession)
        guard let id = EngineID.app(result.project.id) else {
            throw EngineRPCError.invalidResult("project id \(result.project.id)")
        }
        guard let session = EngineSessionAliases.shared.local(result.session.id, engine: engineId) else {
            throw EngineRPCError.invalidResult("session id \(result.session.id)")
        }
        return (id, session)
    }

    /// «New session» in a project chosen there that the engine does not have yet: one
    /// `project.create` whose main session is the form's (`name` only when typed, `agent` and
    /// `model` as `createSession` sends them), which the engine starts; then the project's picture, and the
    /// session shows as `createSession`'s does. No `session.create` and no `project.update`.
    /// Throws the engine's refusal, with nothing created. A picture the engine refuses leaves
    /// the project and its session made: `pictureRefused` says so.
    func createProject(_ draft: ProjectDraft, sessionName: String?, agent: AgentChoice?,
                       model: String? = nil) async throws -> (session: UUID, pictureRefused: Bool) {
        let mainSession = EngineSessionCreate(kind: .agent, agent: agent, model: model)
            .mainSession(name: sessionName, cwd: nil)
        let created = try await createProject(id: draft.id, name: draft.name, folder: draft.rootDirectory, color: draft.color,
                                              icon: draft.icon, agent: draft.agent, model: draft.model,
                                              mainSession: mainSession)
        var pictureRefused = false
        if let picture = draft.picture {
            do {
                try await setProjectImage(created.project, data: picture)
            } catch {
                Logger.engine.error("project.set_image failed: \(String(describing: error), privacy: .public)")
                pictureRefused = true
            }
        }
        if !isStopped { selectSession(created.mainSession) }
        return (created.mainSession, pictureRefused)
    }

    /// Koe on this engine (`koe.ensure`): the one it has, or a new one in the engine's default
    /// folder when it has none). The mobile band uses this before Koe's row arrives.
    static func ensureKoe(on client: EngineClient, path: String? = nil) async throws -> KoeEnsureResult {
        try await client.call(RPCMethods.KoeEnsure.self, .init(path: path))
    }

    func ensureKoe() async throws -> UUID {
        guard !isStopped else { throw HostDetached() }
        let result = try await Self.ensureKoe(on: client)
        guard let id = EngineSessionAliases.shared.local(result.session.id, engine: engineId) else {
            throw EngineRPCError.invalidResult("session id \(result.session.id)")
        }
        return id
    }

    func renameSession(_ id: UUID, to name: String) async throws {
        if let owner = otherOwner(of: id) { return try await owner.renameSession(id, to: name) }
        guard !isStopped else { throw HostDetached() }
        try await EngineSessionCommands(sessionId: id).rename(name).run(on: client)
    }

    /// The session to another project of its engine, or to none (`session.move`).
    func moveSession(_ id: UUID, toProject projectId: UUID?) async throws {
        if let owner = otherOwner(of: id) { return try await owner.moveSession(id, toProject: projectId) }
        guard !isStopped else { throw HostDetached() }
        try await EngineSessionCommands(sessionId: id).move(to: projectId).run(on: client)
    }

    /// A project's picture (`project.set_image`): a PNG, JPEG or GIF.
    func setProjectImage(_ projectId: UUID, data: Data) async throws {
        guard !isStopped else { throw HostDetached() }
        try await hostProjects.setImage(projectId, data: data)
    }

    /// `session.delete`, waiting for the engine's answer so a refusal can be shown as on the
    /// Mac («Could not delete the session…»). The screen goes back to the list once deleted.
    func deleteSessionConfirmed(_ sessionId: UUID) async throws {
        if let owner = otherOwner(of: sessionId) { return try await owner.deleteSessionConfirmed(sessionId) }
        guard !isStopped else { throw HostDetached() }
        try await EngineSessionCommands(sessionId: sessionId).delete.run(on: client)
        guard !isStopped, appState?.activeSessionId == sessionId else { return }
        appState?.activeSessionId = nil
        userWantsSessionList = true
    }

    /// «Koe, look after it» (`koe` true) or «I'll look after it»: `session.set_koe_footprint`
    /// on the session's own engine. The fox changes with the `session.patch` that confirms it;
    /// a refusal is thrown for the menu to say why.
    func setKoeFootprint(_ sessionId: UUID, koe: Bool) async throws {
        if let owner = otherOwner(of: sessionId) { return try await owner.setKoeFootprint(sessionId, koe: koe) }
        guard !isStopped else { throw HostDetached() }
        try await EngineSessionCommands(sessionId: sessionId).setKoeFootprint(koe: koe).run(on: client)
    }

    /// `session.start` from the list's menu: the session runs, its agent resumes, and nothing
    /// opens. A failure is said in the session's chat, as when its terminal starts it.
    func startSession(_ sessionId: UUID) {
        if let owner = otherOwner(of: sessionId) { return owner.startSession(sessionId) }
        Task { [sessionFeed] in _ = await sessionFeed.startSession(sessionId) }
    }

    /// Deletes a session; the screen goes back to the list.
    func deleteSession(_ sessionId: UUID) {
        if let owner = otherOwner(of: sessionId) { return owner.deleteSession(sessionId) }
        sessionFeed.deleteSession(sessionId)
        userWantsSessionList = true
    }

    /// The web preview of a session closed here: `session.set_web_view` with none, so the
    /// other devices close it too.
    func closeWebView(sessionId: UUID) {
        if let owner = otherOwner(of: sessionId) { return owner.closeWebView(sessionId: sessionId) }
        guard isConnected else { return }
        call("session.set_web_view") { client in
            _ = try await client.call(RPCMethods.SessionSetWebView.self, .init(sessionID: EngineID.wire(sessionId)))
        }
    }

    /// The project's context as typed (the engine cleans it); the project's next `project.upsert`
    /// is the confirmation.
    func setProjectContext(_ context: String, for projectId: UUID) {
        guard isConnected else { return }
        call("project.set_context") { [hostProjects] _ in
            try await hostProjects.setContext(projectId, context: context)
        }
    }

    private func call(_ what: String, _ work: @escaping @Sendable (EngineClient) async throws -> Void) {
        let client = client
        Task {
            do {
                try await work(client)
            } catch {
                Logger.engine.info("\(what, privacy: .public) failed: \(String(describing: error), privacy: .public)")
            }
        }
    }

    /// Whether a device rpc's session is one of this host's (a host let go of knows none).
    private func knowsSession(_ id: UUID) -> Bool {
        guard !isStopped else { return false }
        // Only this engine's own sessions, under the app id this engine's session has: an id
        // of another engine's session, or of the local engine's, never passes, even when the
        // engines share `AppState` and a session with the same plain id.
        let wire = EngineID.wire(id)
        guard sessionMirror.sessions[wire] != nil else { return false }
        return EngineSessionAliases.shared.local(wire, engine: engineId) == id
    }

    // MARK: Connecting

    /// Opens the connection (the core then keeps it up by itself) and returns the state the
    /// first attempt ended in.
    @discardableResult
    func connect() async -> EngineConnectionState {
        guard !isStopped else { return state }
        await handlersInstalled?.value
        // `stop()` may have come during the wait: connecting now would leave a client nobody
        // stops, reconnecting with the old pin for ever.
        guard !isStopped else { return state }
        let result = await client.connect()
        await catchUp(with: result)
        return result
    }

    /// Connects unless connected or connecting: the entry for the app's lifecycle (start,
    /// back to the foreground, a retry), which may fire several times at once. The core decides,
    /// on its own state (`EngineClient.connectIfNeeded`), never on `state` here, which follows it
    /// a moment later: a disconnection still landing would make that copy say «connected». It
    /// goes in order with the lifecycle's disconnections (`requestDisconnect()`). A wait between
    /// retries is cut short. Only a manual attempt can restart after a refusal.
    func connectIfNeeded(manual: Bool = false, request: EngineConnectionTrace.Request = .lifecycle) {
        guard !isStopped else { return }
        let client = client
        inLifecycleOrder { [weak self] in
            await self?.handlersInstalled?.value
            // `stop()` may have come during the wait (see `connect()`).
            guard let self, !self.isStopped else { return }
            await client.connectIfNeeded(manual: manual, request: request)
        }
    }

    func wake() {
        inLifecycleOrder { [weak self] in
            guard let self, !self.isStopped else { return }
            await self.client.wake()
        }
    }

    func networkChanged() {
        inLifecycleOrder { [weak self] in
            guard let self, !self.isStopped else { return }
            await self.client.networkChanged()
        }
    }

    var directEndpoints: [EngineTCPEndpoint] { endpoints.current }

    func setEndpoints(primary: EngineTCPEndpoint, fallback: EngineTCPEndpoint?, reconnect: Bool) {
        setEndpoints([primary, fallback].compactMap { $0 }, reconnect: reconnect)
    }

    /// Learning replaces the next attempt's snapshot without interrupting the winner.
    func setEndpoints(_ direct: [EngineTCPEndpoint], reconnect: Bool) {
        guard endpoints.current != direct else {
            if reconnect { connectIfNeeded() }
            return
        }
        endpoints.current = direct
        guard reconnect, !isStopped else { return }
        requestDisconnect(cause: .routeReplaced)
        connectIfNeeded(request: .routeReplaced)
    }

    /// Closes the connection and stops reconnecting until `connect()`, in order with the
    /// lifecycle's other requests from the moment of the call: the app's background calls it,
    /// and a foreground right after it (its `connectIfNeeded()`) comes after it, whenever each
    /// one reaches the core. Returns the request, which ends once the core has disconnected.
    @discardableResult
    func requestDisconnect(cause: EngineConnectionTrace.Cause = .user) -> Task<Void, Never> {
        let client = client
        return inLifecycleOrder { await client.disconnect(cause: cause) }
    }

    /// Closes the connection and stops reconnecting until `connect()`.
    func disconnect() async {
        await requestDisconnect().value
        await catchUp(with: await client.state)
    }

    /// Runs `request` after every lifecycle request made before it. Each one returns as soon as
    /// the core took it (the core's `connectIfNeeded()` does not wait for the attempt), so none
    /// holds the next for long.
    @discardableResult
    private func inLifecycleOrder(_ request: @escaping @MainActor () async -> Void) -> Task<Void, Never> {
        let previous = lastLifecycleRequest
        let task = Task { @MainActor in
            await previous?.value
            await request()
        }
        lastLifecycleRequest = task
        return task
    }

    /// The core's states reach `state` through one ordered follower only (no older state can
    /// overwrite a newer one); a caller that just changed the connection waits for it to show.
    private func catchUp(with target: EngineConnectionState) async {
        let deadline = ContinuousClock.now + .seconds(1)
        while state != target, ContinuousClock.now < deadline {
            guard await client.state == target else { return }
            try? await Task.sleep(for: .milliseconds(2))
        }
    }

    /// Lets go of the host for good: no more connections, the followers stop, and what it put
    /// into `AppState` is no longer updated.
    func stop() async {
        detach()
        await client.shutDown()
        stateWorker.cancel()
        resetRegistries()
    }

    /// The synchronous half of `stop()`: from here on nothing of this host reaches `AppState`
    /// or the dispatcher, and its registries are empty, so the next host's data can come in
    /// at once. The connection itself closes with `stop()`.
    func detach() {
        guard !isStopped else { return }
        isStopped = true
        // The follower ignores all subsequent updates, including shutdown.
        // Permanent removal also ends the presentation kept during suspension.
        state = .disconnected(nil)
        presentation = EnginePresentation()
        authenticatedDial = nil
        hostProjects.stop()
        agentCatalog.stop()
        agentSettings.stop()
        startingAgents.stop()
        subscriptionUsage.stop()
        noticesWorker.cancel()
        engineName.stop()
        registryEventsWorker.cancel()
        registryFilesWorker.cancel()
        registryLifecycleWorker.cancel()
        decisionsWorker.cancel()
        decisions = []
        alertFeed?.stop()
        alertFeed = nil
        alertSwitchesFeed?.stop()
        alertSwitchesFeed = nil
        waitingFeed?.stop()
        waitingFeed = nil
        sessionList.stop()
        sessionFeed.dispatcher = nil
        voice.stop()
        loopbackMirror.close()
        deviceEffects.reset()
        if let push = configuration.push {
            let client = client
            Task { await push.registrar.disconnected(client, hostID: push.hostID) }
        }
        resetRegistries()
        appState = nil
        sessionFeed.appState = nil
    }

    /// The user forgets this host: while connected, `device.unpair` (which also drops this device's
    /// push channel on the engine), waiting at most `deadline` for it, whatever it answers; and then
    /// the host stops for good, without reconnecting.
    func unpair(deadline: Duration = .seconds(3)) async {
        if isConnected, !isStopped {
            let client = client
            let call = Task {
                do {
                    _ = try await client.call(RPCMethods.DeviceUnpair.self, .init())
                } catch {
                    Logger.engine.info("device.unpair failed: \(String(describing: error), privacy: .public)")
                }
            }
            let timer = Task {
                try? await Task.sleep(for: deadline)
                call.cancel()
            }
            await call.value
            timer.cancel()
        }
        await stop()
    }

    /// What the registries hold belonged to this host.
    private func resetRegistries() {
        projectData.reset()
        fileExplorers.reset()
        gitDiffs.reset()
        autonomyLog.reset()
    }

    // MARK: Following

    /// The followers run off the main thread; their workers cancel them when the host goes
    /// away, so nothing outlives it.
    private enum ConnectionUpdate: Sendable {
        case state(EngineConnectionState?, EngineConnectionPath?, EngineDialTransport?)
        case refresh
    }

    private func startFollowing(_ updates: AsyncStream<ConnectionUpdate>) {
        let client = client
        stateWorker.start { [weak self] in
            for await update in updates {
                guard let self else { return }
                await self.apply(update)
            }
        }
        agentCatalog.start(engine: { client })
        agentSettings.start(engine: { client })
        startingAgents.start(engine: { client })
        subscriptionUsage.start(engine: { client })
        noticesWorker.start { await EngineNotices.shared.follow(client) }
        engineName.start(engine: { client })
        hostProjects.onChange = { [weak self] in
            self?.syncProjects()
            self?.noteListsLoaded()
        }
        hostProjects.onStatus = { [weak self] in self?.noteListsLoaded() }
        hostProjects.start(client)
        registryEventsWorker.start { [weak self] in
            for await event in await client.events(Self.registryEventTypes) {
                await self?.receiveRegistryEvent(event)
            }
        }
        registryFilesWorker.start { [weak self] in
            for await message in await client.streams([.filesChanged]) {
                await self?.receiveFilesChanged(message)
            }
        }
        registryLifecycleWorker.start { [weak self] in
            for await event in await client.lifecycle() {
                await self?.receiveRegistryLifecycle(event)
            }
        }
        observeSessionMirror()
        sessionFeed.start()
        observeShownSession()
    }

    /// The chat watched is the one on screen: follows `AppState.activeSessionId`.
    private func observeShownSession() {
        guard let appState else { return }
        let shown = withObservationTracking { () -> UUID? in
            guard let active = appState.activeSessionId else { return nil }
            // Only the owning mirror can fill this history, even when wire ids coincide.
            if let engineId, appState.sessionEngines[active] != engineId { return nil }
            return active
        } onChange: { [weak self] in
            Task { @MainActor [weak self] in
                guard let self, !self.isStopped else { return }
                self.observeShownSession()
            }
        }
        sessionFeed.show(shown)
    }

    /// The events the registries without a list of their own follow.
    private nonisolated static let registryEventTypes: Set<KoeWire.MessageType> = [.gitChanged]

    private func receiveRegistryEvent(_ event: EngineEvent) {
        guard !isStopped else { return }
        switch event.message {
        case .gitChanged(let changed): gitDiffs.handleEngineGitChanged(changed, engine: engineId)
        default: break
        }
    }

    private func receiveFilesChanged(_ message: Message) {
        guard !isStopped, case .filesChanged(let changed) = message else { return }
        fileExplorers.handleEngineFilesChanged(changed, engine: engineId)
    }

    /// A new connection (or a gap in the events): what the registries follow by themselves
    /// is asked for again.
    private func receiveRegistryLifecycle(_ event: EngineLifecycleEvent) {
        guard !isStopped else { return }
        switch event {
        case .connected(let info) where info.authenticated:
            gitDiffs.engineReconnected()
            fileExplorers.engineReconnected(info)
            endAgentTerminalChoices()
        case .disconnected:
            endAgentTerminalChoices()
        case .reloadNeeded, .connected:
            break
        }
    }

    /// The user made `sessionId` the session on this device's screen (`AppState.openView`): only
    /// over a connection open now.
    func showSession(_ sessionId: UUID) {
        guard !isStopped, isConnected else { return }
        appState?.openView(of: sessionId, on: client)
    }

    /// The connection changed: a Chat/Terminal choice the engine did not confirm went with it
    /// (`ObservedSession.endAgentTerminalChoice`).
    private func endAgentTerminalChoices() {
        guard let appState else { return }
        let ids = sessionMirror.sessions.values.compactMap { EngineSessionAliases.shared.local($0.id, engine: engineId) }
        appState.endAgentTerminalChoices(of: ids)
    }

    /// Each authenticated connection tells the push registrar, which registers this device's channel
    /// with an engine that pushes through the relay (`push_relay`).
    private func registerPush(_ info: EngineConnectionInfo) {
        guard let push = configuration.push else { return }
        let client = client
        let engineID = info.engineID, name = info.engine.engineName
        let offersRelay = info.capabilities.contains(.pushRelay)
        Task {
            await push.registrar.connected(client, hostID: push.hostID, engineID: engineID, engineName: name,
                                           offersRelay: offersRelay)
        }
    }

    private func apply(_ update: ConnectionUpdate) {
        guard !isStopped else { return }
        guard case .state(let next, let path, let dial) = update else { refreshConnectionPath(); return }
        sampleID = UUID()
        let previous = presentation.status
        defer { presentation.notifyChange(from: previous, to: onPresentationChange) }
        guard let newState = next else { presentation.abandon(); return }
        authenticatedDial = newState.isConnected ? dial : nil
        if state != newState { state = newState }
        if newState.info != nil,
           let host = endpoints.latest?.connectedEndpoint?.host, currentHost != host {
            currentHost = host
        }
        if let newInfo = newState.info, info != newInfo {
            info = newInfo
            startFollowingAppState()
            if newInfo.authenticated, !isStopped {
                onAuthenticated?(newInfo)
                registerPush(newInfo)
            }
        }
        let derived = HostConnectionStatus(newState)
        // Revoked: the core does not reconnect, and no tunnel nor bridge stays open meanwhile.
        if derived == .revoked, status != .revoked {
            if let tunnel = configuration.tunnel { Task { await tunnel.close() } }
            if let bridge = configuration.loopbackTunnelBridge { Task { await bridge.close() } }
            configuration.forgetRemoteRoute?()
        }
        presentation.receive(derived, path: path)
        // A bound socket alone cannot serve the preview during a reconnect.
        updateMirrorConnection(usable: derived != .revoked && !isStopped)
        if newState.isConnected { refreshConnectionPath() }
    }

    /// Keep the last confirmed sample through a cut. A delayed result from an old
    /// bridge or an earlier page visit cannot overwrite a more recent sample.
    func refreshConnectionPath() {
        guard !isStopped, let dial = authenticatedDial, endpoints.latest === dial else { return }
        let id = UUID()
        sampleID = id
        Task { [weak self] in
            guard let path = await dial.currentPath(), let self, !self.isStopped,
                  self.sampleID == id, self.endpoints.latest === dial, self.state.isConnected,
                  path != self.presentation.route else { return }
            self.presentation.receive(.connected, path: path)
        }
    }

    func restorePresentation(_ previous: EnginePresentation) {
        let refusal = status
        presentation = previous
        if refusal.isFailure { presentation.receive(refusal) }
    }

    /// A web preview of this engine is on screen (or changed its scene's phase or its main
    /// frame): the mirror follows it. `id` tells the preview apart from the others of the engine.
    func showLoopbackPreview(_ id: UUID, mainFrame: URL?, foreground: Bool) {
        loopbackPreviews.set(id, mainFrame: mainFrame, foreground: foreground)
        let previews = loopbackPreviews
        loopbackMirror.update { previews.apply(to: &$0) }
    }

    /// The preview left the screen: with no other preview of the engine, the mirror closes.
    func hideLoopbackPreview(_ id: UUID) {
        loopbackPreviews.remove(id)
        let previews = loopbackPreviews
        loopbackMirror.update { previews.apply(to: &$0) }
    }

    /// Listener lifetime and the ability to open a tunnel change independently.
    private func updateMirrorConnection(usable: Bool) {
        var offers = info.map { $0.capabilities.contains(.localhostTunnel) }
        var usable = usable
        var ready = tunnelsUsable
        #if DEBUG
        if let screenshots = loopbackTunnelForScreenshots {
            offers = screenshots
            usable = true
            ready = true
        }
        #endif
        let (connectionUsable, engineOffersTunnel, tunnelsReady) = (usable, offers, ready)
        // Sent on every state: the mirror's reconcile does nothing when nothing changed.
        loopbackMirror.update {
            $0.connectionUsable = connectionUsable
            $0.tunnelsReady = tunnelsReady
            $0.engineOffersTunnel = engineOffersTunnel
        }
    }

    /// The local Mac engine has supplied its forward key since the welcome.
    func registerRemoteAccess() {
        guard !isStopped, isConnected else { return }
        Task { [client] in await client.refreshRemoteAccess() }
    }

    /// The engine welcomed this app: its decisions and alerts are followed, and its projects shown.
    private func startFollowingAppState() {
        guard appState != nil else { return }
        if mirrorsDecisions { followDecisions() }
        followAlerts()
        syncProjects()
    }

    /// Each change of the mirror's sessions reaches `AppState`, in order: the events of a short
    /// turn (working, then idle) are not lost to coalescing.
    private func observeSessionMirror() {
        sessionMirror.onChange = { [weak self] in
            guard let self, !self.isStopped else { return }
            self.claimSessionAliases()
            self.sessionList.updateRunningTerminals { EngineSessionAliases.shared.local($0, engine: self.engineId) }
            self.syncSessions()
        }
        syncSessions()
    }

    // MARK: AppState

    /// `AppState.sessions` as the mirror has them, keyed by `UUID` (so a session never doubles
    /// by the case of its id), keeping what only the app holds (chat, voice). One mutation,
    /// none when nothing changed.
    private func syncSessions() {
        guard let appState, sessionMirror.isLoaded else { return }
        let sessions = sessionMirror.sessions.values.sorted(by: { $0.rev < $1.rev })
        claimSessionAliases()
        // The events first: the dispatcher's FSMs see the change, then the snapshot settles it.
        sessionFeed.apply(sessions: sessions)
        let updated = sessionList.snapshots(sessions, previous: appState.sessions, terminalDevice: info?.terminalDevice) {
            EngineSessionAliases.shared.local($0, engine: engineId)
        }
        if let engineId {
            appState.mergeSessions(updated, from: engineId)
        } else if appState.sessions != updated {
            appState.sessions = updated
        }
        if let voice = sessionFeed.dispatcher?.voiceFSMAdapter {
            for id in updated.keys { voice.reconcileVoicePermission(for: id) }
        }
        if appState.isLoadingSessions { appState.isLoadingSessions = false }
        if !appState.hasSessionList { appState.hasSessionList = true }
        if !hasSessionList { hasSessionList = true }
        noteListsLoaded()
        onSessionList?(Set(updated.keys))
    }

    /// A session whose id another engine already shows takes an alias before anything keys
    /// by it (`EngineSessionAliases`); with one engine nothing does. With
    /// `aliasesEverySession`, every session does.
    private func claimSessionAliases() {
        guard let engineId, let appState else { return }
        let aliasesEvery = aliasesEverySession
        for session in sessionMirror.sessions.values {
            _ = EngineSessionAliases.shared.claim(session.id, engine: engineId) { id in
                aliasesEvery || (appState.sessionRef(id).map { $0.engineId != engineId } ?? false)
            }
        }
    }

    /// The app's id of this engine's session `wire`: the alias it takes (claimed here with
    /// `aliasesEverySession`, so a project's main session agrees with its row before the
    /// sessions sync), or its own id. Nil when the id is not a UUID.
    func appSessionId(wire: String) -> UUID? {
        guard let engineId else { return EngineID.app(wire) }
        guard aliasesEverySession else { return EngineSessionAliases.shared.local(wire, engine: engineId) }
        return EngineSessionAliases.shared.claim(wire, engine: engineId, heldByOther: { _ in true })
    }

    /// `AppState.projects` as the engine has them; what the registries add to a project
    /// (processes, open plans) stays.
    private func syncProjects() {
        guard let appState else { return }
        let previous = Dictionary(appState.projects.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        var seen: Set<UUID> = []
        let projects = hostProjects.list.sorted.compactMap { engineProject -> ProjectSummary? in
            let picture = hostProjects.picture(of: engineProject)
            guard var project = ProjectSummary(engine: engineProject, picture: picture,
                                               sessionId: appSessionId(wire:)),
                  seen.insert(project.id).inserted else { return nil }
            if let old = previous[project.id] {
                project.processes = old.processes
                project.openPlans = old.openPlans
            }
            if let source = projectData.followedProcesses(of: project.id), source.isLoaded {
                project.processes = source.summaries
            }
            return project
        }
        if let engineId {
            appState.mergeProjects(projects, from: engineId)
        } else if appState.projects != projects {
            appState.projects = projects
        }
        projectData.followProcesses(of: seen)
    }

    // MARK: Processes

    /// A change of a project's processes reaches the project in `AppState.projects`.
    private func applyProcesses(_ summaries: [ProjectProcessSummary], to projectId: UUID) {
        guard let appState, let index = appState.projects.firstIndex(where: { $0.id == projectId }),
              appState.projects[index].processes != summaries else { return }
        appState.projects[index].processes = summaries
    }

    // MARK: Alerts

    /// Hands every change of the engine's alerts to `onAlerts`, from the first authenticated
    /// connection on; the feed loads them again after each reconnection and gap.
    /// Its alert switches go to `EngineAlertSwitches.shared` and its
    /// «Lo que te espera» to `EngineWaitingBoard.shared` likewise.
    private func followAlerts() {
        guard alertFeed == nil, !isStopped, let onAlerts else { return }
        let client = client
        let engine: EngineClientProvider = { [weak self] in
            guard let self, !self.isStopped else { throw HostDetached() }
            return client
        }
        alertFeed = EngineAlertFeed(engine: engine, publish: onAlerts)
        alertSwitchesFeed = EngineAlertSwitchesFeed(engine: engine)
        waitingFeed = EngineWaitingFeed(engine: engine) { [weak self] in self?.appSessionId(wire: $0) }
    }

    // MARK: Decisions

    /// The open escalations of this connection's engine (`decision.list` and its events),
    /// whichever engine the device has focused: «Lo que te espera» shows any paired engine's.
    private(set) var koePaused = false
    private(set) var decisions: [UserDecision] = []

    /// One of this engine's open escalations; nil while it has not arrived.
    func decision(_ id: UUID) -> UserDecision? {
        decisions.first { $0.id == id }
    }

    /// `decisions`, and `AppState.koePaused` while this connection writes the device's state,
    /// as `decision.list` and its events say.
    private func followDecisions() {
        guard !followsDecisions, !isStopped else { return }
        followsDecisions = true
        let client = client
        let reloads = decisionReloads.stream
        decisionsWorker.start { [weak self] in
            await EngineMirrorLoop.run(EngineDecisionList(), engine: { client }, reloads: reloads) { [weak self] update in
                await self?.apply(update)
            }
        }
    }

    private func apply(_ update: EngineMirrorUpdate<EngineDecisionList>) {
        guard !isStopped, case .list(let list) = update else { return }
        let open = EngineDecisionWire.open(list)
        if decisions != open { decisions = open }
        koePaused = list.koePaused
        guard let appState, writesDeviceState else { return }
        if appState.koePaused != list.koePaused { appState.koePaused = list.koePaused }
    }

    /// Koe's pause (`EngineDecisionWrites`); a refused one loads the list again.
    private var decisionWrites: EngineDecisionWrites {
        let client = client
        return EngineDecisionWrites(engine: { client }, reloads: decisionReloads.continuation)
    }

    /// Pauses or resumes Koe; shown at once, `decision.paused` confirms it.
    func setKoePaused(_ paused: Bool) {
        guard isConnected else { return }
        koePaused = paused
        if writesDeviceState { appState?.koePaused = paused }
        let writes = decisionWrites
        Task { try? await writes.setPaused(paused) }
    }
}

/// The hosts a connection tries, in order; read by each new transport, from any thread.
private nonisolated final class HostEndpoints: @unchecked Sendable {
    private let lock = NSLock()
    private var _current: [EngineTCPEndpoint]
    private weak var _latest: (any EnginePairingTransport)?

    init(_ direct: [EngineTCPEndpoint]) {
        _current = direct
    }

    var current: [EngineTCPEndpoint] {
        get { lock.withLock { _current } }
        set { lock.withLock { _current = newValue } }
    }

    /// The last transport made: the one whose connected host the views show.
    var latest: (any EnginePairingTransport)? {
        get { lock.withLock { _latest } }
        set { lock.withLock { _latest = newValue } }
    }

    /// The path of the last transport, once open.
    var latestPath: EngineConnectionPath? {
        guard let latest else { return nil }
        if let dial = latest as? EngineDialTransport { return dial.path }
        return latest.connectedEndpoint.map { _ in .direct }
    }
}

/// A host switched away from or forgotten: as unreachable as an engine that is down.
nonisolated struct HostDetached: EngineUnreachableError, Sendable {}

/// This device's side of the engine's remote access: its node public key (`nodekey:` and hex),
/// read only after an authenticated welcome so a device the engine refuses never makes one,
/// and where the engine's address goes (nil removes it).
nonisolated struct HostRemoteAccess: Sendable {
    let nodeKey: @Sendable () -> String?
    let saveAddress: @Sendable (String?) -> Void
}

extension HostConnection.Configuration {
    /// The connection of a paired Mac's entry: this device's identity and
    /// only that entry's pin, `trusted_devices.json` under the entry's `id` (not any other
    /// Mac's certificate), and the push registrar under that id when there is one. Nil when
    /// the entry has no pin.
    @MainActor
    init?(pairedMac mac: PairedMac, pins: CertificateService, identity: EngineDeviceIdentity,
          client: ClientInfo, primary: EngineTCPEndpoint? = nil, fallback: EngineTCPEndpoint? = nil,
          pushRegistrar: PushRegistrar? = nil) {
        guard let pin = pins.pinnedCertificate(for: mac.id),
              PairingLink.spkiFingerprint(ofCertificateDER: pin) != nil else { return nil }
        let targets = primary == nil ? mac.routes.snapshot : [primary, fallback].compactMap { $0 }
        self.init(direct: targets, identity: identity, trust: .pinned(pin), client: client)
        expectedEngineID = mac.engineId
        push = pushRegistrar.map { HostPushRegistration(registrar: $0, hostID: mac.id) }
    }
}

extension HostConnection {
    /// Each authenticated `welcome` of this connection is remembered in the entry `macId` of
    /// `registry`: the engine's id and name, and its device id when it differs.
    func remembersWelcomes(in registry: MacRegistry, macId: UUID) {
        currentPairing = { [weak self, weak registry] engineID in
            guard let self, case .pinned(let pin) = configuration.trust else { return false }
            return registry?.matches(macId, engineID: engineID, pin: pin) == true
        }
        learnAddresses = { [weak self, weak registry] engineID, rows in
            guard let self, !isStopped, currentPairing(engineID), let registry,
                  registry.replaceAddresses(rows, for: macId),
                  let mac = registry.macs.first(where: { $0.id == macId }) else { return }
            setEndpoints(mac.routes.snapshot, reconnect: false)
        }
        onAuthenticated = { [weak self, weak registry] info in
            guard self?.currentPairing(info.engineID) == true else { return }
            registry?.recordWelcome(engineId: info.engineID, engineName: info.engine.engineName,
                                    engineColor: info.engine.engineColor, deviceId: info.welcome.deviceID, for: macId)
        }
        // A rename while connected (`engine.changed`) reaches the list, the connection and the
        // chat's title at once, not at the next `welcome`.
        engineName.onRenamed = { [weak registry] name in
            registry?.recordEngineName(name, for: macId)
        }
        // So does a new colour (`engine.set_color` from any client).
        engineName.onColorChanged = { [weak registry] color in
            registry?.recordEngineColor(color, for: macId)
        }
    }

    /// This device's `hello.client`: an iPhone or an iPad, its name, system and model.
    static func deviceClientInfo(appVersion: String = HostConnection.bundleVersion) -> ClientInfo {
        #if canImport(UIKit) && !os(watchOS)
        let device = UIDevice.current
        let tablet = device.userInterfaceIdiom == .pad
        return ClientInfo(kind: tablet ? .ipad : .ios, isTablet: tablet, deviceName: device.name,
                          appVersion: appVersion, osVersion: "\(device.systemName) \(device.systemVersion)",
                          deviceModel: hardwareModel ?? device.model)
        #else
        // Only the tests reach this on the Mac; they pass their own `ClientInfo`.
        return ClientInfo(kind: .ios, isTablet: false, deviceName: "KoeCode", appVersion: appVersion,
                          osVersion: ProcessInfo.processInfo.operatingSystemVersionString,
                          deviceModel: hardwareModel)
        #endif
    }

    nonisolated static var bundleVersion: String {
        let info = Bundle.main.infoDictionary
        let version = info?["CFBundleShortVersionString"] as? String ?? "0"
        let build = info?["CFBundleVersion"] as? String
        return build.map { "\(version) (\($0))" } ?? version
    }

    /// `iPhone16,1` and the like, as the system names the hardware.
    nonisolated static var hardwareModel: String? {
        var info = utsname()
        guard uname(&info) == 0 else { return nil }
        let model = withUnsafeBytes(of: &info.machine) { buffer in
            String(decoding: buffer.prefix { $0 != 0 }, as: UTF8.self)
        }
        return model.isEmpty ? nil : model
    }
}

extension HostConnection {
    /// The part of a host that needs only an existing client. The transport owner
    /// keeps its lifecycle and device RPCs. No chat or terminal is opened here.
    @MainActor
    final class SessionList {
        let client: EngineClient
        let mirror: EngineSessionMirror

        let feed: HostSessionFeed
        let terminals: HostTerminals

        init(client: EngineClient, scope: HostSessionFeed.ChatScope = .visible) {
            self.client = client
            let feed = HostSessionFeed(client: client, scope: scope)
            self.feed = feed
            terminals = HostTerminals(client: client, streams: TerminalStreamService(keepsHistory: scope == .visible))
            switch scope {
            case .visible:
                mirror = EngineSessionMirror(client: client, chat: nil)
            case .allOpen:
                mirror = EngineSessionMirror(client: client) { [weak feed] in feed?.received($0) }
            }
            terminals.agentTerminalOpenOn = { [weak mirror] in mirror?.sessions[EngineID.wire($0)]?.agentTerminalOpenOn }
        }

        /// A delayed dictation stays in the chat it came from. Never resend on reopen.
        private var closedChatFailures: [UUID: [ChatMessage]] = [:]

        func reopenMessages(_ id: UUID) -> [ChatMessage] {
            closedChatFailures.removeValue(forKey: id) ?? []
        }

        func followOpenChats(_ ids: Set<UUID>) {
            updateRunningTerminals()
            if mirror.isLoaded {
                closedChatFailures = closedChatFailures.filter { mirror.sessions[EngineID.wire($0.key)] != nil }
            }
            feed.followOpenSessions(ids)
            feed.apply(sessions: ids.compactMap { mirror.sessions[EngineID.wire($0)] })
        }

        func feed(for id: UUID) -> HostSessionFeed? {
            guard feed.followsOpenChat(id), feed.appState?.sessions[id]?.isClosing != true else { return nil }
            return feed
        }

        /// Action callbacks can outlive their window. A lookup alone must stay silent.
        func actionFeed(for id: UUID, prompt: String? = nil, retry: String? = nil) -> HostSessionFeed? {
            if let feed = feed(for: id) { return feed }
            let notice = L10n.engineActionSessionNotRunning
            let appState = feed.appState
            let actionDispatcher = feed.dispatcher
            let origin = mirror.sessions[EngineID.wire(id)]
            let hasChat = appState?.sessions[id] != nil
            var failed: ChatMessage?
            if let prompt {
                failed = ChatMessage(id: EngineSessionCommands.messageId(for: nil), text: prompt, type: .user, status: .failed)
                if let failed { appState?.appendMessageBeforeThinking(failed, for: id) }
            } else if let retry {
                failed = appState?.messages(for: id).first { $0.id == retry && $0.status == .failed }
            }
            if let failed, origin != nil, closedChatFailures[id]?.contains(where: { $0.id == failed.id }) != true {
                closedChatFailures[id, default: []].append(failed)
            }
            if hasChat {
                actionDispatcher?.chatEventHandler?.addInfoMessage(sessionId: id, text: notice)
            } else if let origin, let activeSessionId = appState?.activeSessionId, activeSessionId != id {
                // Only the notice may cross sessions, never the text or the turn event.
                actionDispatcher?.chatEventHandler?.addInfoMessage(sessionId: activeSessionId, text: "\(origin.name) — \(notice)")
            } else if origin != nil {
                closedChatFailures[id, default: []].append(ChatMessage(text: notice, type: .info))
            }
            if let failed {
                HostSessionFeed.promptNotSent(failed.id, in: id, dispatcher: actionDispatcher, state: appState)
            }
            return nil
        }

        /// Register the start synchronously so an immediately mounted terminal waits
        /// for its answer. A caller that reports results can await the same request.
        @discardableResult
        func startForTerminal(_ id: UUID) -> Task<Bool, Never>? {
            guard !terminals.isStarting(id) else { return nil }
            terminals.sessionStarting(id)
            return Task { [feed, terminals] in
                let started = await feed.startSession(id)
                terminals.sessionStartAnswered(id, started: started)
                return started
            }
        }

        func updateRunningTerminals(identify: (String) -> UUID? = EngineID.app) {
            let running = mirror.sessions.values.compactMap { session in
                session.isRunning && session.dormant != true ? identify(session.id).map { ($0, session.status) } : nil
            }
            terminals.sessionsRunning(Dictionary(running, uniquingKeysWith: { first, _ in first }))
        }

        /// The local feed applies turn edges before updating live state.
        /// Only a host with a feed merges the turn into its existing chat snapshots.
        func snapshots(_ ordered: [KoeWire.Session]? = nil, previous: [UUID: SessionSnapshot]? = nil,
                       terminalDevice: String?,
                       identify: (String) -> UUID? = EngineID.app) -> [UUID: SessionSnapshot] {
            var rows: [UUID: SessionSnapshot] = [:]
            for session in ordered ?? mirror.sessions.values.sorted(by: { $0.rev < $1.rev }) {
                guard let id = identify(session.id) else { continue }
                var row = previous?[id] ?? SessionSnapshot(id: id)
                if previous == nil { row.applyListing(engine: session) }
                else { row.apply(engine: session) }
                row.terminalDevice = terminalDevice
                rows[id] = row
            }
            return rows
        }

        func stop() {
            mirror.onChange = nil
            mirror.stop()
            feed.stop()
            terminals.stop()
        }
    }
}
