// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Network
import OSLog
import XCTest
@testable import KoeCode

/// The Mac's way to a remote engine's Tailcat address through its own engine's forward, with
/// two in-memory engines: the local one answers `remote.forward_key`, `remote.forward` and
/// `remote.forward_close`, and the remote one, reached over the LAN, `remote.tailcat`. Also
/// the Bonjour list of «Add engine…» without the Mac's own advertisement.
@MainActor
final class MacEnginesTailcatTests: XCTestCase {
    private var root: URL!
    private var suiteName: String!
    private var credentials: TailcatCredentialStore!
    private var pins: CertificateService!
    private var registry: MacRegistry!
    private var engines: MacEngines!
    private var device: EngineDeviceIdentity!
    private var local: EngineClient!
    private let localRPCs = RPCRecorder()
    private let remoteRPCs = RPCRecorder()
    private let remote = FakeEngine()
    private let localEngine = FakeEngine()
    private let homeId = UUID()
    private let started = Date()

    // Secrets that no log may carry. The address is a real one: the store drops any `tc`
    // that fails `TailcatAddressText`'s checks.
    private var tailcatAddress: String!
    private let forwardKey = "nodekey:secret-forward-key-for-the-test"

    final class RPCRecorder: @unchecked Sendable {
        private let lock = NSLock()
        private var rpcs: [RPC] = []
        func append(_ rpc: RPC) { lock.withLock { rpcs.append(rpc) } }
        func calls(_ method: String) -> [RPC] { lock.withLock { rpcs.filter { $0.method == method } } }
    }

    override func setUp() async throws {
        try await super.setUp()
        tailcatAddress = try TailcatLinkTests.address()
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-mac-tailcat-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        suiteName = "koe-mac-tailcat-\(UUID().uuidString)"
        credentials = .inMemory()
        pins = CertificateService(isolatedTrustedDevicesAt: root.appendingPathComponent("pins.json"))
        reopenRegistry()
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: root)
        device = identity.device

