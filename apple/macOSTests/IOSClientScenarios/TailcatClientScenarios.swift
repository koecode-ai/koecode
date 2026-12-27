// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Network
import OSLog
import Tailcat
import XCTest
@testable import KoeCode

/// A DERP relay on 127.0.0.1 for one test (the engine's `testrelay`, `KOE_TESTRELAY_BIN`): the
/// harness engine (`serve --tailcat-derp 127.0.0.1:<port> --tailcat-derp-insecure`) and the
/// client's Tailcat meet on it, so nothing reaches tailcat.dev or the Internet. Stopped by the
/// teardown; closing its stdin also ends it if the test host dies.
final class TailcatTestRelay {
    let hostPort: String
    private let process: Process
    private let stdin: Pipe

    static func binary(_ configuration: EngineHarness.Configuration) -> URL? {
        let env = ProcessInfo.processInfo.environment
        guard let path = env["KOE_TESTRELAY_BIN"] ?? env["TEST_RUNNER_KOE_TESTRELAY_BIN"], !path.isEmpty,
              FileManager.default.isExecutableFile(atPath: path) else { return nil }
        return URL(fileURLWithPath: path)
    }

    init(binary: URL, for testCase: XCTestCase) throws {
        let process = Process()
        process.executableURL = binary
        process.arguments = ["-quiet"]
        if let run = EngineHarness.Configuration.current.oracleRun {
            process.environment = ProcessInfo.processInfo.environment.merging(["KOE_ORACLE_RUN": run]) { $1 }
        }
        let stdin = Pipe(), stdout = Pipe()
        process.standardInput = stdin
        process.standardOutput = stdout
        process.standardError = FileHandle.nullDevice
        try process.run()
        self.process = process
        self.stdin = stdin
        testCase.addTeardownBlock { [process, stdin] in
            try? stdin.fileHandleForWriting.close()
            process.terminate()
            process.waitUntilExit()
        }
        // `relay 127.0.0.1:<port>` once it listens.
        var line = Data()
        while !line.contains(UInt8(ascii: "\n")) {
            let chunk = stdout.fileHandleForReading.availableData
            guard !chunk.isEmpty else { break }
            line.append(chunk)
        }
        let text = String(decoding: line, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        guard text.hasPrefix("relay ") else {
            throw IOSClientSetupError("the test relay did not start: \(text)")
        }
        hostPort = String(text.dropFirst("relay ".count))
    }
}

/// The iPhone and iPad client reaching a harness engine through Tailcat, with a local relay and
/// no Internet: pairing and reconnecting with the LAN dead, the LAN winning when it answers,
/// and links without `tc`. Only its own tests run here (not the inherited ones of
/// `IOSClientScenarios`, which run under their own class).
final class TailcatClientScenarios: IOSClientScenarios {
    override class var defaultTestSuite: XCTestSuite {
        let all = XCTestSuite(forTestCaseClass: Self.self)
        let own = XCTestSuite(name: all.name)
        for test in all.tests where test.name.contains(" testTailcat_") { own.addTest(test) }
        return own
    }

    // MARK: Engine and relay

    /// A harness engine on 127.0.0.1 whose remote access uses a relay of the test, and the
    /// relay. The engine is ready once a pairing link carries its `tc`. It logs its debug
    /// messages too, so the check for secrets in the logs covers them.
    func startTailcatEngine(_ harness: EngineHarness.Configuration? = nil) async throws -> (engine: EngineHarness, relay: TailcatTestRelay) {
        guard let binary = TailcatTestRelay.binary(configuration) else {
            throw IOSClientSetupError("no test relay (KOE_TESTRELAY_BIN): run scripts/engine-scenarios.sh")
        }
        let relay = try TailcatTestRelay(binary: binary, for: self)
        var options = EngineHarness.Options()
        options.extraArguments = ["--tailcat-derp", relay.hostPort, "--tailcat-derp-insecure", "--debug"]
        let engine = try await startTCPEngine(options, harness: harness)
        return (engine, relay)
    }

    /// Exercise the same window a user scans, including a cold relay.
    func tailcatLink(_ engine: EngineHarness, timeout: TimeInterval = 20) async throws -> PairingLink {
        let unix = unixClient(engine, name: "pairing window")
        try await connectOrFail(unix, engine)
        let deadline = Date().addingTimeInterval(timeout)
        let original = try await unix.call(RPCMethods.PairingOpen.self, .init(), timeout: .seconds(10))
        var window = original
        while window.relayState == .starting && Date() < deadline {
            window = try await unix.call(RPCMethods.PairingOpen.self, .init(refreshLink: window.link), timeout: .seconds(10))
        }
        await unix.disconnect()
        XCTAssertEqual(window.pin, original.pin)
        XCTAssertEqual(window.expiresAt, original.expiresAt)
        let link = try PairingLink(parsing: window.link)
        guard link.tailcat != nil else { throw IOSClientSetupError("missing relay on the pairing window") }
        return link
    }

    @MainActor
    func testTailcat_sheetKeepsItsFirstPIN() async throws {
        let (engine, _) = try await startTailcatEngine()
        let unix = unixClient(engine, name: "pairing sheet")
        try await connectOrFail(unix, engine)
        let model = EnginePairingModel(engine: { unix })
        model.begin()
        defer { model.end() }
        let opened = try await waitUntil(10) { model.window != nil }
        XCTAssertTrue(opened)
        let first = try XCTUnwrap(model.window)
        XCTAssertFalse(first.pin.isEmpty)
        let ready = try await waitUntil(20) { model.window?.relayState == .running }
        XCTAssertTrue(ready)
        let complete = try XCTUnwrap(model.window)
        XCTAssertEqual(first.pin, complete.pin)
        XCTAssertEqual(first.expiresAt, complete.expiresAt)
        let link = try PairingLink(parsing: complete.link)
        XCTAssertNotNil(link.tailcat)
        XCTAssertEqual(try PairingLink(parsing: first.link).token, link.token)
        XCTAssertNotNil(model.qrCode)
    }

    /// Counts the tunnels a test makes and opens.
    final class TunnelCounter: @unchecked Sendable {
        private let lock = NSLock()
        let relayFirst: Bool
        init(relayFirst: Bool = false) { self.relayFirst = relayFirst }
        private var made = 0, opened = 0
        private var keys: [Data] = []
        private var tunnels: [TailcatEngineTunnel] = []
        func didMake(_ tunnel: TailcatEngineTunnel) { lock.withLock { made += 1; tunnels.append(tunnel) } }
        /// The last tunnel made.
        var lastTunnel: TailcatEngineTunnel? { lock.withLock { tunnels.last } }
        func used(key: Data) { lock.withLock { keys.append(key) } }
        var usedKeys: [Data] { lock.withLock { keys } }
        func didOpen() { lock.withLock { opened += 1 } }
        var counts: (made: Int, opened: Int) { lock.withLock { (made, opened) } }
    }

