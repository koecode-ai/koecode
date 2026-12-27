// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The engines the Mac works with next to its own: the registry of the remote engines it paired, one `HostConnection` each
// through the iOS client layer, and their lifecycle. The local engine stays on
// `EngineService`; nothing here touches it.

import AppKit
import Foundation
import Network
import Observation
import KoeWire
import os

@MainActor @Observable
final class MacEngines {
    /// The local engine's key: fixed, known before its `welcome`, never on the wire nor in an
    /// alias. A remote engine's key is its entry's id (`PairedMac.id`).
    /// Its last bytes spell «local».
    nonisolated static let localKey = UUID(uuid: (0, 0, 0, 0, 0, 0, 0x40, 0, 0x80, 0, 0x6C, 0x6F, 0x63, 0x61, 0x6C, 0))

    /// The keychain label of the Mac's client identity and its pins file: never the Mac's
    /// server identity (`com.koecode.identity`) nor its iPhones' `trusted_devices.json`.
    nonisolated static let clientIdentityLabel = "com.koecode.client-identity"
    nonisolated static let clientPinsFileName = "remote_engine_pins.json"

    /// What the keychain gives for the Mac's client identity.
    enum ClientIdentity {
        case ready(EngineDeviceIdentity)
        /// None yet: it is made on the first pairing.
        case missing
        /// The keychain does not give it (locked, denied): the remote engines stay offline
        /// saying so, and no other identity is made.
        case unreadable
    }

    /// The remote engines the user paired, in the order they were added.
    let registry: MacRegistry
    /// The remote engines' pinned certificates.
    let pins: CertificateService
    /// One connection per remote engine. Device-wide state stays the local engine's, and
    /// every remote session takes an alias.
    let connections: HostConnections

    /// The fixed local slot never participates in the paired registry or its Pro diff.
    private(set) var localHost: EngineSessionHost?

    func installLocal(_ host: EngineSessionHost) {
        guard localHost !== host else { return }
        localHost?.stop()
        localHost = host
    }
    /// The client identity could not be read on the last attempt to connect.
    private enum IdentityIssue { case missing, unreadable }
    private var identityIssue: IdentityIssue?
    var identityUnreadable: Bool { identityIssue == .unreadable }
    /// The remote session the window shows, with its engine (`dropStaleSelection`).
    var shownRemoteSession: RemoteSelection?
    /// Drafts belong to the pairing, just like the connection's prompt outbox.
    private(set) var remoteDrafts: [UUID: ChatDrafts<UUID>] = [:]

    private func clearSessionData(of engine: UUID) {
        remoteDrafts[engine] = nil
        if webPageShown?.engineId == engine { webPageShown = nil }
        for (session, owner) in appState.sessionEngines where owner == engine {
            sessionOrder[session] = nil
        }
        if shownRemoteSession?.engine == engine {
            shownRemoteSession = nil
            pendingRemoteTab = nil
        }
    }

    /// Remote sessions reordered on this Mac this run, by their place in their project.
    var sessionOrder: [UUID: Int] = [:]
    /// Each remote engine's open escalations, by engine key, for their detail in «Lo que te
    /// espera»; the local engine's is `MacOSServices.localDecisions`.
    private(set) var decisionSources: [UUID: EngineDecisionSource] = [:]
    /// The tab the remote session on screen shows; its title's island acts on it.
    var shownRemoteTab: SessionTab = .agent
    /// The tab the next remote session shown opens on («Ver plan» of a remote decision).
    var pendingRemoteTab: SessionTab?
    /// Where each remote engine's alerts go (`EngineAlertPresenter`).
    @ObservationIgnored var onAlerts: (@Sendable (EngineAlertList) async -> Void)?