        let forwardKey = forwardKey, localRPCs = localRPCs
        localEngine.welcome.capabilities = [.localhostTunnel]
        localEngine.rpcResponder = { rpc in
            localRPCs.append(rpc)
            switch rpc.method {
            case RPCMethods.RemoteForwardKey.name:
                return RPCResult(id: rpc.id, RPCMethods.RemoteForwardKey.self,
                                 result: RemoteForwardKeyResult(nodeKey: forwardKey))
            case RPCMethods.RemoteForward.name:
                // A forward of tunnels gets a port of its own.
                let tunnels = (try? rpc.params(RPCMethods.RemoteForward.self).tunnels) == true
                return RPCResult(id: rpc.id, RPCMethods.RemoteForward.self,
                                 result: RemoteForwardResult(forwardID: tunnels ? "forward-2" : "forward-1",
                                                             port: tunnels ? 4343 : 4242))
            case RPCMethods.RemoteForwardClose.name:
                return RPCResult(id: rpc.id, RPCMethods.RemoteForwardClose.self, result: RemoteForwardCloseResult())
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
        local = EngineClient(configuration: localEngine.configuration())
        _ = await local.connect()

        let address: String = tailcatAddress, remoteRPCs = remoteRPCs
        let running = RemoteStatus(enabled: true, state: .running, forwardNodeKey: forwardKey)
        remote.rpcResponder = { rpc in
            remoteRPCs.append(rpc)
            if rpc.method == RPCMethods.RemoteStatus.name {
                return RPCResult(id: rpc.id, RPCMethods.RemoteStatus.self, result: .init(status: running))
            }
            if rpc.method == RPCMethods.RemoteTailcat.name {
                return RPCResult(id: rpc.id, RPCMethods.RemoteTailcat.self, result: RemoteTailcatResult(address: address))
            }
            if rpc.method == RPCMethods.SessionList.name {
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: []))
            }
            if rpc.method == RPCMethods.DecisionList.name {
                return RPCResult(id: rpc.id, RPCMethods.DecisionList.self,
                                 result: DecisionListResult(decisions: [], koePaused: false))
            }
            return RPCResult(id: rpc.id, result: [:])
        }
    }

    override func tearDown() async throws {
        await engines?.stop()
        engines = nil
        await local?.disconnect()
        if let suiteName { UserDefaults().removePersistentDomain(forName: suiteName) }
        if let root { try? FileManager.default.removeItem(at: root) }
        try await super.tearDown()
    }

    private func reopenRegistry() {
        registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                               storage: .isolated(storeURL: root.appendingPathComponent("remote_engines.json"),
                                                  defaults: UserDefaults(suiteName: suiteName)!,
                                                  tailcatCredentials: credentials))
    }

    func testCleanShutdownKeepsTheConfiguredTunnelForTheNextRound() async throws {
        try pair(host: "casa.local")
        credentials.setAddress(tailcatAddress, for: homeId)
        let stopped = RemoteStatus(enabled: true, state: .off, forwardNodeKey: forwardKey, relay: .init(kind: .own))
        let fallback = remote.rpcResponder
        remote.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.RemoteStatus.name:
                return RPCResult(id: rpc.id, RPCMethods.RemoteStatus.self, result: .init(status: stopped))
            case RPCMethods.RemoteSet.name:
                return RPCResult(id: rpc.id, RPCMethods.RemoteSet.self, result: .init(status: stopped))
            default: return fallback?(rpc)
            }
        }
        let local = local!
        makeEngines(local: { local })
        engines.start()
        try await waitUntil(3, "connected") { self.engines.state(of: self.homeId) == .connected }
        let client = try XCTUnwrap(engines.connection(for: homeId)).client
        _ = try await client.call(RPCMethods.RemoteStatus.self, .init())
        XCTAssertTrue(credentials.address(for: homeId) == tailcatAddress)
        _ = try await client.call(RPCMethods.RemoteSet.self, .init(enabled: true))
        XCTAssertTrue(credentials.address(for: homeId) == tailcatAddress)
        let transport = try XCTUnwrap(remote.current)
        transport.deliver(Frame(RemoteChanged(enabled: true, state: .off, relay: .init(kind: .own)).asMessage, seq: 1))
        transport.closeByPeer()
        try await waitUntil(3, "closed") { self.engines.state(of: self.homeId) != .connected }
        await engines.stop()

        reopenRegistry()
        XCTAssertTrue(credentials.address(for: homeId) == tailcatAddress)
        remote.silent = true
        makeEngines(local: { local }, keepGate: true)
        engines.start()
        try await waitUntil(5, "forward attempted") { !self.localRPCs.calls(RPCMethods.RemoteForward.name).isEmpty }
        let forward = try XCTUnwrap(localRPCs.calls(RPCMethods.RemoteForward.name).first)
        XCTAssertTrue(try forward.params(RPCMethods.RemoteForward.self).address == tailcatAddress)
    }

    private func pair(host: String) throws {
        try pins.addTrustedDevice(id: homeId, name: "Casa", certificateDER: try IOSTestIdentity.make(
            commonName: "Casa", in: root).certificateDER)
        registry.add(PairedMac(id: homeId, name: "Casa", localHost: host, remoteHost: nil, port: 8765,
                               deviceId: UUID(), addedAt: Date()))
    }

    /// `MacEngines` with the local engine double; over the LAN the remote engine is the fake
    /// (its gate stays in `tunnelGates` for the test to open).
    private func makeEngines(local: EngineForwardTunnel.LocalEngine?, lanFake: Bool = true, keepGate: Bool = false,
                             preview: MacRemotePreview? = nil) {
        let device = device!
        engines = MacEngines(appState: AppState(), registry: registry, pins: pins,
                             client: ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test"),
                             identity: { .ready(device) }, makeIdentity: { device }, remotePreview: preview)
        engines.deviceEffects = RemoteDeviceEffectsDouble()
        engines.localEngine = local
        let factory = remote.factory
        engines.adjustConfiguration = { configuration, _ in
            configuration.timing.handshakeTimeout = .seconds(2)
            configuration.timing.reconnectInitialDelay = .milliseconds(50)
            configuration.timing.reconnectMaxDelay = .milliseconds(300)
            guard lanFake else { return }
            if !keepGate { configuration.tunnel = nil }
            configuration.wrapTransport = { _ in factory() }
        }
    }

    func testHandoverRetiresBothForwardsAndRejectsLateRefresh() async throws {
        try pair(host: "casa.local")
        let initial = try XCTUnwrap(tailcatAddress)
        let replacement = try TailcatLinkTests.address()
        let final = try TailcatLinkTests.address()
        let running = RemoteStatus(enabled: true, state: .running, forwardNodeKey: forwardKey)
        let starting = RemoteStatus(enabled: true, state: .starting, address: replacement, forwardNodeKey: forwardKey)
        let calls = remoteRPCs
        let fallback = remote.rpcResponder
        remote.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.RemoteStatus.name:
                calls.append(rpc)
                return RPCResult(id: rpc.id, RPCMethods.RemoteStatus.self, result: .init(status: running))
            case RPCMethods.RemoteSet.name:
                return RPCResult(id: rpc.id, RPCMethods.RemoteSet.self, result: .init(status: starting))
            case RPCMethods.RemoteTailcat.name:
                calls.append(rpc)
                return nil
            default: return fallback?(rpc)
            }
        }
        let local = local!
        makeEngines(local: { local }, keepGate: true)
        engines.start()
        let connection = try XCTUnwrap(engines.connection(for: homeId))
        func registrations() -> [RPC] { calls.calls(RPCMethods.RemoteTailcat.name) }
        try await waitUntil(3, "startup registration") { !registrations().isEmpty }
        let transport = try XCTUnwrap(remote.current)
        func answer(_ rpc: RPC, with address: String) {
            transport.deliver(Frame(RPCResult(id: rpc.id, RPCMethods.RemoteTailcat.self,
                                              result: .init(address: address))))
        }
        XCTAssertFalse(calls.calls(RPCMethods.RemoteStatus.name).isEmpty)
        answer(try XCTUnwrap(registrations().last), with: initial)
        try await waitUntil(3, "initial address") { self.credentials.address(for: self.homeId) == initial }
        let gate = try XCTUnwrap(engines.tunnelGates[homeId])
        let pages = try XCTUnwrap(engines.loopbackTunnelGates[homeId])
        _ = try await gate.openBridge()
        _ = try await pages.openBridge()
        let count = registrations().count
        transport.deliver(Frame(RemoteChanged(enabled: true, state: .running).asMessage, seq: 1))
        try await waitUntil(3, "refresh pending") { registrations().count > count }
        let delayed = try XCTUnwrap(registrations().last)
        _ = try await connection.client.call(RPCMethods.RemoteSet.self, .init(enabled: true))
        XCTAssertTrue(credentials.address(for: homeId) == replacement)
        XCTAssertFalse(gate.holdsTunnel)
        XCTAssertFalse(pages.holdsTunnel)
        try await waitUntil(3, "both obsolete forwards closed") {
            self.localRPCs.calls(RPCMethods.RemoteForwardClose.name).count == 2
        }
        _ = try await gate.openBridge()
        let forward = try XCTUnwrap(localRPCs.calls(RPCMethods.RemoteForward.name).last)
        XCTAssertTrue(try forward.params(RPCMethods.RemoteForward.self).address == replacement)
        answer(delayed, with: initial)
        _ = try await connection.client.call(RPCMethods.SessionList.self, .init())
        XCTAssertTrue(credentials.address(for: homeId) == replacement)
        XCTAssertTrue(gate.holdsTunnel)
        transport.deliver(Frame(RemoteChanged(enabled: true, state: .running).asMessage, seq: 2))
        try await waitUntil(3, "new registration") { registrations().last?.id != delayed.id }
        let latest = try XCTUnwrap(registrations().last)
        XCTAssertTrue(try latest.params(RPCMethods.RemoteTailcat.self).nodeKey == forwardKey)
        answer(latest, with: final)
        try await waitUntil(3, "renewal") { self.credentials.address(for: self.homeId) == final }
        XCTAssertFalse(gate.holdsTunnel)
        XCTAssertTrue(connection.isConnected)
        assertNoSecretsInTheLog([initial, replacement, final, forwardKey])
    }

    func testOverTheLANTheMacRegistersItsForwardKeyAndReachesTheTailcatAddressThroughItsEngine() async throws {
        try pair(host: "casa.local")
        let local = local!
        makeEngines(local: { local })
        engines.start()

        let identity = try XCTUnwrap(EngineRemoteForward.identity(of: device))
        try await waitUntil(5, "connected over the LAN") { self.engines.state(of: self.homeId) == .connected }
        try await waitUntil(5, "the forward key read") {
            !self.localRPCs.calls(RPCMethods.RemoteForwardKey.name).isEmpty
        }
        try await waitUntil(5, "remote.tailcat with the forward key, and the address kept") {
            self.credentials.address(for: self.homeId) == self.tailcatAddress
        }
        let registered = try XCTUnwrap(remoteRPCs.calls(RPCMethods.RemoteTailcat.name).last)
        XCTAssertEqual(try registered.params(RPCMethods.RemoteTailcat.self).nodeKey, forwardKey,
                       "the key of the local engine's forwards, not a key of the Mac's own")
        let keyCall = try XCTUnwrap(localRPCs.calls(RPCMethods.RemoteForwardKey.name).first)
        XCTAssertEqual(try keyCall.params(RPCMethods.RemoteForwardKey.self).identity, identity)

        // Away from the LAN: the gate opens the local engine's forward to the kept address.
        let gate = try XCTUnwrap(engines.tunnelGates[homeId])
        let port = try await gate.openBridge()
        XCTAssertEqual(port, 4242)
        let forward = try XCTUnwrap(localRPCs.calls(RPCMethods.RemoteForward.name).last)
        let params = try forward.params(RPCMethods.RemoteForward.self)
        XCTAssertEqual(params.address, tailcatAddress)
        XCTAssertEqual(params.identity, identity, "the forward carries the Mac's client identity")
        XCTAssertEqual(try XCTUnwrap(engines.entry(homeId)).addressLine, "casa.local:8765")

        // Forgotten: the forward closes, the gate never opens again, the address goes.
        await engines.forget(homeId)
        try await waitUntil(5, "remote.forward_close") {
            !self.localRPCs.calls(RPCMethods.RemoteForwardClose.name).isEmpty
        }
        XCTAssertNil(engines.tunnelGates[homeId])
        do {
            _ = try await gate.openBridge()
            XCTFail("a retired gate opens no forward")
        } catch {}
        XCTAssertNil(credentials.address(for: homeId))

        assertNoSecretsInTheLog([tailcatAddress, forwardKey])
    }

    func testThePagesTunnelsGoThroughAForwardOfTunnelsApartFromTheKoeWireOne() async throws {
        try pair(host: "casa.local")
        credentials.setAddress(tailcatAddress, for: homeId)
        let local = local!
        makeEngines(local: { local })
        engines.start()

        let koewire = try XCTUnwrap(engines.tunnelGates[homeId])
        let tunnels = try XCTUnwrap(engines.loopbackTunnelGates[homeId])
        XCTAssertFalse(koewire === tunnels)
        let koewirePort = try await koewire.openBridge()
        let tunnelsPort = try await tunnels.openBridge()
        XCTAssertEqual(koewirePort, 4242)
        XCTAssertEqual(tunnelsPort, 4343, "two forwards, not one shared")
        let forwards = try localRPCs.calls(RPCMethods.RemoteForward.name).map { try $0.params(RPCMethods.RemoteForward.self) }
        XCTAssertEqual(forwards.count, 2)
        XCTAssertEqual(forwards.filter { $0.tunnels == true }.count, 1, "only the pages' forward is of tunnels")
        XCTAssertEqual(forwards.filter { $0.tunnels == nil }.count, 1, "the KoeWire connection's forward is a plain one")
        XCTAssertEqual(Set(forwards.map(\.address)), [tailcatAddress])
        XCTAssertEqual(Set(forwards.map(\.identity)), [EngineRemoteForward.identity(of: device)])

        // The connection's tunnels dial the forward of tunnels; the iPhone's, with none, its tunnel's.
        let connection = try XCTUnwrap(engines.connection(for: homeId))
        XCTAssertTrue(HostConnection.tunnelBridge(of: connection.configuration) === tunnels)
        var phone = connection.configuration
        phone.loopbackTunnelBridge = nil
        phone.tunnel = koewire
        XCTAssertTrue(HostConnection.tunnelBridge(of: phone) === koewire)

        // Forgotten: both forwards close and neither gate opens again.
        await engines.forget(homeId)
        try await waitUntil(5, "both forwards closed") {
            self.localRPCs.calls(RPCMethods.RemoteForwardClose.name).count == 2
        }
        XCTAssertNil(engines.loopbackTunnelGates[homeId])
        do {
            _ = try await tunnels.openBridge()
            XCTFail("a retired gate opens no forward")
        } catch {}
    }

    func testALocalEngineWithoutTunnelsGetsAPlainForwardForThePages() async throws {
        let engine = FakeEngine()
        let rpcs = RPCRecorder()
        engine.rpcResponder = { rpc in
            rpcs.append(rpc)
            return RPCResult(id: rpc.id, RPCMethods.RemoteForward.self,
                             result: RemoteForwardResult(forwardID: "forward-1", port: 4444))
        }
        let client = EngineClient(configuration: engine.configuration())
        _ = await client.connect()
        defer { Task { await client.disconnect() } }
        let forward = EngineForwardTunnel(address: tailcatAddress, identity: nil, tunnels: true, local: { client })
        let port = try await forward.openBridge()
        XCTAssertEqual(port, 4444)
        let params = try XCTUnwrap(rpcs.calls(RPCMethods.RemoteForward.name).first).params(RPCMethods.RemoteForward.self)
        XCTAssertNil(params.tunnels, "an engine that does not know the flag is not sent it")
    }

    func testEnginePageSamplesOnlyTheAuthenticatedForward() async throws {
        try pair(host: "casa.local")
        XCTAssertTrue(registry.replaceAddresses([], for: homeId))
        credentials.setAddress(tailcatAddress, for: homeId)
        let client = try XCTUnwrap(local)
        await client.disconnect()
        let fallback = localEngine.rpcResponder
        let calls = localRPCs
        localEngine.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.RemoteForwardRoute.name else { return fallback?(rpc) }
            calls.append(rpc)
            let route: ForwardRoute = calls.calls(rpc.method).count == 1 ? .relay : .direct
            return RPCResult(id: rpc.id, RPCMethods.RemoteForwardRoute.self, result: .init(route: route))
        }
        _ = await client.connect()
        makeEngines(local: { client }, keepGate: true)
        engines.start()
        let host = try XCTUnwrap(engines.connection(for: homeId))
        try await waitUntil(5, "winning peer") { host.connectionPath == .tailcatRelay }
        let pages = try XCTUnwrap(engines.loopbackTunnelGates[homeId])
        _ = try await pages.openBridge()
        host.refreshConnectionPath()
        try await waitUntil(5, "refreshed peer") { host.connectionPath == .tailcatDirect }
        await host.disconnect()
        XCTAssertNotNil(host.presentation.lastRoute())
        XCTAssertEqual(host.connectionPath, .tailcatDirect)
        let ids = try calls.calls(RPCMethods.RemoteForwardRoute.name).map {
            try $0.params(RPCMethods.RemoteForwardRoute.self).forwardID
        }
        XCTAssertEqual(ids, ["forward-1", "forward-1"])
    }

    func testPeerEvidenceBelongsToTheOpeningSessionAndForward() async throws {
        await local.disconnect()
        let client = try XCTUnwrap(local)
        let calls = localRPCs
        let replies: [ForwardRoute?] = [.direct, .relay, nil, .direct, .undetermined, .unknown("future")]
        localEngine.rpcResponder = { rpc in
            calls.append(rpc)
            if rpc.method == RPCMethods.RemoteForward.name {
                return RPCResult(id: rpc.id, RPCMethods.RemoteForward.self,
                                 result: RemoteForwardResult(forwardID: "winner", port: 4242))
            }
            guard rpc.method == RPCMethods.RemoteForwardRoute.name else { return nil }
            let index = calls.calls(rpc.method).count - 1
            guard replies.indices.contains(index), let route = replies[index] else {
                return RPCResult(id: rpc.id, error: RPCError(code: .unavailable, message: ""))
            }
            return RPCResult(id: rpc.id, RPCMethods.RemoteForwardRoute.self,
                             result: RemoteForwardRouteResult(route: route))
        }
        _ = await client.connect()
        let live = EngineForwardTunnel(address: tailcatAddress, identity: nil, local: { client })
        _ = try await live.openBridge()
        let paths: [EngineConnectionPath] = [.tailcatDirect, .tailcatRelay, .tailcat, .tailcatDirect, .tailcat, .tailcat]
        for expected in paths {
            let sample = await live.currentPath()
            XCTAssertEqual(sample, expected)
        }
        await client.disconnect()
        localEngine.welcome.clientID = "another-session"
        _ = await client.connect()
        let stale = await live.currentPath()
        XCTAssertEqual(stale, .tailcat)
        let ids = try calls.calls(RPCMethods.RemoteForwardRoute.name).map {
            try $0.params(RPCMethods.RemoteForwardRoute.self).forwardID
        }
        XCTAssertEqual(ids, Array(repeating: "winner", count: paths.count))
    }

    /// The local engine closes a forward whose port stopped taking connections, under a live
    /// connection: its port then refuses. The dial over it is refused for real (127.0.0.1, no
    /// listener), the forward is forgotten and closed, and the next attempt asks for another.
    func testAForwardWhosePortRefusesIsForgottenAndTheNextAttemptAsksForAnother() async throws {
        let engine = FakeEngine()
        let rpcs = RPCRecorder()
        let ports = [try IOSClientScenarios.closedPort(), try IOSClientScenarios.closedPort()]
        engine.rpcResponder = { rpc in
            rpcs.append(rpc)
            if rpc.method == RPCMethods.RemoteForwardClose.name {
                return RPCResult(id: rpc.id, RPCMethods.RemoteForwardClose.self, result: RemoteForwardCloseResult())
            }
            let n = rpcs.calls(RPCMethods.RemoteForward.name).count
            return RPCResult(id: rpc.id, RPCMethods.RemoteForward.self,
                             result: RemoteForwardResult(forwardID: "forward-\(n)", port: Int64(ports[min(n, 2) - 1])))
        }
        let client = EngineClient(configuration: engine.configuration())
        _ = await client.connect()
        defer { Task { await client.disconnect() } }
        let address: String = tailcatAddress
        let forward = EngineForwardTunnel(address: address, identity: nil, local: { client })
        let gate = EngineTunnelGate(source: { (address, { forward }) })
        let device = device!
        let dial = EngineDialTransport(direct: [], tunnel: gate, make: { bridge in
            EngineTCPTransport(primary: bridge, identity: device, trust: .pinned(Data([1])))
        })

        do {
            try await dial.testGreeting()
            XCTFail("nothing listens on the forward's port")
        } catch {
            XCTAssertTrue((error as? EngineTransportError)?.isRefused == true, "\(error)")
        }
        let closes = try rpcs.calls(RPCMethods.RemoteForwardClose.name).map { try $0.params(RPCMethods.RemoteForwardClose.self) }
        XCTAssertEqual(closes.map(\.forwardID), ["forward-1"], "the refused forward is closed in case the engine still lists it")

        let port = try await gate.openBridge()
        XCTAssertEqual(port, ports[1], "the next attempt asks for a new forward, not the refused port")
        XCTAssertEqual(rpcs.calls(RPCMethods.RemoteForward.name).count, 2)

        // A refusal of a port that is no longer the forward's changes nothing.
        await gate.bridgeRefused(port: ports[0])
        let again = try await gate.openBridge()
        XCTAssertEqual(again, ports[1])
        XCTAssertEqual(rpcs.calls(RPCMethods.RemoteForward.name).count, 2)
    }

    func testTheProxyFollowsTheRemoteEnginesConnectionAndForgetsItWithItsStores() async throws {
        try pair(host: "casa.local")
        remote.welcome.capabilities.append(.localhostTunnel)
        let suite = "koe-mac-tailcat-preview-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        addTeardownBlock { UserDefaults().removePersistentDomain(forName: suite) }
        var removedStores: [UUID] = []
        let stores = MacRemotePreviewStores(defaults: defaults) { removedStores.append($0) }
        let proxy = MacLoopbackProxy()
        addTeardownBlock { proxy.stop() }
        let preview = MacRemotePreview(proxy: proxy, stores: stores)
        let local = local!
        makeEngines(local: { local }, preview: preview)
        engines.start()

        try await waitUntil(5, "connected over the LAN") { self.engines.state(of: self.homeId) == .connected }
        try await waitUntil(5, "the engine registered with the proxy, open to tunnels") {
            proxy.isEngineAvailable(self.homeId)
        }
        XCTAssertEqual(preview.engineIDs[homeId], remote.welcome.engine.engineID, "the alias is the welcome's engine_id")
        let session = UUID()
        let opened = await preview.openPage(engine: homeId, session: session)
        let page = try XCTUnwrap(opened)

        // Gone offline: its tunnels are cut and refused.
        remote.openError = .connectionFailed(posixCode: nil, description: "down for the test")
        remote.current?.cut()
        try await waitUntil(5, "closed to tunnels while offline") { !proxy.isEngineAvailable(self.homeId) }
        remote.openError = nil
        engines.networkMayHaveChanged(reason: "test")
        try await waitUntil(5, "open again once back") { proxy.isEngineAvailable(self.homeId) }

        // Forgotten: its pages close first, then its stores go.
        var closing: [UUID] = []
        engines.onForgettingEngine = { closing.append($0) }
        await engines.forget(homeId)
        XCTAssertEqual(closing, [homeId])
        XCTAssertFalse(proxy.isEngineAvailable(homeId))
        XCTAssertNil(preview.engineIDs[homeId])
        XCTAssertEqual(removedStores, [page.id])
        XCTAssertTrue(stores.identifiers(of: homeId).isEmpty)
    }

    func testAnEngineOnlyReachableByTailcatWaitsForTheLocalEngineAndShowsRemoteAccess() async throws {
        try pair(host: "")
        credentials.setAddress(tailcatAddress, for: homeId)
        struct LocalEngineDown: Error {}
        makeEngines(local: { throw LocalEngineDown() }, lanFake: false)
        engines.start()

        let entry = try XCTUnwrap(engines.entry(homeId))
        XCTAssertEqual(entry.addressLine, L10n.enginesRemoteAccess, "never the tc address")
        let gate = try XCTUnwrap(engines.tunnelGates[homeId])
        do {
            _ = try await gate.openBridge()
            XCTFail("no forward without the local engine")
        } catch {}
        try await waitUntil(5, "tried, and not connected") {
            self.engines.connection(for: self.homeId) != nil && self.engines.state(of: self.homeId) != .connected
        }
        XCTAssertFalse(remoteRPCs.calls(RPCMethods.RemoteTailcat.name).count > 0)
        assertNoSecretsInTheLog([tailcatAddress])
    }

    func testThePageQualifiesOnlyKnownPaths() {
        XCTAssertEqual(MacEngines.pathName(.tailcatRelay), L10n.connectionPathTailcatRelay)
        XCTAssertEqual(MacEngines.pathName(.tailcatDirect), L10n.connectionPathTailcatDirect)
        XCTAssertEqual(MacEngines.pathName(.lan), L10n.connectionPathLan)
        XCTAssertEqual(MacEngines.pathName(.tailscale), L10n.connectionPathVpn(vpn: L10n.connectionPathTailscale))
    }

    func testPairingALinkWithTailcatGoesThroughTheLocalEnginesForward() throws {
        makeEngines(local: nil)
        XCTAssertNil(engines.pairingEnvironment().makeTunnel, "without the local engine, no tunnel")

        let local = local!
        makeEngines(local: { local })
        let environment = engines.pairingEnvironment()
        let makeTunnel = try XCTUnwrap(environment.makeTunnel)
        XCTAssertNil(makeTunnel(tailcatAddress, Data(count: 32)), "the identity comes first")
        _ = try environment.identity()
        XCTAssertTrue(makeTunnel(tailcatAddress, Data(count: 32)) is EngineForwardTunnel)
    }

    func testAddEngineListsTheDiscoveredEnginesButNotTheMacsOwn() throws {
        let browser = MacBrowser()
        let endpoint = NWEndpoint.service(name: "x", type: "_koecode._tcp", domain: "local.", interface: nil)
        browser.showForScreenshots([
            .init(id: "a", name: "Servidor", endpoint: endpoint),
            .init(id: "b", name: "Este Mac", endpoint: endpoint),
            .init(id: "c", name: "Este Mac (2)", endpoint: endpoint),
        ])
        XCTAssertEqual(browser.shownServices.map(\.name), ["Servidor", "Este Mac", "Este Mac (2)"])

        // A collision leaves the original name available for another engine.
        browser.hidesService = { $0 == "Este Mac (2)" }
        XCTAssertEqual(browser.shownServices.map(\.name), ["Servidor", "Este Mac"])
    }

    /// The app's log entries since the test started carry none of `secrets`.
    private func assertNoSecretsInTheLog(_ secrets: [String], file: StaticString = #filePath, line: UInt = #line) {
        guard let store = try? OSLogStore(scope: .currentProcessIdentifier),
              let entries = try? store.getEntries(at: store.position(date: started)) else {
            return XCTFail("the process log cannot be read", file: file, line: line)
        }
        for entry in entries {
            for secret in secrets where entry.composedMessage.contains(secret) {
                XCTFail("a log entry carries a secret", file: file, line: line)
            }
        }
    }
}