    /// A real tunnel that counts its opens.
    final class CountingTunnel: EngineTunnel, @unchecked Sendable {
        let inner: TailcatEngineTunnel
        let counter: TunnelCounter
        init(_ inner: TailcatEngineTunnel, counter: TunnelCounter) {
            self.inner = inner
            self.counter = counter
            counter.didMake(inner)
        }
        func openBridge() async throws -> UInt16 {
            counter.didOpen()
            return try await inner.openBridge()
        }
        func currentPath() async -> EngineConnectionPath { await inner.currentPath() }
        func notifyNetworkChanged() async { await inner.notifyNetworkChanged() }
        func close() async { await inner.close() }
    }

    /// The app's pairing flow with the real Tailcat tunnel (iOS's `makePairingFlow`).
    @MainActor
    func tailcatPairingFlow(_ sandbox: Sandbox, identity: IOSTestIdentity, log: IOSTransportLog,
                            counter: TunnelCounter = TunnelCounter()) -> EnginePairingFlow {
        let info = Self.phoneInfo()
        var environment = EnginePairingFlow.Environment(
            identity: { identity.device }, deviceName: info.deviceName, client: info,
            makeTransport: { endpoint, identity, trust in
                let transport = RecordingTransport(EngineTCPTransport(primary: endpoint, identity: identity,
                                                                      trust: trust))
                log.append(transport)
                return transport
            })
        environment.makeTunnel = { address, key in
            CountingTunnel(TailcatEngineTunnel(address: address, privateKey: key, relayFirst: counter.relayFirst), counter: counter)
        }
        let flow = EnginePairingFlow(environment: environment, macRegistry: sandbox.registry, pins: sandbox.pins)
        addTeardownBlock { @MainActor in flow.cancel() }
        return flow
    }

    /// The iPhone's `HostConnection` to a paired entry as `hostConfiguration` builds it: the
    /// entry's LAN host (`primary`), the gate over the stored `tc` and node key, and the node
    /// key's registration.
    @MainActor
    func tailcatHostConnection(_ sandbox: Sandbox, mac: PairedMac, identity: IOSTestIdentity,
                               primary: EngineTCPEndpoint, appState: AppState? = nil,
                               counter: TunnelCounter = TunnelCounter(),
                               log: IOSTransportLog = IOSTransportLog(),
                               silentLAN: FakeEngine? = nil,
                               mirrorFamilies: EngineLoopbackMirror.Families = .both) throws
        -> (HostConnection, EngineTunnelGate) {
        let credentials = sandbox.registry.tailcatCredentials
        let certificate = try XCTUnwrap(sandbox.pins.pinnedCertificate(for: mac.id))
        let macId = mac.id
        let gate = EngineTunnelGate(source: {
            guard let address = credentials.address(for: macId),
                  let key = credentials.nodePrivateKey(for: macId) else { return nil }
            counter.used(key: key)
            return (address, { CountingTunnel(TailcatEngineTunnel(address: address, privateKey: key, relayFirst: counter.relayFirst),
                                              counter: counter) })
        })
        var configuration = HostConnection.Configuration(primary: primary, fallback: nil, identity: identity.device,
                                                         trust: .pinned(certificate), client: Self.phoneInfo())
        var timing = EngineClientConfiguration.Timing()
        timing.reconnectInitialDelay = .milliseconds(200)
        timing.reconnectMaxDelay = .seconds(2)
        configuration.timing = timing
        configuration.tunnel = gate
        configuration.loopbackMirrorFamilies = mirrorFamilies
        // As the app does (`iOSServices`): the key is read only after an authenticated welcome,
        // and a revocation forgets the engine's address and the node key.
        configuration.remoteAccess = HostRemoteAccess(nodeKey: { credentials.nodePublicKeyText(for: macId) },
                                                      saveAddress: { address in
            credentials.setAddress(address, for: macId)
        })
        configuration.forgetRemoteRoute = { credentials.removeAll(for: macId) }
        configuration.wrapTransport = { inner in
            if let silentLAN, inner.endpoint.port == primary.port { return silentLAN.factory() }
            let transport = RecordingTransport(inner)
            log.append(transport)
            return transport
        }
        let connection = HostConnection(configuration: configuration, appState: appState)
        addTeardownBlock {
            await connection.stop()
            await gate.retire()
        }
        return (connection, gate)
    }

    /// Pairs a sandbox with `engine` by the LAN with a link carrying the engine's `tc`.
    @MainActor
    func pairByLAN(_ engine: EngineHarness, sandbox: Sandbox,
                   identity: IOSTestIdentity) async throws -> (PairedMac, PairingLink) {
        var link = try await tailcatLink(engine)
        let target = try endpoint(engine)
        link.hosts = [target.host]
        link.port = target.port
        let flow = tailcatPairingFlow(sandbox, identity: identity, log: IOSTransportLog())
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        return (try XCTUnwrap(sandbox.registry.macs.first), link)
    }

    @MainActor
    func waitUntil(_ seconds: TimeInterval, _ condition: @escaping @MainActor () -> Bool) async throws -> Bool {
        let deadline = Date().addingTimeInterval(seconds)
        while Date() < deadline {
            if condition() { return true }
            try await Task.sleep(for: .milliseconds(20))
        }
        return condition()
    }

    // MARK: Pairing

    /// The link's LAN host does not answer: the flow pairs through Tailcat, with one claim on a
    /// connection whose certificate is the link's, and saves `tc` and the node key.
    @MainActor
    func testTailcat_pairsThroughTheTunnelWhenTheLANIsDead() async throws {
        let (engine, _) = try await startTailcatEngine()
        var link = try await tailcatLink(engine)
        link.port = try endpoint(engine).port
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let log = IOSTransportLog(), counter = TunnelCounter()
        // The LAN host is a black hole of TEST-NET; the link keeps the engine's port, which is
        // the same inside the tunnel.
        var deadLink = link
        deadLink.hosts = ["192.0.2.1"]
        let flow = tailcatPairingFlow(sandbox, identity: identity, log: log, counter: counter)
        let started = Date()
        await flow.pair(linkText: deadLink.absoluteString)
        let elapsed = Date().timeIntervalSince(started)
        XCTAssertEqual(flow.phase, .success, "paired through Tailcat\n\(engine.logSinceStart())")
        XCTAssertGreaterThanOrEqual(counter.counts.opened, 1, "the tunnel was opened")
        XCTAssertEqual(Self.claims(log.sent).count, 1, "a single pairing.claim")
        XCTAssertEqual(Self.claims(log.sent).first?.token, link.token)
        XCTAssertLessThan(elapsed, 15, "pairing through the local relay took \(elapsed) s")

        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        let credentials = sandbox.registry.tailcatCredentials
        XCTAssertEqual(credentials.address(for: mac.id), link.tailcat, "the link's tc is kept")
        XCTAssertNotNil(credentials.nodePrivateKey(for: mac.id))
        let welcome = try XCTUnwrap(flow.pairedWelcome)
        XCTAssertTrue(welcome.authenticated)
        XCTAssertTrue(link.matches(certificateDER: try XCTUnwrap(sandbox.pins.pinnedCertificate(for: mac.id))))
    }

