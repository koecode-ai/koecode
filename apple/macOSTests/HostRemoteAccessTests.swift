// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The device's side of the engine's remote access: `remote.tailcat` after each authenticated
/// `welcome` and each `remote.changed` that matters; the tunnel gate
/// the app's lifecycle opens and closes; the links to the engine's localhost.
@MainActor
final class HostRemoteAccessTests: XCTestCase {
    private var identityRoot: URL?

    override func tearDown() async throws {
        if let identityRoot { try? FileManager.default.removeItem(at: identityRoot) }
        try await super.tearDown()
    }

    /// What the in-memory engine was asked, and what `remote.status` and `remote.tailcat` answer:
    /// remote access is on while there is an address.
    final class RemoteEngine: @unchecked Sendable {
        private let lock = NSLock()
        private var _methods: [String] = []
        private var _nodeKeys: [String] = []
        private var _address: String?
        var methods: [String] { lock.withLock { _methods } }
        var nodeKeys: [String] { lock.withLock { _nodeKeys } }
        var address: String? {
            get { lock.withLock { _address } }
            set { lock.withLock { _address = newValue } }
        }

        func answer(_ rpc: RPC) -> RPCResult? {
            lock.withLock { _methods.append(rpc.method) }
            if rpc.method == RPCMethods.RemoteStatus.name {
                let isOn = address != nil
                let status = RemoteStatus(enabled: isOn, state: isOn ? .running : .off, forwardNodeKey: HostRemoteAccessTests.nodeKey)
                return RPCResult(id: rpc.id, RPCMethods.RemoteStatus.self, result: .init(status: status))
            }
            guard rpc.method == RPCMethods.RemoteTailcat.name else { return nil }
            if case .string(let key)? = rpc.params?["node_key"] { lock.withLock { _nodeKeys.append(key) } }
            return RPCResult(id: rpc.id, RPCMethods.RemoteTailcat.self, result: RemoteTailcatResult(address: address))
        }

        var remoteCalls: [String] { methods.filter { $0.hasPrefix("remote.") } }
    }

    /// Where the host keeps the address it gets.
    final class SavedAddress: @unchecked Sendable {
        private let lock = NSLock()
        private var _saves: [String?] = []
        var saves: [String?] { lock.withLock { _saves } }
        func save(_ address: String?) { lock.withLock { _saves.append(address) } }
    }

    private struct Rig {
        let host: HostConnection
        let fake: FakeEngine
        let engine: RemoteEngine
        let saved: SavedAddress
    }

    private static let nodeKey = "nodekey:" + String(repeating: "ab", count: 32)

    /// How many times the host asked for the node key and forgot the engine's route.
    final class RouteCalls: @unchecked Sendable {
        private let lock = NSLock()
        private var _keyReads = 0
        private var _forgets = 0
        var keyReads: Int { lock.withLock { _keyReads } }
        var forgets: Int { lock.withLock { _forgets } }
        func readKey() { lock.withLock { _keyReads += 1 } }
        func forget() { lock.withLock { _forgets += 1 } }
    }

