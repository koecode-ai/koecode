// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// Pairing with a link in the dial order of every connection: the link's hosts first, its
/// Tailcat tunnel in parallel when they do not answer, the token only over a connection whose
/// certificate has the link's `fp`, and a single `pairing.claim`. In-memory engines
/// (`FakeEngine`) and a tunnel double: no socket, no keychain.
final class LinkPairingDialTests: XCTestCase {
    private var root: URL!

    override func setUpWithError() throws {
        try super.setUpWithError()
        root = FileManager.default.temporaryDirectory.appendingPathComponent("link-dial-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        let root = root!
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
    }

    final class Keys: @unchecked Sendable {
        private let lock = NSLock()
        private var _keys: [Data] = []
        var keys: [Data] { lock.withLock { _keys } }
        func add(_ key: Data) { lock.withLock { _keys.append(key) } }
    }

    @MainActor
    func testOpenWithoutWelcomeLosesToSecondHost() async throws {
        let rig = try Rig(test: self, root: root)
        let silent = rig.engine(certificate: rig.engineCertificate)
        silent.silent = true
        let live = rig.engine(certificate: rig.engineCertificate)
        let flow = rig.flow(hosts: ["first.local": (silent, rig.engineCertificate),
                                    "second.local": (live, rig.engineCertificate)],
                            bridge: nil, tunnel: FakeEngineTunnel(), keys: Keys())
        await flow.pair(linkText: try rig.link(hosts: ["first.local", "second.local"]).absoluteString)
        XCTAssertEqual(flow.phase, .success)
        XCTAssertEqual(silent.transports.map(\.closeCalls), [1, 1])
        XCTAssertTrue(rig.claims(silent).isEmpty)
        XCTAssertEqual(rig.claims(live).count, 1)
        XCTAssertEqual(live.transports.count, 2)
    }

    @MainActor
    func testLostClaimResponseDoesNotReplay() async throws {
        let rig = try Rig(test: self, root: root)
        let live = rig.engine(certificate: rig.engineCertificate)
        live.rpcResponder = { _ in live.current?.cut(); return nil }
        let flow = rig.flow(hosts: ["first.local": (live, rig.engineCertificate)],
                            bridge: (live, rig.engineCertificate), tunnel: FakeEngineTunnel(), keys: Keys())
        await flow.pair(linkText: try rig.link(hosts: ["first.local"]).absoluteString)
        try await Task.sleep(for: .milliseconds(600))
        XCTAssertEqual(rig.claims(live).count, 1)
        XCTAssertEqual(live.transports.count, 1)
        let retry = rig.flow(hosts: [:], bridge: (live, rig.engineCertificate), tunnel: FakeEngineTunnel(), keys: Keys())
        await retry.pair(linkText: try rig.link(hosts: []).absoluteString)
        XCTAssertEqual(rig.claims(live).count, 1)
        XCTAssertEqual(retry.phase, .failed(.linkUsed))
        XCTAssertTrue(rig.sandbox.registry.macs.isEmpty)
    }


    @MainActor
    func testSlowSilentBridgeExpiresAfterOpenForBothModes() async throws {
        let rig = try Rig(test: self, root: root)
        let silent = rig.engine(certificate: rig.engineCertificate)
        silent.silent = true
        let tunnel = FakeEngineTunnel(delay: .seconds(11))
        let flow = rig.flow(hosts: [:], bridge: (silent, rig.engineCertificate), tunnel: tunnel, keys: Keys())
        let link = try rig.link(hosts: [])
        var config = HostConnection.Configuration(direct: [], identity: rig.phone.device,
            trust: .pinned(rig.engineCertificate), client: IOSClientScenarios.phoneInfo())
        config.tunnel = FakeEngineTunnel(delay: .seconds(11))
        config.wrapTransport = { _ in silent.factory() }
        let host = HostConnection(configuration: config, appState: nil)
        let start = ContinuousClock.now
        let connecting = Task { await host.connect() }
        await flow.pair(linkText: link.absoluteString)
        let elapsed = start.duration(to: .now)
        let state = await connecting.value
        await host.stop()
        XCTAssertEqual(flow.phase, .failed(.unreachable))
        XCTAssertEqual(state, .disconnected(.handshakeTimedOut))
        XCTAssertGreaterThanOrEqual(elapsed, .seconds(21))
        XCTAssertLessThan(elapsed, .seconds(25))
        XCTAssertEqual(silent.transports.count, 2)
        for peer in silent.transports {
            XCTAssertTrue((9.9...14).contains(Date().timeIntervalSince(peer.createdAt)))
            XCTAssertEqual(peer.sentFrames.count, 1)
            XCTAssertEqual(peer.closeCalls, 1)
        }
        XCTAssertTrue(rig.claims(silent).isEmpty)
    }

    /// A real TLS listener requests a device certificate. Refuse the upgrade so even the
    /// matching control stops before KoeWire. Repeat against the same socket with a bad pin.
    @MainActor
    func testLinkChecksTrustBeforeClientAuthentication() async throws {
        let rig = try Rig(test: self, root: root)
        let peer = try await FakeTunnelEngine.start(identity: IOSTestIdentity.make(commonName: "Peer", in: root))
        defer { peer.stop() }
        peer.answer = { _ in .status(403) }
        let fp = try XCTUnwrap(PairingLink.spkiFingerprint(ofCertificateDER: peer.certificateDER))
        for bridge in [false, true] {
            for matches in [true, false] {
                let port = peer.endpoint.port
                let tunnel = FakeEngineTunnel(port: port)
                var environment = EnginePairingFlow.Environment(identity: { rig.phone.device },
                    deviceName: "Test", client: IOSClientScenarios.phoneInfo())
                environment.makeTunnel = { _, _ in tunnel }
                let flow = EnginePairingFlow(environment: environment, macRegistry: rig.sandbox.registry,
                                             pins: rig.sandbox.pins)
                defer { flow.cancel() }
                var link = try rig.link(hosts: bridge ? [] : [peer.endpoint.host])
                if !bridge { link.tailcat = nil }
                link.port = port
                if matches { link.fingerprint = fp }
                let before = (peer.accepted, peer.clientCertificates.count, peer.requests.count,
                              peer.bytesReceived, peer.readsEnded)
                await flow.pair(linkText: link.absoluteString)
                XCTAssertEqual(peer.accepted, before.0 + 1)
                if matches {
                    XCTAssertEqual(peer.clientCertificates.last, rig.phone.certificateDER)
                    XCTAssertEqual(peer.clientCertificates.count, before.1 + 1)
                    XCTAssertEqual(peer.requests.count, before.2 + 1)
                    XCTAssertTrue(String(decoding: try XCTUnwrap(peer.requests.last), as: UTF8.self).hasPrefix("GET / "))
                } else {
                    XCTAssertEqual(flow.phase, .failed(.linkMismatch))
                    for _ in 0..<100 where peer.readsEnded == before.4 && peer.requests.count == before.2 {
                        try await Task.sleep(for: .milliseconds(10))
                    }
                    XCTAssertEqual(peer.readsEnded, before.4 + 1)
                    XCTAssertEqual(peer.clientCertificates.count, before.1)
                    XCTAssertEqual(peer.requests.count, before.2)
                    XCTAssertEqual(peer.bytesReceived, before.3)
                }
            }
        }
    }

    /// A link whose hosts are dead pairs through the tunnel, and the entry keeps the link's `tc`.
    @MainActor
    func test_deadHosts_pairThroughTheTunnel() async throws {
        let rig = try Rig(test: self, root: root)
        let engine = rig.engine(certificate: rig.engineCertificate)
        let tunnel = FakeEngineTunnel(port: 50_123)
        let keys = Keys()
        let flow = rig.flow(hosts: ["10.0.0.9": nil], bridge: (engine, rig.engineCertificate), tunnel: tunnel, keys: keys)

        let link = try rig.link(hosts: ["10.0.0.9", "studio.local", "studio.ts.net", "studio.example"])
        await flow.pair(linkText: link.absoluteString)

        XCTAssertEqual(flow.phase, .success)
        XCTAssertEqual(rig.claims(engine).count, 1, "one pairing.claim, over the tunnel")
        let mac = try XCTUnwrap(rig.sandbox.registry.macs.first)
        XCTAssertEqual(mac.routes.source, .link(link.endpoints))
        XCTAssertEqual(mac.port, link.port)
        XCTAssertNil(mac.remoteHost)
        XCTAssertEqual(mac.localHost, "10.0.0.9", "the entry keeps the link's host for the LAN")
        XCTAssertEqual(rig.sandbox.registry.tailcatCredentials.address(for: mac.id), rig.address)
        XCTAssertEqual(keys.keys.count, 1)
        XCTAssertEqual(rig.sandbox.registry.tailcatCredentials.nodePrivateKey(for: mac.id), keys.keys.first,
                       "the key used while pairing is the entry's")
        try await Task.sleep(for: .milliseconds(50))
        XCTAssertGreaterThanOrEqual(tunnel.closes, 1, "no tunnel stays open after pairing")
    }

    /// A link with only `tc` (no hosts) pairs through the tunnel too.
    @MainActor
    func testConfirmedTunnelLinkRepairsTheChosenEntry() async throws {
        let rig = try Rig(test: self, root: root)
        let engine = rig.engine(certificate: rig.engineCertificate)
        let entry = PairedMac(id: UUID(), name: "Studio", routes: EngineRoutes(source: .link([])),
                              port: 9, deviceId: UUID(), addedAt: .now, engineId: engine.welcome.engine.engineID)
        XCTAssertTrue(rig.sandbox.registry.add(entry))
        let flow = rig.flow(hosts: [:], bridge: (engine, rig.engineCertificate),
                            tunnel: FakeEngineTunnel(port: 50_123), keys: Keys())
        flow.offerLink(try rig.link(hosts: []).absoluteString)
        flow.pairWithLink(repairing: entry.id)
        for _ in 0..<200 where flow.phase != .success { try await Task.sleep(for: .milliseconds(20)) }
        XCTAssertEqual(flow.pairedMac?.id, entry.id)
        XCTAssertEqual(rig.sandbox.registry.macs.map(\.id), [entry.id])
        XCTAssertEqual(rig.claims(engine).count, 1)
    }

    @MainActor
    func test_linkWithOnlyTailcat_pairs() async throws {
        let rig = try Rig(test: self, root: root)
        let engine = rig.engine(certificate: rig.engineCertificate)
        let flow = rig.flow(hosts: [:], bridge: (engine, rig.engineCertificate), tunnel: FakeEngineTunnel(port: 50_123), keys: Keys())

        await flow.pair(linkText: try rig.link(hosts: []).absoluteString)
        XCTAssertEqual(flow.pairedMac?.routes.snapshot, [])
        XCTAssertEqual(flow.pairedMac?.port, 9)

        XCTAssertEqual(flow.phase, .success)
        XCTAssertEqual(rig.claims(engine).count, 1)
    }

    /// A LAN host that answers wins: the tunnel never opens and the claim goes over the LAN.
    @MainActor
    func test_answeringLAN_winsAndTheTunnelNeverOpens() async throws {
        let rig = try Rig(test: self, root: root)
        let engine = rig.engine(certificate: rig.engineCertificate)
        let tunnel = FakeEngineTunnel(port: 50_123)
        let flow = rig.flow(hosts: ["192.168.1.20": (engine, rig.engineCertificate)], bridge: nil, tunnel: tunnel,
                            keys: Keys())

        await flow.pair(linkText: try rig.link(hosts: ["192.168.1.20"]).absoluteString)

        XCTAssertEqual(flow.phase, .success)
        XCTAssertEqual(rig.claims(engine).count, 1)
        XCTAssertEqual(tunnel.opens.count, 0, "the LAN answered within the tunnel's delay")
        XCTAssertEqual(rig.sandbox.registry.macs.first?.localHost, "192.168.1.20")
    }

    /// Another engine on the LAN host and on the tunnel: the token never goes out, nothing is
    /// saved, and no node key is left behind.
    @MainActor
    func test_anotherEngineEverywhere_sendsNoToken() async throws {
        let rig = try Rig(test: self, root: root)
        let other = try IOSTestIdentity.make(commonName: "Other engine", in: root).certificateDER
        let lan = rig.engine(certificate: other)
        let bridged = rig.engine(certificate: other)
        let flow = rig.flow(hosts: ["192.168.1.20": (lan, other)], bridge: (bridged, other), tunnel: FakeEngineTunnel(port: 50_123), keys: Keys())

        await flow.pair(linkText: try rig.link(hosts: ["192.168.1.20"]).absoluteString)

        XCTAssertEqual(flow.phase, .failed(.linkMismatch))
        XCTAssertTrue(rig.claims(lan).isEmpty)
        XCTAssertTrue(rig.claims(bridged).isEmpty)
        XCTAssertTrue(rig.sentFrames(lan).isEmpty, "no hello to an engine that is not the link's")
        XCTAssertTrue(rig.sandbox.registry.macs.isEmpty)
        XCTAssertTrue(rig.sandbox.pins.trustedDevices.isEmpty)
    }

    /// Another engine on the LAN host, the link's engine through the tunnel: the tunnel's
    /// connection, the only one with the link's `fp`, sends the only claim.
    @MainActor
    func test_anotherEngineOnTheLAN_claimsOnlyThroughTheTunnel() async throws {
        let rig = try Rig(test: self, root: root)
        let other = try IOSTestIdentity.make(commonName: "Other engine", in: root).certificateDER
        let lan = rig.engine(certificate: other)
        let bridged = rig.engine(certificate: rig.engineCertificate)
        let flow = rig.flow(hosts: ["192.168.1.20": (lan, other)], bridge: (bridged, rig.engineCertificate),
                            tunnel: FakeEngineTunnel(port: 50_123), keys: Keys())

        await flow.pair(linkText: try rig.link(hosts: ["192.168.1.20"]).absoluteString)

        XCTAssertEqual(flow.phase, .success)
        XCTAssertTrue(rig.claims(lan).isEmpty)
        XCTAssertEqual(rig.claims(bridged).count, 1)
    }

    /// Hosts and tunnel all failing: unreachable, and no node key left for an entry never saved.
    @MainActor
    func test_nothingAnswers_leavesNoKey() async throws {
        let rig = try Rig(test: self, root: root)
        let keys = Keys()
        let flow = rig.flow(hosts: ["10.0.0.9": nil], bridge: nil, tunnel: FakeEngineTunnel(fails: true), keys: keys)

        let link = try rig.link(hosts: ["10.0.0.9", "studio.local", "studio.ts.net", "studio.example"])
        await flow.pair(linkText: link.absoluteString)

        XCTAssertEqual(flow.phase, .failed(.unreachable))
        XCTAssertEqual(keys.keys.count, 1)
        XCTAssertTrue(rig.storeBackend.itemNames.isEmpty, "the key made for the attempt is dropped")
    }
}

/// One test's engines, registry and link.
@MainActor
private struct Rig {
    let test: XCTestCase
    let root: URL
    let phone: IOSTestIdentity
    let engineCertificate: Data
    let sandbox: PairingSandbox
    let storeBackend: MemoryItems
    /// The link's Tailcat address: a well-formed one, or the link drops it.
    let address: String