    /// Paired by the LAN with a link carrying `tc`: the tunnel is never opened and `tc` is kept.
    @MainActor
    func testTailcat_pairingByTheLANKeepsTheAddress() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        var link = try await tailcatLink(engine)
        let target = try endpoint(engine)
        link.hosts = [target.host]
        link.port = target.port
        let counter = TunnelCounter()
        let flow = tailcatPairingFlow(sandbox, identity: identity, log: IOSTransportLog(), counter: counter)
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        XCTAssertEqual(counter.counts.opened, 0, "the LAN answered first: no tunnel")
        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        XCTAssertEqual(sandbox.registry.tailcatCredentials.address(for: mac.id), link.tailcat)
        XCTAssertEqual(mac.localHost, target.host)
    }

    /// A link without `tc` pairs by the LAN and stores no address.
    @MainActor
    func testTailcat_linkWithoutTheAddressPairsAsBefore() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        var link = try await tailcatLink(engine)
        let target = try endpoint(engine)
        link.hosts = [target.host]
        link.port = target.port
        link.tailcat = nil
        let counter = TunnelCounter()
        let flow = tailcatPairingFlow(sandbox, identity: identity, log: IOSTransportLog(), counter: counter)
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        XCTAssertEqual(counter.counts.made, 0, "no tunnel without tc")
        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        XCTAssertNil(sandbox.registry.tailcatCredentials.address(for: mac.id))
    }

    // MARK: Reconnecting

    /// Paired by the LAN, the LAN then dead: the connection comes back through Tailcat, with
    /// the pairing window closed, within 5 s of the attempt.
    @MainActor
    func testTailcat_reconnectsThroughTheTunnelWhenTheLANIsDead() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)

        // Over the LAN first, as the app does: the welcome registers the node key
        // (`remote.tailcat`), without which the engine admits no tunnel once the window closes.
        let (lan, _) = try tailcatHostConnection(sandbox, mac: mac, identity: identity, primary: try endpoint(engine))
        _ = await lan.connect()
        let onLAN = try await waitUntil(10) { lan.isConnected }
        XCTAssertTrue(onLAN, "\(engine.logSinceStart())")
        try await Task.sleep(for: .milliseconds(500))
        await lan.stop()

        // The LAN host is a black hole; inside the tunnel the engine's port is the real one.
        let enginePort = try endpoint(engine).port
        let counter = TunnelCounter()
        let (connection, _) = try tailcatHostConnection(
            sandbox, mac: mac, identity: identity,
            primary: EngineTCPEndpoint(host: "192.0.2.1", port: enginePort), counter: counter)
        let started = Date()
        _ = await connection.connect()
        let connected = try await waitUntil(15) { connection.isConnected }
        let elapsed = Date().timeIntervalSince(started)
        XCTAssertTrue(connected, "connected through Tailcat\n\(engine.logSinceStart())")
        XCTAssertLessThan(elapsed, 5, "welcome through the local relay took \(elapsed) s")
        let bridge = try XCTUnwrap(counter.lastTunnel)
        connection.refreshConnectionPath()
        let path = await bridge.currentPath()
        XCTAssertNotEqual(path, .tailcat)
        let matched = try await waitUntil(5) { connection.connectionPath == path }
        XCTAssertTrue(matched)
        XCTAssertEqual(connection.connectionPath?.isTailcat, true, "\(String(describing: connection.connectionPath))")
        XCTAssertGreaterThanOrEqual(counter.counts.opened, 1)
    }

    /// Connected through Tailcat, the tunnel's local bridge is taken away as iOS takes the sockets
    /// of a suspended app: the connection drops and comes back through Tailcat, on a tunnel opened
    /// again, instead of dialling the dead bridge's port for ever.
    @MainActor
    func testTailcat_aBridgeTakenAwayWhileSuspendedOpensTheTunnelAgain() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPad", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)

        // As the iPad in the engine's log: the direct host never answers, only the tunnel does.
        let counter = TunnelCounter()
        let (connection, gate) = try tailcatHostConnection(
            sandbox, mac: mac, identity: identity,
            primary: EngineTCPEndpoint(host: "192.0.2.1", port: try endpoint(engine).port), counter: counter)
        _ = await connection.connect()
        let up = try await waitUntil(15) { connection.isConnected && connection.connectionPath?.isTailcat == true }
        XCTAssertTrue(up, "connected through Tailcat\n\(engine.logSinceStart())")
        let tunnel = try XCTUnwrap(counter.lastTunnel)

        tunnel.cutBridge()
        let dropped = try await waitUntil(10) { !connection.isConnected }
        XCTAssertTrue(dropped, "the connection over the bridge dropped")
        let back = try await waitUntil(20) { connection.isConnected && connection.connectionPath?.isTailcat == true }
        XCTAssertTrue(back, """
            back through Tailcat after the bridge was taken away: \(String(describing: connection.status))
            \(engine.logSinceStart())
            """)

        // A refused port can reach the dialer before the listener reports its end.
        let current = try XCTUnwrap(counter.lastTunnel)
        let port = try await current.openBridge()
        await current.bridgeRefused(port: port == 1 ? 2 : 1)
        let unchanged = try await current.openBridge()
        XCTAssertEqual(port, unchanged)
        await current.bridgeRefused(port: port)
        let refused = try await waitUntil(3) { !connection.isConnected }
        XCTAssertTrue(refused)

        var rule = BackgroundConnectionRule()
        XCTAssertNil(rule.need(true))
        XCTAssertNil(rule.scene(inBackground: true))
        XCTAssertEqual(rule.need(false), .letGo)
        gate.suspend()
        await connection.requestDisconnect().value
        connection.networkChanged()
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertFalse(gate.holdsTunnel)
        XCTAssertFalse(connection.isConnected)
        XCTAssertEqual(rule.scene(inBackground: false), .bringUp)
        gate.resume()
        connection.connectIfNeeded()
        let returned = try await waitUntil(20) { connection.isConnected && connection.connectionPath?.isTailcat == true }
        XCTAssertTrue(returned)
        XCTAssertFalse(counter.lastTunnel === current)
    }

    /// Through Tailcat only, as the iPad in the engine's log, on the same network: the app goes to
    /// the background and back again and again, sooner or later each time, as `enterBackground()`
    /// and `enterForeground()` do (the gate suspended and the connection let go, then the gate
    /// allowed again and the connection asked for). The old tunnel's close may still run while the
    /// new one opens with the same node key. Every time the connection comes back through Tailcat.
    @MainActor
    func testTailcat_leavingTheAppAndComingBackReconnectsEveryTime() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPad", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)

        let counter = TunnelCounter()
        let (connection, gate) = try tailcatHostConnection(
            sandbox, mac: mac, identity: identity,
            primary: EngineTCPEndpoint(host: "192.0.2.1", port: try endpoint(engine).port), counter: counter)
        connection.connectIfNeeded()
        let up = try await waitUntil(20) { connection.isConnected && connection.connectionPath?.isTailcat == true }
        XCTAssertTrue(up, "connected through Tailcat\n\(engine.logSinceStart())")

        for (round, away) in [0, 50, 300, 1_000, 3_000, 0, 150].enumerated() {
            // `enterBackground()`: both asked for at once, not from a task.
            gate.suspend()
            connection.requestDisconnect()
            try await Task.sleep(for: .milliseconds(away))
            // `enterForeground()`.
            gate.resume()
            await gate.notifyNetworkChanged()
            connection.connectIfNeeded()
            let back = try await waitUntil(20) {
                connection.isConnected && connection.connectionPath?.isTailcat == true
            }
            XCTAssertTrue(back, """
                round \(round) (\(away) ms away): back through Tailcat, \
                status \(String(describing: connection.status)), tunnels made \(counter.counts.made)
                \(engine.logSinceStart())
                """)
            guard back else { return }
        }
    }

    /// Loopback stands in for the LAN. It proves direct TCP, without evidence of a LAN interface.
    @MainActor
    func testTailcat_theLANWinsEveryTime() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        let target = try endpoint(engine)
        let counter = TunnelCounter()
        for round in 1...20 {
            let (connection, _) = try tailcatHostConnection(sandbox, mac: mac, identity: identity,
                                                            primary: target, counter: counter)
            _ = await connection.connect()
            let connected = try await waitUntil(10) { connection.isConnected }
            XCTAssertTrue(connected, "round \(round)\n\(engine.logSinceStart())")
            XCTAssertEqual(connection.connectionPath, .direct, "round \(round)")
            await connection.stop()
        }
        XCTAssertEqual(counter.counts.opened, 0, "no tunnel opened while the LAN answered")
    }

    // MARK: Registration and the engine's remote access

    /// The address the sandbox stores for `mac`, polled until `condition` holds.
    @MainActor
    func storedAddress(_ sandbox: Sandbox, _ mac: PairedMac, within seconds: TimeInterval,
                       until condition: @escaping (String?) -> Bool) async throws -> String? {
        let credentials = sandbox.registry.tailcatCredentials
        _ = try await waitUntil(seconds) { condition(credentials.address(for: mac.id)) }
        return credentials.address(for: mac.id)
    }

    /// Connects once over the LAN, as the app does after pairing by the LAN: the welcome
    /// registers the node key (`remote.tailcat`), without which the engine admits no tunnel
    /// once the pairing window is closed.
    @MainActor
    func registerOverLAN(_ engine: EngineHarness, sandbox: Sandbox, mac: PairedMac,
                         identity: IOSTestIdentity) async throws {
        let (lan, _) = try tailcatHostConnection(sandbox, mac: mac, identity: identity, primary: try endpoint(engine))
        _ = await lan.connect()
        let onLAN = try await waitUntil(10) { lan.isConnected }
        XCTAssertTrue(onLAN, "\(engine.logSinceStart())")
        try await Task.sleep(for: .milliseconds(500))
        await lan.stop()
    }

    /// Connects through the tunnel only (the LAN host a black hole) and reports how long the
    /// welcome took.
    @MainActor
    func connectThroughTheTunnel(_ engine: EngineHarness, sandbox: Sandbox, mac: PairedMac,
                                 identity: IOSTestIdentity, counter: TunnelCounter = TunnelCounter(),
                                 mirrorFamilies: EngineLoopbackMirror.Families = .both,
                                 within seconds: TimeInterval = 15) async throws
        -> (connection: HostConnection, gate: EngineTunnelGate, elapsed: TimeInterval) {
        let (connection, gate) = try tailcatHostConnection(
            sandbox, mac: mac, identity: identity,
            primary: EngineTCPEndpoint(host: "192.0.2.1", port: try endpoint(engine).port), counter: counter,
            mirrorFamilies: mirrorFamilies)
        let started = Date()
        _ = await connection.connect()
        _ = try await waitUntil(seconds) { connection.isConnected }
        return (connection, gate, Date().timeIntervalSince(started))
    }

    /// Paired by TCP with no `tc`: the first authenticated welcome over the LAN registers the
    /// node key and stores the engine's address, and with the LAN dead and the pairing window
    /// closed the app comes back through Tailcat.
    @MainActor
    func testTailcat_tcpPairingRegistersTheKeyAndComesBackThroughTheTunnel() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        var link = try await tailcatLink(engine)
        let expected = link.tailcat
        let target = try endpoint(engine)
        link.hosts = [target.host]
        link.port = target.port
        link.tailcat = nil
        let flow = tailcatPairingFlow(sandbox, identity: identity, log: IOSTransportLog())
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        XCTAssertNil(sandbox.registry.tailcatCredentials.address(for: mac.id))
        try await closePairingWindow(engine)

        let (lan, _) = try tailcatHostConnection(sandbox, mac: mac, identity: identity, primary: target)
        _ = await lan.connect()
        let stored = try await storedAddress(sandbox, mac, within: 10) { $0 != nil }
        XCTAssertEqual(stored, expected, "remote.tailcat stored the engine's address\n\(engine.logSinceStart())")
        await lan.stop()

        let (connection, _, elapsed) = try await connectThroughTheTunnel(engine, sandbox: sandbox, mac: mac,
                                                                         identity: identity)
        XCTAssertTrue(connection.isConnected, "back through Tailcat, window closed\n\(engine.logSinceStart())")
        XCTAssertEqual(connection.connectionPath?.isTailcat, true)
        XCTAssertLessThan(elapsed, 5)
    }

    /// With the engine's remote access off, `remote.tailcat` clears the stored address and the
    /// app stays connected over the LAN.
    @MainActor
    func testTailcat_remoteAccessOffClearsTheAddress() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        XCTAssertNotNil(sandbox.registry.tailcatCredentials.address(for: mac.id))

        let unix = unixClient(engine, name: "remote access")
        try await connectOrFail(unix, engine)
        _ = try await unix.call(RPCMethods.RemoteSet.self, .init(enabled: false), timeout: .seconds(10))

        let (lan, _) = try tailcatHostConnection(sandbox, mac: mac, identity: identity, primary: try endpoint(engine))
        _ = await lan.connect()
        let stored = try await storedAddress(sandbox, mac, within: 10) { $0 == nil }
        XCTAssertNil(stored, "remote access off: no address kept\n\(engine.logSinceStart())")
        XCTAssertTrue(lan.isConnected)
        XCTAssertEqual(lan.status, .connected, "no visible error")
        XCTAssertEqual(lan.connectionPath, .direct)
    }

    /// A rotated address reaches the connected app through `remote.changed`: it replaces the
    /// stored one, and the next connection through Tailcat uses the new one.
    @MainActor
    func testTailcat_aRotatedAddressReplacesTheStoredOne() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, link) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        let old = try XCTUnwrap(link.tailcat)
        try await closePairingWindow(engine)

        let (lan, _) = try tailcatHostConnection(sandbox, mac: mac, identity: identity, primary: try endpoint(engine))
        _ = await lan.connect()
        let onLAN = try await waitUntil(10) { lan.isConnected }
        XCTAssertTrue(onLAN)
        let unix = unixClient(engine, name: "remote access")
        try await connectOrFail(unix, engine)
        try await checkConnectionSettings(unix, lan)
        let rotated = await unix.settings.apply(.rotate)
        XCTAssertTrue(rotated)

        let stored = try await storedAddress(sandbox, mac, within: 20) { $0 != nil && $0 != old }
        let new = try XCTUnwrap(stored, "the new address was stored\n\(engine.logSinceStart())")
        XCTAssertNotEqual(new, old)
        try await checkConnectionSettings(unix, lan)
        await lan.stop()

        let (connection, _, _) = try await connectThroughTheTunnel(engine, sandbox: sandbox, mac: mac,
                                                                   identity: identity)
        XCTAssertTrue(connection.isConnected, "through the new address\n\(engine.logSinceStart())")
        XCTAssertEqual(connection.connectionPath?.isTailcat, true)
    }

    // MARK: Voice mode

    /// Connected over the LAN with voice mode on, the LAN dies and the network changes: the
    /// connection comes back through Tailcat within 10 s, voice mode is never turned off, and
    /// the voice channel is authenticated again on the new connection.
    @MainActor
    func testTailcat_voiceModeSurvivesTheLANGoingAway() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        // The link already stored the address, so waiting for it says nothing about the
        // registration: register first, as the app's earlier welcomes over the LAN did.
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)
        let lanPath = try LoopbackCutProxy(to: try endpoint(engine).port)
        addTeardownBlock { lanPath.cut() }

        let (connection, gate) = try tailcatHostConnection(
            sandbox, mac: mac, identity: identity,
            primary: EngineTCPEndpoint(host: "127.0.0.1", port: lanPath.port))
        var voiceActive = true
        var voiceTurnedOff = false
        connection.voice.isVoiceActive = { voiceActive }
        _ = await connection.connect()
        // Reaching the LAN first is the setup, not what the test measures: on a busy Mac the
        // first welcome and the voice channel's authentication can take longer than the 10 s
        // the reconnection is held to. Without it the rest would only repeat the same failure.
        let onLAN = try await waitUntil(30) { connection.isConnected && connection.voice.isAuthenticated }
        guard onLAN, connection.connectionPath == .direct else {
            XCTFail("""
                on the LAN with voice authenticated first: connected \(connection.isConnected), \
                path \(String(describing: connection.connectionPath)), \
                voice authenticated \(connection.voice.isAuthenticated)
                \(engine.logSinceStart())
                """)
            return
        }
        connection.voice.announceActive()

        // Wifi to mobile: the LAN path dies and the network monitor tells Tailcat.
        let cutAt = Date()
        lanPath.cut()
        await gate.notifyNetworkChanged()
        let back = try await waitUntil(10) {
            if !voiceActive { voiceTurnedOff = true }
            return connection.isConnected && connection.connectionPath?.isTailcat == true
                && connection.voice.isAuthenticated
        }
        let elapsed = Date().timeIntervalSince(cutAt)
        XCTAssertTrue(back, "back through Tailcat with voice on\n\(engine.logSinceStart())")
        XCTAssertLessThan(elapsed, 10, "back through Tailcat after \(elapsed) s")
        XCTAssertFalse(voiceTurnedOff, "voice mode stayed on")
        XCTAssertFalse(connection.voice.hasPendingActive, "the voice notice went out on the new connection")
        voiceActive = false
    }

    // MARK: Security

    /// A link whose `tc` leads to another engine: TLS fails on the link's `fp`, no claim goes
    /// out and the flow says the link is of another engine. A stored `tc` of another engine:
    /// the connection is rejected in TLS.
    @MainActor
    func testTailcat_aStolenAddressLeadsNowhere() async throws {
        let (engine, _) = try await startTailcatEngine()
        let (other, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let otherLink = try await tailcatLink(other)
        let otherAddress = try XCTUnwrap(otherLink.tailcat)

        var link = try await tailcatLink(engine)
        link.hosts = ["192.0.2.1"]
        link.port = try endpoint(engine).port
        link.tailcat = otherAddress
        let log = IOSTransportLog()
        let flow = tailcatPairingFlow(sandbox, identity: identity, log: log)
        await flow.pair(linkText: link.absoluteString)
        // A silent LAN route keeps this a mixed failure. Only when
        // every route rejects the pin can the app report a mismatch.
        XCTAssertEqual(flow.phase, .failed(.unreachable))
        XCTAssertTrue(Self.claims(log.sent).isEmpty)
        XCTAssertFalse(Self.frames(log.sent, contain: link.token))
        XCTAssertTrue(sandbox.registry.macs.isEmpty)
        link.hosts = []
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .failed(.linkMismatch), "\(engine.logSinceStart())")
        XCTAssertTrue(Self.claims(log.sent).isEmpty, "the token never left")
        XCTAssertFalse(Self.frames(log.sent, contain: link.token), "the token never left")
        XCTAssertTrue(sandbox.registry.macs.isEmpty)

        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        sandbox.registry.tailcatCredentials.setAddress(otherAddress, for: mac.id)
        // A refused LAN route also leaves the engine unreachable until that route goes away.
        let refused = UInt16(try EngineHarness.freeLoopbackPort())
        let (connection, _) = try tailcatHostConnection(
            sandbox, mac: mac, identity: identity, primary: EngineTCPEndpoint(host: "127.0.0.1", port: refused))
        _ = await connection.connect()
        XCTAssertEqual(connection.status, .unreachable)
        XCTAssertFalse(connection.isConnected)
        connection.setEndpoints([], reconnect: true)
        let rejected = try await waitUntil(20) { connection.status == .certificateRejected }
        XCTAssertTrue(rejected, "status \(connection.status)")
        XCTAssertFalse(connection.isConnected)
    }

    /// Revoked while connected through Tailcat: the app shows it revoked, closes the tunnel,
    /// forgets the engine's address and its node key for it, and tries again by no way, with
    /// no new key either.
    @MainActor
    func testTailcat_revokedThroughTheTunnelStopsTrying() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)
        let counter = TunnelCounter()
        let (connection, _, _) = try await connectThroughTheTunnel(engine, sandbox: sandbox, mac: mac,
                                                                   identity: identity, counter: counter)
        XCTAssertTrue(connection.isConnected, "\(engine.logSinceStart())")

        // Kept while paired; checked before the revocation, which the app may act on before
        // the revoking call returns.
        let credentials = sandbox.registry.tailcatCredentials
        XCTAssertNotNil(credentials.address(for: mac.id))
        XCTAssertTrue(credentials.hasNodePrivateKey(for: mac.id))

        let unix = unixClient(engine, name: "devices")
        try await connectOrFail(unix, engine)
        let devices = try await unix.call(RPCMethods.DeviceList.self, .init(), timeout: .seconds(10)).devices
        let device = try XCTUnwrap(devices.first { $0.connected } ?? devices.first)
        _ = try await unix.call(RPCMethods.DeviceRevoke.self, .init(deviceID: device.deviceID), timeout: .seconds(10))

        let revoked = try await waitUntil(10) { connection.status == .revoked }
        XCTAssertTrue(revoked, "status \(connection.status)")
        XCTAssertNil(credentials.address(for: mac.id), "the revoked engine's address is forgotten")
        XCTAssertFalse(credentials.hasNodePrivateKey(for: mac.id), "and the node key for it")
        let opens = counter.counts.opened
        try await Task.sleep(for: .seconds(4))
        XCTAssertEqual(connection.status, .revoked)
        XCTAssertEqual(counter.counts.opened, opens, "no new tunnel after the revocation")
        XCTAssertFalse(credentials.hasNodePrivateKey(for: mac.id), "no new key made to retry")
    }

    /// The local bridge on 127.0.0.1 only copies bytes into the tunnel: another process of the
    /// device that connects to its port still needs this device's certificate to reach KoeWire. A
    /// certificate the engine does not know gets an unauthenticated welcome through it, while the
    /// paired one gets in through the same bridge. (Its bound on connections at once:
    /// `EngineLocalBridgeTests.testRefusesConnectionsAboveTheMaximum`.)
    @MainActor
    func testTailcat_theBridgeStillNeedsTheDevicesCertificate() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)
        let credentials = sandbox.registry.tailcatCredentials
        let tunnel = TailcatEngineTunnel(address: try XCTUnwrap(credentials.address(for: mac.id)),
                                         privateKey: try XCTUnwrap(credentials.nodePrivateKey(for: mac.id)))
        addTeardownBlock { await tunnel.close() }
        let port = try await tunnel.openBridge()
        let certificate = try XCTUnwrap(sandbox.pins.pinnedCertificate(for: mac.id))

        func connect(_ device: IOSTestIdentity) -> HostConnection {
            let configuration = HostConnection.Configuration(
                primary: EngineTCPEndpoint(host: "127.0.0.1", port: port), fallback: nil,
                identity: device.device, trust: .pinned(certificate), client: Self.phoneInfo())
            let connection = HostConnection(configuration: configuration, appState: nil)
            addTeardownBlock { await connection.stop() }
            return connection
        }

        let stranger = try IOSTestIdentity.make(commonName: "Another process", in: engine.root)
        let foreign = connect(stranger)
        _ = await foreign.connect()
        let refused = try await waitUntil(20) { foreign.status == .notPaired }
        XCTAssertTrue(refused, "status \(foreign.status)\n\(engine.logSinceStart())")
        XCTAssertNotEqual(foreign.info?.authenticated, true)
        await foreign.stop()

        let paired = connect(identity)
        _ = await paired.connect()
        let inside = try await waitUntil(20) { paired.isConnected }
        XCTAssertTrue(inside, "status \(paired.status)\n\(engine.logSinceStart())")
        XCTAssertEqual(paired.info?.authenticated, true)
    }

    @MainActor
    func testTailcat_mobileClose() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)
        let (connection, gate, _) = try await connectThroughTheTunnel(engine, sandbox: sandbox, mac: mac, identity: identity)
        XCTAssertTrue(connection.isConnected)
        _ = try await connection.client.call(RPCMethods.RemoteStatus.self, .init())
        let log = engine.dataDir.appendingPathComponent("logs/engine.log")
        func tunnelEvents(_ event: String) -> Int {
            let text = (try? String(contentsOf: log, encoding: .utf8)) ?? ""
            return text.split(separator: "\n").filter { $0.contains(event) && $0.contains("tailcat") }.count
        }
        XCTAssertEqual(tunnelEvents("device connected"), 1)
        XCTAssertEqual(tunnelEvents("client disconnected"), 0)
        connection.setEndpoints(primary: try endpoint(engine), fallback: nil, reconnect: false)
        await gate.notifyNetworkChanged()
        connection.networkChanged()
        let home = try await waitUntil(10) { connection.isConnected && connection.connectionPath == .direct }
        XCTAssertTrue(home)
        let ended = try await waitUntil(5) {
            tunnelEvents("client disconnected") == 1
        }
        XCTAssertTrue(ended, "Old tunnel still live on engine")
    }

    /// A tunnel left with no connection until the engine sets its device aside opens the next one
    /// without pairing again: at once, while the tunnel still trusts its direct path, and after
    /// that trust ran out. The engine is `koecode-idle`, which sets a device aside after 20 s
    /// instead of 15 minutes.
    @MainActor
    func testTailcat_aTunnelSetAsideForBeingIdleComesBack() async throws {
        executionTimeAllowance = 180
        var environment = ProcessInfo.processInfo.environment
        guard let binary = environment["KOE_IDLE_ENGINE_BIN"], !binary.isEmpty else {
            throw IOSClientSetupError("no KOE_IDLE_ENGINE_BIN: run scripts/engine-scenarios.sh")
        }
        environment["KOE_ENGINE_BIN"] = binary
        let (engine, _) = try await startTailcatEngine(EngineHarness.Configuration(environment: environment))
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)

        let credentials = sandbox.registry.tailcatCredentials
        var configuration = TailcatClient.Configuration()
        configuration.privateKey = try NodePrivateKey(rawValue: XCTUnwrap(credentials.nodePrivateKey(for: mac.id)))
        let client = try await TailcatClient.connect(to: XCTUnwrap(credentials.address(for: mac.id)),
                                                     configuration: configuration)
        addTeardownBlock { await client.close() }
        func open() async throws {
            try await client.openTCP(port: TailcatEngineTunnel.enginePort).close()
        }
        let log = engine.dataDir.appendingPathComponent("logs/engine.log")
        func timesSetAside() -> Int {
            ((try? String(contentsOf: log, encoding: .utf8)) ?? "").components(separatedBy: "idle clients").count
        }
        try await open()
        for wait in [0, 32] {
            let before = timesSetAside()
            let aside = try await waitUntil(60) { timesSetAside() > before }
            XCTAssertTrue(aside, "the engine never set the idle device aside")
            try await Task.sleep(for: .seconds(wait))
            try await open()
        }
    }

    /// A hundred connections in a row through Tailcat to the same engine use one node key, the
    /// one stored for it. Each round ends as the app's do when it leaves an engine (its gate
    /// retired, the tunnel closed), so the next one starts a fresh Tailcat client with that key.
    /// Neither the engine's logs nor the app's carry the address or a private key.
    @MainActor
    func testTailcat_oneNodeKeyOverAHundredConnections() async throws {
        // A hundred tunnels opened and closed take it past the default minute.
        executionTimeAllowance = 240
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)
        let counter = TunnelCounter()
        for round in 1...100 {
            let (connection, gate, _) = try await connectThroughTheTunnel(engine, sandbox: sandbox, mac: mac,
                                                                          identity: identity, counter: counter)
            let connected = connection.isConnected && connection.connectionPath?.isTailcat == true
            XCTAssertTrue(connected, "round \(round)\n\(engine.logSinceStart())")
            await connection.stop()
            await gate.retire()
            if !connected { break }
        }
        let keys = counter.usedKeys
        XCTAssertGreaterThanOrEqual(keys.count, 100)
        XCTAssertEqual(Set(keys).count, 1, "a single node key")
        let stored = try XCTUnwrap(sandbox.registry.tailcatCredentials.nodePrivateKey(for: mac.id))
        XCTAssertEqual(keys.first, stored)
        try await assertNoSecretsInTheLogs(engine, secrets: [
            ("the engine's address", try XCTUnwrap(sandbox.registry.tailcatCredentials.address(for: mac.id))),
        ] + Self.forms(of: stored).map { ("the node's private key", $0) })
    }

    /// Prevent local discovery from hiding a handshake reply sent to the old UDP port.
    @MainActor
    func testTailcat_restartPath() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)
        let counter = TunnelCounter(relayFirst: true)
        let (connection, gate, _) = try await connectThroughTheTunnel(engine, sandbox: sandbox, mac: mac,
                                                                      identity: identity, counter: counter)
        for round in 2...4 {
            for _ in 0..<100 {
                if await gate.currentPath() == .tailcatDirect { break }
                try await Task.sleep(for: .milliseconds(50))
            }
            let path = await gate.currentPath()
            XCTAssertEqual(path, .tailcatDirect)
            connection.networkChanged()
            let ready = try await waitUntil(3) { counter.counts.made >= round && connection.isConnected }
            XCTAssertTrue(ready, "the new client must receive the first handshake over the relay")
            XCTAssertEqual(counter.counts.made, round)
        }
        XCTAssertEqual(Set(counter.usedKeys).count, 1)
        await connection.stop()
        await gate.retire()
    }

    /// The engine is killed and started again: the app connects again by itself, through a tunnel
    /// of its own, without pairing.
    @MainActor
    func testTailcat_theEngineRestartsAndTheAppComesBack() async throws {
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)
        let (connection, gate, _) = try await connectThroughTheTunnel(engine, sandbox: sandbox, mac: mac,
                                                                      identity: identity)
        XCTAssertTrue(connection.isConnected)
        let before = connection.info?.clientID
        try engine.kill()
        try engine.start()
        let started = Date()
        let back = try await waitUntil(60) { connection.isConnected && connection.info?.clientID != before }
        XCTAssertTrue(back, "back through the tunnel after the engine restarted\n\(engine.logSinceStart())")
        print("back \(Date().timeIntervalSince(started)) s after the engine started again")
        XCTAssertEqual(connection.connectionPath?.isTailcat, true)
        await connection.stop()
        await gate.retire()
    }

    /// One reachable engine with several silent home addresses, and another paired
    /// engine retrying independently. Only the explicit path changes should replace a winner.
    @MainActor
    func testTailcat_manyHomeRoutesAndAnOfflineEngine() async throws {
        executionTimeAllowance = 180
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)
        let second = try await startTCPEngine()
        var link = try PairingLink(parsing: try await openPairingWindow(second).link)
        link.tailcat = nil
        let otherTarget = try endpoint(second)
        link.hosts = [otherTarget.host]
        link.port = otherTarget.port
        let flow = tailcatPairingFlow(sandbox, identity: identity, log: IOSTransportLog())
        await flow.pair(linkText: link.absoluteString)
        let otherMac = try XCTUnwrap(sandbox.registry.macs.first { $0.id != mac.id })
        let silent = FakeEngine()
        silent.silent = true
        let (other, _) = try tailcatHostConnection(sandbox, mac: otherMac, identity: identity,
                                                    primary: otherTarget, silentLAN: silent)
        try second.kill()
        other.connectIfNeeded()
        let port = try endpoint(engine).port
        let rows = (1...4).map { DirectAddress(kind: .ip, host: "192.0.2.\($0)", port: Int64(port)) }
        let counter = TunnelCounter()
        let dead = FakeEngine()
        dead.silent = true
        let (host, _) = try tailcatHostConnection(sandbox, mac: mac, identity: identity,
            primary: try endpoint(engine), counter: counter, silentLAN: dead)
        host.remembersWelcomes(in: sandbox.registry, macId: mac.id)
        for round in 1...4 {
            let ordered = Array(rows.dropFirst(round)) + Array(rows.prefix(round))
            _ = sandbox.registry.replaceAddresses(ordered, for: mac.id)
            let current = try XCTUnwrap(sandbox.registry.macs.first { $0.id == mac.id })
            host.setEndpoints(current.routes.snapshot, reconnect: false)
            XCTAssertGreaterThanOrEqual(host.directEndpoints.count, 4)
            let previous = host.directEndpoints
            if round == 1 { host.connectIfNeeded() } else { host.networkChanged() }
            let ready = try await waitUntil(15) {
                counter.counts.made >= round && host.isConnected && host.directEndpoints != previous
            }
            XCTAssertTrue(ready, "welcome must refresh learned routes")
            XCTAssertEqual(counter.counts.made, round)
            XCTAssertTrue(host.connectionPath?.isTailcat == true)
        }
        // Keep all four home routes in the snapshot throughout the idle minute too.
        _ = sandbox.registry.replaceAddresses(rows, for: mac.id)
        let learned = try XCTUnwrap(sandbox.registry.macs.first { $0.id == mac.id })
        host.setEndpoints(learned.routes.snapshot, reconnect: false)
        let directAttempts = dead.transports.count
        try await Task.sleep(for: .seconds(75))
        XCTAssertTrue(host.isConnected)
        XCTAssertEqual(counter.counts.made, 4)
        XCTAssertEqual(dead.transports.count, directAttempts)
        XCTAssertGreaterThan(directAttempts, 4)
        XCTAssertGreaterThan(silent.transports.count, 1)
        XCTAssertFalse(other.isConnected)
        await other.stop()
        await host.stop()
    }

    // MARK: Logs

    /// The forms a 32-byte key could be written in.
    static func forms(of key: Data) -> [String] {
        [key.map { String(format: "%02x", $0) }.joined(), key.base64EncodedString(),
         key.base64EncodedString().replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")]
    }

    /// No secret in the engine's logs (its output and its log files) nor in this process's
    /// messages in the app's subsystem.
    func assertNoSecretsInTheLogs(_ engine: EngineHarness, secrets: [(name: String, text: String)],
                                  file: StaticString = #filePath, line: UInt = #line) async throws {
        var logs = ["engine output": engine.log()]
        let files = FileManager.default.enumerator(at: engine.root, includingPropertiesForKeys: nil)
        while let url = files?.nextObject() as? URL {
            guard url.pathExtension == "log" || url.lastPathComponent.contains(".log.") else { continue }
            logs[url.lastPathComponent] = (try? String(contentsOf: url, encoding: .utf8)) ?? ""
        }
        let store = try OSLogStore(scope: .currentProcessIdentifier)
        let entries = try store.getEntries(at: store.position(date: Date().addingTimeInterval(-900)),
                                           matching: NSPredicate(format: "subsystem == %@",
                                                                 DiagnosticNames.logSubsystem))
        logs["app"] = entries.compactMap { $0 as? OSLogEntryLog }.map(\.composedMessage).joined(separator: "\n")
        XCTAssertFalse(logs["engine output", default: ""].isEmpty, "the engine wrote no log", file: file, line: line)
        XCTAssertFalse(logs["app", default: ""].isEmpty, "the app wrote no log", file: file, line: line)
        for (source, text) in logs {
            for secret in secrets where text.contains(secret.text) {
                XCTFail("\(secret.name) in \(source)", file: file, line: line)
            }
        }
    }
}