    private func rig(capabilities: [Capability] = [], enabled: Bool = true,
                     authenticated: Bool = true, calls: RouteCalls = RouteCalls()) async throws -> Rig {
        let fake = FakeEngine()
        var welcome = FakeEngine.makeWelcome(authenticated: authenticated)
        welcome.capabilities = capabilities
        fake.welcome = welcome
        let engine = RemoteEngine()
        engine.address = enabled ? try TailcatLinkTests.address() : nil
        fake.rpcResponder = { engine.answer($0) }
        let saved = SavedAddress()

        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("remote-access-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        identityRoot = root
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        var configuration = HostConnection.Configuration(primary: EngineTCPEndpoint(host: "mac.local", port: 1),
                                                         fallback: nil, identity: identity.device,
                                                         trust: .pinned(identity.certificateDER),
                                                         client: IOSClientScenarios.phoneInfo())
        configuration.timing.handshakeTimeout = .seconds(2)
        configuration.remoteAccess = HostRemoteAccess(nodeKey: { calls.readKey(); return Self.nodeKey }) {
            saved.save($0)
        }
        configuration.forgetRemoteRoute = { calls.forget() }
        let factory = fake.factory
        configuration.wrapTransport = { _ in factory() }
        let host = HostConnection(configuration: configuration, appState: nil)
        addTeardownBlock { await host.stop() }
        let state = await host.connect()
        if authenticated { XCTAssertTrue(state.isConnected, "not connected: \(state)") }
        return Rig(host: host, fake: fake, engine: engine, saved: saved)
    }

    func testReplacementBeforeClose() async throws {
        let rig = try await rig()
        let replacement = try TailcatLinkTests.address()
        let status = RemoteStatus(enabled: true, state: .starting, address: replacement, forwardNodeKey: Self.nodeKey)
        let transport = try XCTUnwrap(rig.fake.current)
        rig.fake.rpcResponder = { [weak transport] rpc in
            guard rpc.method == RPCMethods.RemoteSet.name else { return nil }
            transport?.deliver(Frame(RemoteChanged(enabled: true, state: .starting).asMessage, seq: 1))
            transport?.deliver(Frame(RPCResult(id: rpc.id, RPCMethods.RemoteSet.self, result: .init(status: status))))
            transport?.deliver(Frame(Close(code: .slowConsumer, message: "")))
            return nil
        }
        _ = try await rig.host.client.call(RPCMethods.RemoteSet.self, .init(enabled: true))
        XCTAssertTrue(rig.saved.saves.last == replacement)
    }

    func testRotationLearnsReplacementBeforeTheOldTunnelCloses() async throws {
        let rig = try await rig()
        let transport = try XCTUnwrap(rig.fake.current)
        let model = rig.host.settings
        transport.deliver(Frame(RemoteChanged(enabled: true, state: .running).asMessage, seq: 1))
        try await waitUntil(3, "remote enabled") { model.canEdit(.rotate) }
        let address = try TailcatLinkTests.address()
        let status = RemoteStatus(enabled: true, state: .starting, address: address, forwardNodeKey: Self.nodeKey)
        rig.fake.rpcResponder = { [weak transport] rpc in
            guard rpc.method == RPCMethods.RemoteRotate.name else { return nil }
            transport?.deliver(Frame(RemoteChanged(enabled: true, state: .starting).asMessage, seq: 2))
            transport?.deliver(Frame(RPCResult(id: rpc.id, RPCMethods.RemoteRotate.self, result: .init(status: status))))
            transport?.deliver(Frame(Close(code: .slowConsumer, message: "")))
            return nil
        }
        let accepted = await model.apply(.rotate)
        XCTAssertTrue(accepted)
        XCTAssertTrue(rig.saved.saves.last == address)
        XCTAssertEqual(model.remote?.state, .starting)
        XCTAssertNil(model.remote?.address)
        XCTAssertNil(model.failure)
    }

    func testAWelcomeRegistersTheNodeKeyAndKeepsTheAddress() async throws {
        let rig = try await rig()
        try await waitUntil(3, "remote.tailcat") { rig.saved.saves.count == 1 }
        XCTAssertEqual(rig.engine.nodeKeys, [Self.nodeKey])
        XCTAssertTrue(rig.saved.saves == [rig.engine.address])
    }

    func testAnEngineWithRemoteAccessOffClearsTheAddress() async throws {
        let rig = try await rig(enabled: false)
        try await waitUntil(3, "the address cleared") { rig.saved.saves.count == 1 }
        XCTAssertEqual(rig.saved.saves, [nil])
        XCTAssertEqual(rig.engine.nodeKeys, [], "nothing to register while it is off")
    }

    func testRemoteChangedRunningAsksForTheAddressAgain() async throws {
        let rig = try await rig()
        try await waitUntil(3, "the first remote.tailcat") { rig.saved.saves.count == 1 }
        let first = rig.engine.address
        let rotated = try TailcatLinkTests.address()
        rig.engine.address = rotated
        // While `starting` the address kept stands.
        rig.fake.current?.deliver(Frame(RemoteChanged(enabled: true, state: .starting).asMessage, seq: 1))
        rig.fake.current?.deliver(Frame(RemoteChanged(enabled: true, state: .running).asMessage, seq: 2))
        try await waitUntil(3, "remote.tailcat after remote.changed") { rig.saved.saves.count == 2 }
        rig.engine.address = nil
        rig.fake.current?.deliver(Frame(RemoteChanged(enabled: false, state: .off).asMessage, seq: 3))
        try await waitUntil(3, "the address cleared after turning off") { rig.saved.saves.count == 3 }
        XCTAssertTrue(rig.saved.saves == [first, rotated, nil])
        XCTAssertEqual(rig.engine.nodeKeys, Array(repeating: Self.nodeKey, count: 2), "always the same key")
    }

    /// A `close` with `revoked` forgets the engine's address and node key once; nothing asks
    /// for the key again.
    func testARevocationForgetsTheRouteOnce() async throws {
        let calls = RouteCalls()
        let rig = try await rig(calls: calls)
        try await waitUntil(3, "remote.tailcat") { rig.saved.saves.count == 1 }
        XCTAssertEqual(calls.forgets, 0)
        let reads = calls.keyReads
        rig.fake.current?.deliver(Frame(Close(code: .revoked, message: "device revoked")))
        try await waitUntil(3, "revoked") { rig.host.status == .revoked }
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(calls.forgets, 1)
        XCTAssertEqual(calls.keyReads, reads, "no key asked for after the revocation")
    }

    /// A device the engine does not authenticate never asks for its node key, so a revoked
    /// entry dialled again makes none.
    func testAnUnauthenticatedWelcomeNeverReadsTheNodeKey() async throws {
        let calls = RouteCalls()
        let rig = try await rig(authenticated: false, calls: calls)
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(calls.keyReads, 0)
        XCTAssertEqual(rig.engine.remoteCalls, [])
    }

    func testALinkToTheEnginesLocalhostOpensInThePreviewAsItIs() async throws {
        // Connected at `mac.local`: the link is not rewritten to the host this device dialled,
        // nor replaced by a page; the preview loads it and the engine's port mirror serves it.
        let rig = try await rig(capabilities: [.localhostTunnel])
        let url = try XCTUnwrap(URL(string: "http://127.0.0.1:5173/x?a=1"))
        XCTAssertEqual(rig.host.deviceEffects.linkDestination(url), .preview(url))
        XCTAssertEqual(rig.host.deviceEffects.loadedURL(url), url)
        let web = try XCTUnwrap(URL(string: "https://example.com/"))
        XCTAssertEqual(rig.host.deviceEffects.linkDestination(web), .browser(web))
    }

    // MARK: The tunnel gate

    final class TunnelMaker: @unchecked Sendable {
        private let lock = NSLock()
        private var _address: String? = "tc-one"
        private var _made: [(address: String, tunnel: FakeEngineTunnel)] = []
        var address: String? {
            get { lock.withLock { _address } }
            set { lock.withLock { _address = newValue } }
        }
        var made: [FakeEngineTunnel] { lock.withLock { _made.map(\.tunnel) } }
        /// The address each tunnel was made for.
        var addresses: [String] { lock.withLock { _made.map(\.address) } }

        func gate() -> EngineTunnelGate {
            EngineTunnelGate { [self] in
                guard let address else { return nil }
                return (address, { [self] in
                    let tunnel = FakeEngineTunnel()
                    lock.withLock { _made.append((address, tunnel)) }
                    return tunnel
                })
            }
        }
    }

    func testWithdrawalLeavesTheWinningStreamUntilItsReplyButRefusesNewFlows() async throws {
        let maker = TunnelMaker()
        let gate = maker.gate()
        let preview = maker.gate()
        _ = try await preview.openBridge()
        let dial = EngineDialTransport(direct: [], tunnel: gate) { endpoint in
            EngineDialTransportTests.FakeTransport(delay: .zero, endpoint: endpoint)
        }
        try await dial.testGreeting()
        maker.address = nil
        gate.invalidateObsoleteBridge()
        preview.invalidateObsoleteBridge()
        XCTAssertFalse(preview.holdsTunnel)
        XCTAssertTrue(gate.holdsTunnel)
        do {
            _ = try await gate.openBridge()
            XCTFail("Withdrawn route accepted another flow")
        } catch is EngineTunnelGate.Unavailable {}
        XCTAssertTrue(gate.holdsTunnel)
        dial.close()
        XCTAssertFalse(gate.holdsTunnel)
    }

    func testTheGateReusesTheTunnelAndForwardsNetworkChanges() async throws {
        let maker = TunnelMaker()
        let gate = maker.gate()
        _ = try await gate.openBridge()
        _ = try await gate.openBridge()
        XCTAssertEqual(maker.made.count, 1)
        await gate.notifyNetworkChanged()
        XCTAssertEqual(maker.made.first?.networkChanges, 1)
        let path = await gate.currentPath()
        XCTAssertEqual(path, .tailcatDirect)
    }

    func testSuspendClosesTheTunnelUntilResume() async throws {
        let maker = TunnelMaker()
        let gate = maker.gate()
        _ = try await gate.openBridge()
        await gate.suspend().value
        XCTAssertEqual(maker.made.first?.closes, 1)
        XCTAssertFalse(gate.holdsTunnel)
        do {
            _ = try await gate.openBridge()
            XCTFail("a suspended gate opened a tunnel")
        } catch {}
        XCTAssertEqual(maker.made.count, 1, "no tunnel made while suspended")
        gate.resume()
        _ = try await gate.openBridge()
        XCTAssertEqual(maker.made.count, 2)
        XCTAssertTrue(gate.holdsTunnel)
    }

    /// The app goes to the background (the gate is suspended) and comes back at once (resumed):
    /// the gate must stay open in the foreground, whatever moment the suspension's closing of the
    /// tunnel ends at, or no attempt gets a tunnel again until the next background.
    func testResumeRightAfterSuspendLeavesTheGateOpen() async throws {
        let maker = TunnelMaker()
        let gate = maker.gate()
        _ = try await gate.openBridge()

        // What `enterBackground()` and then `enterForeground()` do, back to back on the main actor.
        gate.suspend()
        gate.resume()

        try await Task.sleep(for: .milliseconds(100))
        XCTAssertTrue(gate.isOpenAllowed, "the gate stayed suspended in the foreground")
        _ = try await gate.openBridge()
        XCTAssertEqual(maker.made.count, 2, "a new tunnel after the suspension")
    }

    func testRetireNeverOpensAgain() async throws {
        let maker = TunnelMaker()
        let gate = maker.gate()
        _ = try await gate.openBridge()
        await gate.retire()
        gate.resume()
        do {
            _ = try await gate.openBridge()
            XCTFail("a retired gate opened a tunnel")
        } catch {}
        XCTAssertEqual(maker.made.count, 1)
        XCTAssertEqual(maker.made.first?.closes, 1)
        XCTAssertFalse(gate.isOpenAllowed)
    }

    func testANewAddressReplacesTheTunnelAndNoneClosesIt() async throws {
        let maker = TunnelMaker()
        let gate = maker.gate()
        _ = try await gate.openBridge()
        maker.address = "tc-two"
        _ = try await gate.openBridge()
        XCTAssertEqual(maker.addresses, ["tc-one", "tc-two"])
        XCTAssertEqual(maker.made[0].closes, 1, "the old address's tunnel closes")
        maker.address = nil
        do {
            _ = try await gate.openBridge()
            XCTFail("a tunnel with no address")
        } catch {}
        XCTAssertEqual(maker.made[1].closes, 1)
        XCTAssertFalse(gate.holdsTunnel)
    }
}