    init(test: XCTestCase, root: URL) throws {
        self.test = test
        self.root = root
        phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        engineCertificate = try IOSTestIdentity.make(commonName: "Link engine", in: root).certificateDER
        let backend = MemoryItems()
        storeBackend = backend
        address = try TailcatLinkTests.address()
        sandbox = try test.makeSandbox(root: root, tailcatCredentials: TailcatCredentialStore(backend: backend))
    }

    func link(hosts: [String]) throws -> PairingLink {
        let fp = try XCTUnwrap(PairingLink.spkiFingerprint(ofCertificateDER: engineCertificate))
        return PairingLink(hosts: hosts, port: 9, fingerprint: fp, token: "one-time", name: "Studio", tailcat: address)
    }

    func engine(certificate: Data) -> FakeEngine {
        let engine = FakeEngine()
        engine.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.PairingClaim.name else { return RPCResult(id: rpc.id, result: [:]) }
            return RPCResult(id: rpc.id, RPCMethods.PairingClaim.self, result: PairingClaimResult(
                deviceID: UUID().uuidString, engineCertificate: certificate, engine: engine.welcome.engine))
        }
        return engine
    }

    /// The flow with `hosts` (nil: dead) and the bridge's engine behind `tunnel`.
    func flow(hosts: [String: (FakeEngine, Data)?], bridge: (FakeEngine, Data)?, tunnel: FakeEngineTunnel,
              keys: LinkPairingDialTests.Keys) -> EnginePairingFlow {
        let phone = phone, expected = address
        var environment = EnginePairingFlow.Environment(
            identity: { phone.device }, deviceName: "Test iPhone", client: IOSClientScenarios.phoneInfo(),
            makeTransport: { primary, _, _ in
                let entry = primary.host == "127.0.0.1" ? bridge : (hosts[primary.host] ?? nil)
                guard let (engine, certificate) = entry else {
                    let dead = FakeEngine()
                    dead.openError = .connectionFailed(posixCode: ECONNREFUSED, description: "refused")
                    // swiftlint:disable:next force_cast
                    return DoubleWithCertificate(dead.factory() as! EngineTransportDouble, certificate: Data(),
                                                 endpoint: primary)
                }
                // swiftlint:disable:next force_cast
                return DoubleWithCertificate(engine.factory() as! EngineTransportDouble, certificate: certificate,
                                             endpoint: primary)
            })
        environment.makeTunnel = { address, key in
            XCTAssertEqual(address, expected)
            keys.add(key)
            return tunnel
        }
        environment.timing.handshakeTimeout = .seconds(3)
        environment.timing.reconnectInitialDelay = .seconds(30)
        environment.claimTimeout = .seconds(3)
        let flow = EnginePairingFlow(environment: environment, macRegistry: sandbox.registry, pins: sandbox.pins)
        test.addTeardownBlock { @MainActor in flow.cancel() }
        return flow
    }

    func sentFrames(_ engine: FakeEngine) -> [Frame] {
        engine.transports.flatMap(\.sentFrames)
    }

    func claims(_ engine: FakeEngine) -> [RPC] {
        sentFrames(engine).compactMap { frame -> RPC? in
            if case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.PairingClaim.name { return rpc }
            return nil
        }
    }
}