/// A TCP path on 127.0.0.1 to the engine's port that a test can cut, as when the phone leaves
/// the wifi: its listener and every connection close at once.
final class LoopbackCutProxy: @unchecked Sendable {
    private(set) var port: UInt16 = 0
    private let listener: NWListener
    private let queue = DispatchQueue(label: "test.cut-proxy")
    private let lock = NSLock()
    private var connections: [NWConnection] = []
    private var isCut = false

    init(to target: UInt16) throws {
        let parameters = NWParameters.tcp
        parameters.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
        listener = try NWListener(using: parameters)
        let ready = DispatchSemaphore(value: 0)
        listener.stateUpdateHandler = { state in
            if case .ready = state { ready.signal() }
        }
        listener.newConnectionHandler = { [weak self] inbound in
            guard let self else { return inbound.cancel() }
            let outbound = NWConnection(host: "127.0.0.1", port: NWEndpoint.Port(rawValue: target)!, using: .tcp)
            let kept = self.lock.withLock { () -> Bool in
                guard !self.isCut else { return false }
                self.connections += [inbound, outbound]
                return true
            }
            guard kept else { return inbound.cancel() }
            inbound.start(queue: self.queue)
            outbound.start(queue: self.queue)
            Self.pipe(inbound, outbound)
            Self.pipe(outbound, inbound)
        }
        listener.start(queue: queue)
        guard ready.wait(timeout: .now() + 5) == .success, let port = listener.port?.rawValue else {
            listener.cancel()
            throw IOSClientSetupError("the cut proxy did not listen")
        }
        self.port = port
    }