    @ObservationIgnored let appState: AppState
    @ObservationIgnored private let identity: @MainActor () -> ClientIdentity
    @ObservationIgnored private let client: ClientInfo
    /// What the remote engines' device rpcs do on the Mac (doubles in the tests).
    @ObservationIgnored var deviceEffects: MacRemoteDeviceEffects = SystemMacRemoteDeviceEffects()
    /// Each remote engine's device rpc, answered or refused: the log by default.
    @ObservationIgnored var recordDeviceCall: (DeviceCall) -> Void = { call in
        Logger.engine.info("\(call.logLine, privacy: .public)")
    }
    /// Adjusts each connection's configuration before it opens (the tests' transports).
    /// The app's one dispatcher, which takes every remote engine's session events.
    @ObservationIgnored weak var dispatcher: ActionDispatcher?
    @ObservationIgnored var adjustConfiguration:((inout HostConnection.Configuration, PairedMac) -> Void)?
    /// Last snapshot installed in each connection. Learning takes effect at the next dial.
    @ObservationIgnored private var openedRoutes: [UUID: EngineRoutes] = [:]
    @ObservationIgnored private var started = false
    @ObservationIgnored private var wakeObserver: NSObjectProtocol?
    @ObservationIgnored let pathMonitor = EnginePathMonitor()
    /// The local engine as far as it is known (its `engine_id`, its certificate's SPKI):
    /// pairing with it is refused. The app sets it from `EngineService`.
    @ObservationIgnored var ownEngine: @MainActor () -> EnginePairingFlow.OwnEngine = { .init() }
    /// The local engine's name as the window shows it, which no remote engine's name may read
    /// as (`displayName(of:)`). The app sets it from `MacOpenPanels`.
    @ObservationIgnored var localPresentation: @MainActor () -> EnginePresentation? = { nil }
    @ObservationIgnored var localEngineName: @MainActor () -> String? = { nil }
    /// The local engine's colour (`EngineInfo.engine_color`); nil until it says it.
    /// The app sets it from the local engine's `EngineName`.
    @ObservationIgnored var localEngineColor: @MainActor () -> EngineColor? = { nil }
    /// The kind of computer the local engine runs on (`EngineInfo.machine`); nil until it says it,
    /// or when it does not know it. The app sets it from the local engine's `EngineName`.
    @ObservationIgnored var localEngineMachine: @MainActor () -> MachineKind? = { nil }
    /// Makes the client identity when there is none yet (the first pairing); never in place
    /// of one the keychain does not give.
    @ObservationIgnored private let makeIdentity: @MainActor () throws -> EngineDeviceIdentity
    /// «Add engine…» and «Pair again»: one flow, kept, so the sheet sees where it was.
    @ObservationIgnored private(set) lazy var pairingFlow = makePairingFlow()
    /// The engines «Add engine…» finds on the local network (`_koecode._tcp`). The app hides
    /// the Mac's own advertisement through `hidesService`.
    @ObservationIgnored private(set) lazy var browser = MacBrowser()

    /// The local engine's connection, for its forwards to the remote engines' Tailcat
    /// addresses (`remote.forward`). Nil: no forward (the tests), the direct addresses only.
    /// The app sets it from `EngineService` before the first connection and the first pairing.
    @ObservationIgnored var localEngine: EngineForwardTunnel.LocalEngine?
    /// Each remote engine's way through the local engine's forward, retired with its entry.
    @ObservationIgnored private(set) var tunnelGates: [UUID: EngineTunnelGate] = [:]
    /// Each remote engine's forward of loopback tunnels through the local engine, apart from
    /// its KoeWire connection's; retired with its entry.
    @ObservationIgnored private(set) var loopbackTunnelGates: [UUID: EngineTunnelGate] = [:]
    /// The remote engines' web pages: the proxy their tunnels go through and their stores.
    @ObservationIgnored let remotePreview: MacRemotePreview
    /// What each remote engine's connection tells its device sinks, by engine key.
    @ObservationIgnored private var deviceContexts: [UUID: HostDeviceContext] = [:]
    /// Each remote engine's device sinks, by engine key: the links of its sessions open through
    /// them (`openRemoteLink`).
    @ObservationIgnored private(set) var remoteDeviceSinks: [UUID: MacRemoteDeviceSinks] = [:]
    /// Called first when a remote engine is forgotten, after its pages closed: their stores go next.
    @ObservationIgnored var onForgettingEngine: ((UUID) -> Void)?
    /// The sessions' Web tab pages, the local engine's and the remote engines' (the app gives
    /// its own before `start()`).
    @ObservationIgnored var webPages = MacWebPages()
    /// A remote engine's agent opened or navigated its session's page: its view shows the Web tab.
    var webPageShown: AppState.WebViewRequest?
    /// The key the local engine's forwards present for the Mac's client identity, which a
    /// remote engine reached directly gets with `remote.tailcat`. Read from the local engine
    /// asynchronously; the connections read it at each welcome.
    @ObservationIgnored private let forwardKey = OSAllocatedUnfairLock<ForwardKey?>(initialState: nil)
    @ObservationIgnored private var readingForwardKey: Task<Void, Never>?

    private struct ForwardKey: Equatable, Sendable {
        /// `EngineRemoteForward.identity(of:)`: a renewed certificate has a key of its own.
        let identity: String
        let key: String
    }