    private static func pipe(_ from: NWConnection, _ to: NWConnection) {
        from.receive(minimumIncompleteLength: 1, maximumLength: 64 * 1024) { data, _, isComplete, error in
            if let data, !data.isEmpty {
                to.send(content: data, completion: .contentProcessed { _ in })
            }
            if isComplete || error != nil {
                from.cancel()
                to.cancel()
                return
            }
            pipe(from, to)
        }
    }

    func cut() {
        let all = lock.withLock { () -> [NWConnection] in
            isCut = true
            defer { connections = [] }
            return connections
        }
        listener.cancel()
        all.forEach { $0.cancel() }
    }
}

extension TailcatClientScenarios {
    @MainActor
    func testTailcat_tunnelOnlySettingsAndPairing() async throws {
        let (engine, _) = try await startTailcatEngine()
        let unix = unixClient(engine, name: "Settings")
        try await connectOrFail(unix, engine)
        _ = try await unix.call(RPCMethods.LocalNetworkStatus.self, .init())
        _ = try await unix.call(RPCMethods.RemoteStatus.self, .init())
        let settings = unix.settings
        XCTAssertEqual(settings.remote?.relayFixed, true)
        XCTAssertFalse(settings.canEdit(.relay(.init(kind: .none))))
        let closed = await settings.apply(.direct(false))
        XCTAssertTrue(closed)
        let link = try await tailcatLink(engine)
        XCTAssertTrue(link.hosts.isEmpty)
        let window = EnginePairingWindow(try await openPairingWindow(engine))
        XCTAssertFalse(window.offersPIN(direct: settings.direct))
        let qr = try XCTUnwrap(EnginePairingModel.qrCode(for: window.link))
        let scan = try XCTUnwrap(PairingQRTests.decodeQR(qr).first)
        XCTAssertTrue(scan == window.link)
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let counter = TunnelCounter()
        let flow = tailcatPairingFlow(sandbox, identity: identity, log: IOSTransportLog(), counter: counter)
        await flow.pair(linkText: scan)
        XCTAssertEqual(flow.phase, .success)
        XCTAssertGreaterThan(counter.counts.opened, 0)
        XCTAssertTrue(flow.pairedWelcome?.authenticated == true)

        // A pasted link gets its own window, identity and confirmation.
        let pasteWindow = EnginePairingWindow(try await openPairingWindow(engine))
        XCTAssertFalse(pasteWindow.offersPIN(direct: settings.direct))
        let second = try makeSandbox(engine)
        let tablet = try IOSTestIdentity.make(commonName: "Test iPad", in: engine.root)
        let paste = tailcatPairingFlow(second, identity: tablet, log: IOSTransportLog())
        paste.offerLink(pasteWindow.link)
        XCTAssertTrue(paste.pendingLink?.hosts.isEmpty == true)
        paste.pairWithLink()
        let paired = try await waitUntil(20) { paste.phase == .success }
        XCTAssertTrue(paired)
        XCTAssertTrue(paste.pairedWelcome?.authenticated == true)

        let mac = try XCTUnwrap(flow.pairedMac)
        let (device, gate, _) = try await connectThroughTheTunnel(engine, sandbox: sandbox, mac: mac,
                                                                 identity: identity)
        XCTAssertTrue(device.connectionPath?.isTailcat == true)
        try await checkConnectionSettings(unix, device)
        XCTAssertTrue(device.settings.localOnly(after: .remote(false)))
        let accepted = await device.settings.apply(.remote(false))
        XCTAssertTrue(accepted)
        XCTAssertNil(device.settings.failure)
        let offline = try await waitUntil(10) { !device.settings.online && !gate.holdsTunnel }
        XCTAssertTrue(offline)
        XCTAssertEqual(device.settings.remote?.enabled, false)
        _ = try await unix.call(RPCMethods.RemoteStatus.self, .init())
        XCTAssertTrue(settings.localOnly())
        XCTAssertEqual(settings.remote?.enabled, false)
        let reopened = await settings.apply(.direct(true))
        XCTAssertTrue(reopened)
        await device.stop()
        let (lan, _) = try tailcatHostConnection(sandbox, mac: mac, identity: identity, primary: try endpoint(engine))
        _ = await lan.connect()
        try await checkConnectionSettings(unix, lan)
        XCTAssertEqual(lan.settings.direct?.enabled, true)
    }
}