    init(appState: AppState, registry: MacRegistry, pins: CertificateService, client: ClientInfo,
         identity: @escaping @MainActor () -> ClientIdentity,
         makeIdentity: (@MainActor () throws -> EngineDeviceIdentity)? = nil,
         remotePreview: MacRemotePreview? = nil) {
        self.appState = appState
        self.remotePreview = remotePreview ?? MacRemotePreview()
        self.registry = registry
        self.pins = pins
        self.client = client
        self.identity = identity
        let commonName = Self.commonName(of: client)
        self.makeIdentity = makeIdentity ?? {
            EngineDeviceIdentity(try pins.identityCreatingIfAbsent(commonName: commonName, hasPairings: registry.hasPairings))
        }
        connections = HostConnections(appState: appState, focusWritesDeviceState: false, aliasesEverySession: true)
        connections.prepare = { [weak self] connection in self?.prepare(connection) }
        // A refused tunnel reaches its page, which shows why if its main frame did not load.
        self.remotePreview.onRefusal = { [weak self] page, refusal in
            self?.webPages.page(ofTunnel: page)?.tunnelRefused(refusal)
        }
    }

    /// The app's: the registry in `remote_engines.json`, the client identity in the data
    /// protection keychain under its own label, and `hello` as `mac_app`.
    static func forApp(appState: AppState) -> MacEngines {
        let pins = CertificateService(identityLabel: clientIdentityLabel, trustedDevicesFileName: clientPinsFileName)
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, storage: .mac)
        // Without Pro the Mac shows and connects its own engine only; the remote ones stay paired.
        registry.follow(ProAccount.shared)
        return MacEngines(appState: appState, registry: registry, pins: pins, client: clientInfo()) {
            switch pins.lookUpIdentity() {
            case .present(let identity): return .ready(EngineDeviceIdentity(identity))
            case .absent: return .missing
            case .unreadable: return .unreadable
            }
        }
    }

    /// `hello.client` for the remote engines: the Mac as `mac_app`, with the computer's name
    /// and the app and system versions, the same as it says to its own engine.
    static func clientInfo() -> ClientInfo {
        EngineServiceConfiguration.appClient()
    }

    // MARK: Pairing

    private static func commonName(of client: ClientInfo) -> String { "KoeCode-\(client.deviceName)" }

    /// The pairing environment of the Mac: its client identity (made on the first pairing),
    /// `hello` as `mac_app`, and its own engine refused. `transport` replaces the TCP one (tests).
    func pairingEnvironment(makeTransport: (@Sendable (EngineTCPEndpoint, EngineDeviceIdentity,
                                                     EngineServerTrust) -> any EnginePairingTransport)? = nil)
        -> EnginePairingFlow.Environment {
        let makeIdentity = makeIdentity
        // The flow makes the identity before it asks for a link's tunnel: the forward carries it.
        let made = OSAllocatedUnfairLock<EngineDeviceIdentity?>(initialState: nil)
        var environment = EnginePairingFlow.Environment(
            identity: {
                let device = try makeIdentity()
                made.withLock { $0 = device }
                return device
            }, deviceName: client.deviceName, client: client,
            makeTransport: makeTransport ?? EnginePairingFlow.tcpTransport)
        let (pins, commonName) = (pins, Self.commonName(of: client))
        environment.replaceIdentity = { [weak self] in
            _ = try pins.identityCreatingIfAbsent(commonName: commonName, hasPairings: false)
            // The engines paired with the lost one are asked again, and say they do not know this one.
            self?.sync()
        }
        environment.ownEngine = { [weak self] in self?.ownEngine() ?? .init() }
        // A link's `tc` goes through the local engine's forward; the node key the flow keeps
        // for the entry is not used on the Mac (the local engine dials with its own).
        if let localEngine {
            environment.makeTunnel = { address, _ in
                guard let device = made.withLock({ $0 }) else { return nil }
                return EngineForwardTunnel(address: address, identity: EngineRemoteForward.identity(of: device),
                                           local: localEngine)
            }
        }
        return environment
    }

    func makePairingFlow(environment: EnginePairingFlow.Environment? = nil) -> EnginePairingFlow {
        let flow = EnginePairingFlow(environment: environment ?? pairingEnvironment(), macRegistry: registry, pins: pins)
        // An engine paired again presents another certificate now: its connection takes the
        // new pin. A new entry opens through the registry; the identity exists by then.
        flow.onSaved = { [weak self] mac in
            guard let self else { return }
            if self.connections.connections[mac.id] != nil { self.open(mac) } else { self.sync() }
        }
        return flow
    }

    // MARK: Lifecycle

    /// One connection per entry from now on, following the registry; reconnects when the Mac
    /// wakes or its network comes back. The app calls it at launch, without waiting for the
    /// local engine.
    func start() {
        guard !started else { return }
        started = true
        // Stores of forgotten engines that were still in use when forgotten, before any page opens.
        let stores = remotePreview.stores
        Task { await stores.removeLeftovers() }
        followRegistry()
        wakeObserver = NSWorkspace.shared.notificationCenter.addObserver(
            forName: NSWorkspace.didWakeNotification, object: nil, queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.wake() }
        }
        pathMonitor.start { [weak self] _, changed in
            if changed { self?.networkMayHaveChanged(reason: "network") }
        }
    }

    /// Lets go of every remote engine without telling them (the app quits).
    func stop() async {
        started = false
        localHost?.stop()
        if let wakeObserver { NSWorkspace.shared.notificationCenter.removeObserver(wakeObserver) }
        wakeObserver = nil
        pathMonitor.stop()
        for id in Array(connections.connections.keys) {
            clearSessionData(of: id)
            await connections.close(id)
        }
        openedRoutes = [:]
        let gates = Array(tunnelGates.values) + Array(loopbackTunnelGates.values)
        tunnelGates = [:]
        loopbackTunnelGates = [:]
        for gate in gates { await gate.retire() }
        for id in Array(deviceContexts.keys) {
            webPages.closeAll(ofEngine: id)
            remotePreview.drop(engine: id)
        }
        deviceContexts = [:]
        remoteDeviceSinks = [:]
    }

    private func followRegistry() {
        guard started else { return }
        _ = withObservationTracking {
            registry.visibleMacs
        } onChange: { [weak self] in
            Task { @MainActor [weak self] in self?.followRegistry() }
        }
        sync()
    }

    /// The connections match the registry: a new entry connects, a removed one closes, and
    /// an entry with other addresses reconnects to them. The others are left alone.
    func sync() {
        let entries = registry.visibleMacs
        // The same diff as the phones' sync: only what left the shown engines closes.
        let changes = connections.visibilityChanges(in: registry)
        for id in changes.close {
            openedRoutes[id] = nil
            clearSessionData(of: id)
            deviceContexts[id] = nil
            remoteDeviceSinks[id] = nil
            webPages.closeAll(ofEngine: id)
            remotePreview.drop(engine: id)
            let gates = [tunnelGates.removeValue(forKey: id), loopbackTunnelGates.removeValue(forKey: id)]
            let leaving = connections.remove(id)
            Task {
                await leaving?.stop()
                for gate in gates { await gate?.retire() }
            }
        }
        for mac in entries {
            if let connection = connections.connections[mac.id] {
                guard let previous = openedRoutes[mac.id], previous != mac.routes else { continue }
                openedRoutes[mac.id] = mac.routes
                let direct = Self.endpoints(for: mac)
                let edited = previous.additional != mac.routes.additional && previous.rows == mac.routes.rows
                    && previous.editable != mac.routes.editable
                let reachable = !direct.isEmpty || registry.tailcatCredentials.address(for: mac.id) != nil
                connection.setEndpoints(direct, reconnect: edited && reachable)
            } else {
                open(mac)
            }
        }
    }

    /// A connection for the entry, replacing its previous one; without an identity or a pin
    /// it is not opened and the engine shows offline.
    private func open(_ mac: PairedMac) {
        let endpoints = Self.endpoints(for: mac)
        switch identity() {
        case .unreadable:
            identityIssue = .unreadable
            Logger.engine.error("The client identity cannot be read; remote engines stay offline")
            return
        case .missing:
            identityIssue = .missing
            Logger.engine.error("No client identity for a paired remote engine")
            return
        case .ready(let device):
            identityIssue = nil
            guard var configuration = HostConnection.Configuration(
                pairedMac: mac, pins: pins, identity: device, client: client) else {
                Logger.engine.error("No pinned certificate for a remote engine")
                return
            }
            // A remote engine may ask the Mac only what makes sense from another computer,
            // with its own limits; no push token is ever sent.
            let effects = deviceEffects
            let id = mac.id
            configuration.makeDeviceSinks = { [weak self] context in
                self?.deviceContexts[id] = context
                let web = self.map { engines in
                    MacRemoteWebPages(engine: id, pages: engines.webPages, preview: engines.remotePreview,
                                      folder: { [weak engines] sessionId in
                                          guard let path = engines?.appState.sessions[sessionId]?.fullPath,
                                                !path.isEmpty else { return nil }
                                          return URL(enginePath: path, isDirectory: true)
                                      })
                        .web { [weak engines] sessionId, url, title, presentation in
                            engines?.webPageShown = AppState.WebViewRequest(url: url, title: title, sessionId: sessionId,
                                                                            engineId: id, presentation: presentation)
                        }
                }
                let sinks = MacRemoteDeviceSinks(context: context, effects: effects, web: web, endVoice: { [weak self] sessionId in
                    self?.dispatcher?.endVoiceModeByAgent(session: sessionId) ?? false
                })
                self?.remoteDeviceSinks[id] = sinks
                return sinks
            }
            configuration.push = nil
            let credentials = registry.tailcatCredentials
            configuration.forgetRemoteRoute = { credentials.removeAll(for: id) }
            let old = [tunnelGates.removeValue(forKey: id), loopbackTunnelGates.removeValue(forKey: id)]
            Task { for gate in old { await gate?.retire() } }
            if let localEngine {
                // The direct addresses first and, while the entry has a `tc`, the local
                // engine's forward raced after them.
                let gate = EngineRemoteForward.gate(for: mac, credentials: credentials, device: device,
                                                    local: localEngine)
                configuration.hasTunnelAddress = { credentials.address(for: id) != nil }
                configuration.tunnel = gate
                tunnelGates[id] = gate
                // The pages' tunnels through a forward of their own, never the KoeWire one's.
                let tunnelsGate = EngineRemoteForward.gate(for: mac, credentials: credentials, device: device,
                                                           tunnels: true, local: localEngine)
                configuration.loopbackTunnelBridge = tunnelsGate
                loopbackTunnelGates[id] = tunnelsGate
                let identity = EngineRemoteForward.identity(of: device)
                let forwardKey = forwardKey
                configuration.remoteAccess = HostRemoteAccess(
                    nodeKey: { forwardKey.withLock { $0?.identity == identity ? $0?.key : nil } },
                    saveAddress: { credentials.setAddress($0, for: id) })
                readForwardKey(for: device)
            }
            adjustConfiguration?(&configuration, mac)
            openedRoutes[mac.id] = mac.routes
            let reachable = !endpoints.isEmpty || (configuration.tunnel != nil && credentials.address(for: id) != nil)
            if connections.connections[id] != nil {
                clearSessionData(of: id)
                webPages.closeAll(ofEngine: id)
                remotePreview.drop(engine: id)
            }
            remoteDrafts[id] = ChatDrafts()
            connections.open(mac.id, configuration: configuration, connect: reachable)
        }
    }

    /// Asks the local engine for the key its forwards present for `device`; once it is known
    /// (or changes), the remote engines can register it with `remote.tailcat`. No key:
    /// the local engine is not up or has no remote access, and nothing is registered.
    private func readForwardKey(for device: EngineDeviceIdentity) {
        guard let localEngine, readingForwardKey == nil, let identity = EngineRemoteForward.identity(of: device)
        else { return }
        readingForwardKey = Task { [weak self] in
            let key: String?
            if let local = try? await localEngine() {
                key = await EngineRemoteForward.forwardNodeKey(local, device: device)
            } else {
                key = nil
            }
            guard let self else { return }
            self.readingForwardKey = nil
            let read = key.map { ForwardKey(identity: identity, key: $0) }
            let changed = self.forwardKey.withLock { known -> Bool in
                guard let read, read != known else { return false }
                known = read
                return true
            }
            guard changed else { return }
            for connection in self.connections.connections.values
            where connection.isConnected {
                connection.registerRemoteAccess()
            }
        }
    }

    /// Each connection remembers its engine's `welcome` (ids, name) in its entry, and brings
    /// its sessions' events to the one dispatcher (state machines, voice, notifications). The
    /// dispatcher's action sinks stay the Mac's, which route by the session's engine
    /// (`route(ofSession:)`): never `attach(dispatcher:)`, which would point them at this
    /// connection. No voice handoff, no push.
    private func prepare(_ connection: HostConnection) {
        guard let id = connection.engineId else { return }
        EngineAnnouncements.prepare(connection, in: connections) { [weak self] in self?.displayName(of: $0) }
        if let dispatcher { connection.attachEvents(to: dispatcher) }
        connection.onSessionList = { [weak self] sessions in
            self?.remoteDrafts[id]?.keepOnly(sessions)
        }
        connection.remembersWelcomes(in: registry, macId: id)
        // Each welcome is a chance to learn the local engine's forward key, which may have
        // come up (or changed) since the last one.
        let remembers = connection.onAuthenticated
        connection.onAuthenticated = { [weak self] info in
            remembers?(info)
            guard let self, self.localEngine != nil, case .ready(let device) = self.identity() else { return }
            self.readForwardKey(for: device)
        }
        // On a remote engine's page an emptied name means «the engine's default name».
        connection.engineName.blankRestoresDefault = true
        connection.deviceRPCs.onCall = { [weak self] method, error in
            self?.recordDeviceCall(DeviceCall(engine: id, method: method, error: error))
        }
        connection.mirrorsDecisions = false
        followDecisions(of: id, through: connection)
        connection.onAlerts = onAlerts
        followTunnels(of: id, through: connection)
    }

    /// The loopback proxy follows the engine's connection: registered once its `welcome` gives
    /// the `engine_id`, and its tunnels cut and refused while it is not connected, revoked, or
    /// its engine does not offer tunnels. Stops once the connection is replaced or let go of.
    private func followTunnels(of engineKey: UUID, through connection: HostConnection) {
        withObservationTracking {
            _ = (connection.state, connection.status, connection.info)
        } onChange: { [weak self, weak connection] in
            Task { @MainActor [weak self, weak connection] in
                guard let self, let connection, self.connections.connections[engineKey] === connection else { return }
                self.followTunnels(of: engineKey, through: connection)
            }
        }
        guard let context = deviceContexts[engineKey] else { return }
        remotePreview.follow(engine: engineKey, context: context, label: engineKey.uuidString)
    }

    /// The engine's own escalations and Koe's pause, never `AppState`'s (the local engine's):
    /// the only follower of its `decision.list`. A new connection to the same engine replaces
    /// the source.
    private func followDecisions(of engineKey: UUID, through connection: HostConnection) {
        decisionSources.removeValue(forKey: engineKey)?.stop()
        let source = EngineDecisionSource(engine: connection.engineProvider)
        decisionSources[engineKey] = source
    }

    /// The app id of a remote engine's session the engine names by its own id.
    static func sessionId(_ wire: UUID, engine engineKey: UUID) -> UUID {
        EngineSessionAliases.shared.local(wire.uuidString, engine: engineKey) ?? wire
    }

    /// A remote engine's decisions and Koe's pause, while that engine is connected.
    func decisionSource(engine engineKey: UUID) -> EngineDecisionSource? {
        guard connection(for: engineKey)?.isConnected == true else { return nil }
        return decisionSources[engineKey]
    }

    /// A remote engine's escalation, while that engine is connected.
    func decision(_ id: UUID, engine engineKey: UUID) -> UserDecision? {
        guard connection(for: engineKey)?.isConnected == true else { return nil }
        return decisionSources[engineKey]?.item(id)
    }

    /// A remote engine's device rpc as the app's log keeps it: never its text nor its URL.
    struct DeviceCall: Equatable {
        let engine: UUID
        let method: String
        /// Nil: done.
        let error: RPCErrorCode?

        var logLine: String {
            "Remote engine \(engine.uuidString) device rpc \(method): \(error.map(\.rawValue) ?? "ok")"
        }
    }

    /// The entry's direct addresses in dial order.
    static func endpoints(for mac: PairedMac) -> [EngineTCPEndpoint] {
        mac.routes.snapshot
    }

    // MARK: Network

    func wake() {
        if identityUnreadable { sync() }
        for mac in registry.visibleMacs {
            connections.connections[mac.id]?.wake()
        }
    }

    func networkMayHaveChanged(reason: String) {
        Logger.engine.info("Remote engines reconnect after \(reason, privacy: .public)")
        if identityUnreadable { sync() }
        for mac in registry.visibleMacs {
            connections.connections[mac.id]?.networkChanged()
        }
    }

    // MARK: State and actions

    /// A remote engine's row in Settings › Engines.
    struct RemoteRow: Identifiable, Equatable {
        let id: UUID
        /// Sanitised, with its host when another engine has the same name.
        let name: String
        /// «192.0.2.10:8765», or «Remote access» when it has no address of its own.
        let address: String
        let state: EngineLiveState
    }

    /// Every paired remote engine in the registry's order, those out of view without Pro too,
    /// which say so (`EngineLiveState.needsPro`); `localName` is the local engine's, which a
    /// remote one with the same name is told apart from.
    func remoteRows(localName: String?) -> [RemoteRow] {
        let macs = registry.macs
        return macs.map { mac in
            RemoteRow(id: mac.id, name: Self.displayName(of: mac, in: macs, localName: localName),
                      address: mac.addressLine, state: state(of: mac.id))
        }
    }

    /// A remote engine's name as the Mac shows it: sanitised, with its host when another
    /// engine, the local one included, has the same name. It names the engine in its
    /// notifications, where it is the only mark of where they come from.
    func displayName(of engineKey: UUID) -> String? {
        guard let mac = entry(engineKey) else { return nil }
        return Self.displayName(of: mac, in: registry.visibleMacs, localName: localEngineName())
    }

    /// Never the local engine's name: a remote engine that took it, with no host to tell the
    /// two apart (reached through remote access only), says so instead (`PairedMac.shownName`).
    static func displayName(of mac: PairedMac, in macs: [PairedMac], localName: String?) -> String {
        let local = localName.map { PairedMac.sanitizedName($0) }
        return macs.displayName(of: mac, reservedNames: local.map { [$0] } ?? [])
    }

    /// How the Mac reaches a remote engine now, as its page says it. Through Tailcat it is
    /// always «Remote access»: the local engine's forward does not say whether its tunnel goes
    /// direct or through a relay, and KoeWire gives a device no way to ask the remote engine either.
    static func pathName(_ path: EngineConnectionPath) -> String {
        path.localizedName
    }

    /// Listing uses the same interface for both transports. Actions and chat still
    /// require the paired connection only on a remote engine.
    func sessionList(for key: UUID) -> HostConnection.SessionList? {
        key == Self.localKey ? localHost?.list : connections.connections[key]?.sessionList
    }

    /// The connection of a remote engine; nil for the local one.
    func connection(for engineKey: UUID) -> HostConnection? {
        engineKey == Self.localKey ? nil : connections.connections[engineKey]
    }

    /// Losing the client certificate leaves no transport to report the pairing failure.
    func remotePresentation(for key: UUID) -> EnginePresentation {
        if let connection = connection(for: key) { return connection.presentation }
        var result = EnginePresentation()
        if identityIssue == .missing, entry(key) != nil { result.receive(.notPaired) }
        return result
    }

    func state(of engineKey: UUID) -> EngineLiveState {
        if hiddenEntry(engineKey) != nil { return .needsPro }
        if identityUnreadable, connection(for: engineKey) == nil {
            return .offline(L10n.engineClientIdentityUnreadable)
        }
        return remotePresentation(for: engineKey).liveState
    }

    /// The engine of a session's app id: a marked one is a remote engine's, an unmarked one
    /// the local engine's.
    func engine(ofSession sessionId: UUID) -> UUID {
        appState.sessionEngines[sessionId] ?? Self.localKey
    }

    // MARK: Routing the user's actions

    /// Where an action on a session goes. Decided by the session's engine mark alone, never
    /// by which engine is local or was used last.
    enum SessionRoute {
        /// Unmarked: the local engine's (`HostSessionFeed`).
        case local
        /// The remote owner, reachable unless the caller accepts an offline feed.
        case remote(HostConnection)
        /// A remote engine's that is not connected now: nothing goes out, and nothing falls
        /// through to the local engine either.
        case unavailable
    }

    func route(ofSession sessionId: UUID, allowsOffline: Bool = false) -> SessionRoute {
        guard let key = appState.sessionEngines[sessionId] else {
            // A late action from a removed pairing still names a remote alias.
            return EngineSessionAliases.shared.wire(of: sessionId) == nil ? .local : .unavailable
        }
        guard entry(key) != nil else { return .unavailable }
        guard let connection = connections.connections[key], allowsOffline || connection.isConnected else { return .unavailable }
        return .remote(connection)
    }

    /// The owning feed accepts prompts even offline. Only a local id takes the local path.
    @discardableResult
    func sendPrompt(_ text: String, to sessionId: UUID, isVoice: Bool) -> Bool {
        remote(sessionId, allowsOffline: true) { $0.sendPrompt(text, to: sessionId, isVoice: isVoice) }
    }

    /// The field clears only after its original pairing has accepted the prompt.
    func sendFromComposer(_ text: String, to session: UUID, on original: HostConnection, isVoice: Bool = false) -> Bool {
        guard case .remote(let owner) = route(ofSession: session, allowsOffline: true),
              owner === original, displayedRemoteSession?.session == session else { return false }
        return owner.sendPrompt(text, to: session, isVoice: isVoice) != nil
    }

    func retryPrompt(_ messageId: String, in sessionId: UUID) -> Bool {
        remote(sessionId, allowsOffline: true) { $0.retryPrompt(messageId, in: sessionId) }
    }

    enum DictationRoute: Equatable {
        case local
        case remote(UUID)
        case waiting(UUID)
    }

    func sendDictation(_ text: String, isVoice: Bool) -> DictationRoute {
        guard let session = appState.activeSessionId ?? shownRemoteSession?.session else { return .local }
        guard sendPrompt(text, to: session, isVoice: isVoice) else { return .local }
        return connectedRoute(ofSession: session) == nil ? .waiting(session) : .remote(session)
    }

    @discardableResult
    func respondPermission(sessionId: UUID, granted: Bool, always: Bool, optionId: String? = nil) -> Bool {
        remote(sessionId) { $0.respondPermission(sessionId: sessionId, granted: granted, always: always, optionId: optionId) }
    }

    @discardableResult
    func answerQuestion(sessionId: UUID, questionIndex: Int, optionIndex: Int) -> Bool {
        remote(sessionId) { $0.answerQuestion(sessionId: sessionId, questionIndex: questionIndex, optionIndex: optionIndex) }
    }

    @discardableResult
    func cancel(sessionId: UUID) -> Bool {
        remote(sessionId) { $0.cancelExecution(sessionId: sessionId) }
    }

    private func remote(_ sessionId: UUID, allowsOffline: Bool = false, _ action: (HostConnection) -> Void) -> Bool {
        switch route(ofSession: sessionId, allowsOffline: allowsOffline) {
        case .local: return false
        case .remote(let connection): action(connection)
        case .unavailable: Logger.engine.debug("A remote engine's session \(sessionId) while it is offline: not sent")
        }
        return true
    }

    /// Tries this engine again now, with its current addresses; the others are not touched.
    /// A manual retry keeps the pairing and its feed. Pairing again replaces both.
    func retry(_ engineKey: UUID) {
        guard engineKey != Self.localKey, let mac = registry.visibleMacs.first(where: { $0.id == engineKey }) else { return }
        if let connection = connections.connections[engineKey], !connection.isConnected {
            connection.connectIfNeeded(manual: true)
        } else if connections.connections[engineKey] == nil {
            open(mac)
        }
    }

    /// Forgets a remote engine: `device.unpair` while connected, then its entry, its pin and
    /// its Tailcat address and node key go.
    func forget(_ engineKey: UUID) async {
        guard engineKey != Self.localKey else { return }
        webPages.closeAll(ofEngine: engineKey)
        onForgettingEngine?(engineKey)
        openedRoutes[engineKey] = nil
        clearSessionData(of: engineKey)
        // Its decisions leave with it (its alerts go with `withdrawAll`).
        decisionSources.removeValue(forKey: engineKey)?.stop()
        await connections.forget(engineKey)
        // Its tunnels, its pages' credentials and their stores go.
        deviceContexts[engineKey] = nil
        remoteDeviceSinks[engineKey] = nil
        await remotePreview.forget(engine: engineKey)
        // The forwards close and are never opened again for it.
        await tunnelGates.removeValue(forKey: engineKey)?.retire()
        await loopbackTunnelGates.removeValue(forKey: engineKey)?.retire()
        registry.forget(id: engineKey)
    }

    // MARK: An engine's page

    /// The page to show for the engine page on top of the navigation stack (`AppNavigation`): the
    /// list (nil) once the engine is no longer in the registry, so one that leaves it takes its
    /// page with it.
    func shownSettingsPage(_ page: UUID?) -> UUID? {
        guard let page else { return nil }
        return page == Self.localKey || entry(page) != nil || hiddenEntry(page) != nil ? page : nil
    }

    /// A remote engine's entry, among those shown.
    func entry(_ engineKey: UUID) -> PairedMac? {
        registry.visibleMacs.first { $0.id == engineKey }
    }

    /// A remote engine's entry, among those out of view without Pro (`MacRegistry.hiddenMacs`).
    func hiddenEntry(_ engineKey: UUID) -> PairedMac? {
        registry.hiddenMacs.first { $0.id == engineKey }
    }

    /// The pinned certificate's SHA-256 SPKI fingerprint (hex) of a remote engine.
    func pinnedFingerprint(of engineKey: UUID) -> String? {
        pins.pinnedCertificate(for: engineKey).flatMap(PairingLink.spkiFingerprint(ofCertificateDER:))
    }

    @discardableResult
    func updateAdditional(of engineKey: UUID, host: String, port: UInt16) -> Bool {
        guard entry(engineKey) != nil else { return false }
        let name = host.trimmingCharacters(in: .whitespacesAndNewlines)
        let endpoint = name.isEmpty ? nil : EngineTCPEndpoint(host: name, port: port)
        guard registry.setAdditional(endpoint, for: engineKey) else { return false }
        sync()
        return true
    }
}

extension AppState {
    /// The local engine's sessions that are working now: the remote engines' (marked) do
    /// not stop when the Mac quits, so they never hold it back.
    var processingLocalSessions: [SessionSnapshot] {
        sessions.values.filter { $0.isProcessing && sessionEngines[$0.id] == nil }
    }
}
