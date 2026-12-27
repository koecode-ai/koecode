// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import Security
import XCTest
@testable import KoeCode

/// The iPhone and iPad client on the Mac, against a child engine of the harness listening TLS
/// on `127.0.0.1:<free port>`. Run only under the oracle (`KOE_ORACLE=1`); outside it the whole
/// class is skipped.
///
/// Nothing here touches the user's data: identities are throwaway, in memory (never the
/// `com.koecode.identity` keychain item), every engine and file lives in the harness's folder,
/// and no `MacRegistry`, `trusted_devices.json` or defaults of the app are read or written.
class IOSClientScenarios: XCTestCase {
    static let skipReason = "only with KOE_ORACLE=1"

    var configuration: EngineHarness.Configuration { .current }

    override func setUpWithError() throws {
        try super.setUpWithError()
        guard configuration.isOracle else { throw XCTSkip(Self.skipReason) }
    }

    // MARK: Engine

    /// A child engine listening TLS on 127.0.0.1 (never 8765 nor every interface), shut down
    /// by the teardown. An engine that opens TCP only once it has the app's identity gets a
    /// fixture identity with `identity.import` over its Unix socket first. `harness` replaces the
    /// oracle's engine (the push scenarios run its `koecode_testkey` build).
    func startTCPEngine(_ options: EngineHarness.Options = EngineHarness.Options(),
                        harness: EngineHarness.Configuration? = nil) async throws -> EngineHarness {
        var options = options
        options.listenTCP = true
        options.waitForTCP = false
        let engine = try EngineHarness.start(options, for: self, configuration: harness ?? configuration)
        try await ensureTCPListening(engine)
        return engine
    }

    /// Waits for the engine's port; when it does not open by itself, imports a fixture
    /// identity (which needs the test host to be `mac_app`, i.e. a `koecode_testapp` engine).
    func ensureTCPListening(_ engine: EngineHarness, timeout: TimeInterval = 10) async throws {
        guard let port = engine.port else { throw IOSClientSetupError("the engine has no TCP port") }
        if try await waitForPort(port, engine: engine, seconds: 1.5) { return }
        guard engine.configuration.engineIsTestApp else {
            throw IOSClientSetupError("the engine does not listen on 127.0.0.1:\(port) and only a "
                                      + "koecode_testapp engine accepts identity.import from the test host")
        }
        let fixture = try IOSTestIdentity.make(commonName: "Fixture Mac", in: engine.root)
        let unix = unixClient(engine, name: "identity import")
        defer { Task { await unix.disconnect() } }
        try await connectOrFail(unix, engine)
        _ = try await unix.call(RPCMethods.IdentityImport.self,
                                .init(privateKey: fixture.privateKey.x963Representation,
                                      certificate: fixture.certificateDER),
                                timeout: .seconds(10))
        guard try await waitForPort(port, engine: engine, seconds: timeout) else {
            throw IOSClientSetupError("127.0.0.1:\(port) did not accept after identity.import\n\(engine.logSinceStart())")
        }
    }

    private func waitForPort(_ port: Int, engine: EngineHarness, seconds: TimeInterval) async throws -> Bool {
        let deadline = Date().addingTimeInterval(seconds)
        while Date() < deadline {
            if EngineHarness.connects(loopbackPort: port) { return true }
            try await Task.sleep(for: .milliseconds(20))
        }
        return EngineHarness.connects(loopbackPort: port)
    }

    func endpoint(_ engine: EngineHarness) throws -> EngineTCPEndpoint {
        guard let port = engine.port, let port16 = UInt16(exactly: port) else {
            throw IOSClientSetupError("the engine has no TCP port")
        }
        return EngineTCPEndpoint(host: "127.0.0.1", port: port16)
    }

    // MARK: Clients

    /// A core over the engine's Unix socket: the test host's own role (`cli`, or `mac_app` with
    /// a `koecode_testapp` engine), for preparing data and acting as «another client».
    func unixClient(_ engine: EngineHarness, name: String) -> EngineClient {
        var timing = EngineClientConfiguration.Timing()
        timing.reconnectInitialDelay = .milliseconds(100)
        timing.reconnectMaxDelay = .seconds(1)
        let client = EngineClient(configuration: EngineClientConfiguration(
            transportFactory: EngineUnixTransport.factory(socketPath: engine.socketPath),
            client: ClientInfo(kind: .cli, deviceName: name, appVersion: "test",
                               osVersion: ProcessInfo.processInfo.operatingSystemVersionString),
            timing: timing), settings: EngineConnectionSettings(role: .local))
        addTeardownBlock { await client.disconnect() }
        return client
    }

    /// The `hello` client of an iPhone (or an iPad).
    static func phoneInfo(tablet: Bool = false, name: String = "Test iPhone") -> ClientInfo {
        ClientInfo(kind: tablet ? .ipad : .ios, isTablet: tablet, deviceName: name, appVersion: "test",
                   osVersion: "iOS test", deviceModel: tablet ? "iPad" : "iPhone")
    }

    /// A core over TCP + mutual TLS, as the iPhone's, whose transports are recorded in `log`.
    func tcpClient(primary: EngineTCPEndpoint,
                   identity: EngineDeviceIdentity, trust: EngineServerTrust,
                   log: IOSTransportLog = IOSTransportLog(), info: ClientInfo = phoneInfo(),
                   timing: EngineClientConfiguration.Timing? = nil,
                   transportTiming: EngineTCPTransport.Timing = .init(),
                   capabilities: [Capability] = []) -> EngineClient {
        var clientTiming = timing ?? EngineClientConfiguration.Timing()
        if timing == nil {
            clientTiming.reconnectInitialDelay = .milliseconds(200)
            clientTiming.reconnectMaxDelay = .seconds(2)
        }
        let inner = EngineTCPTransport.factory(primary: primary, identity: identity,
                                               trust: trust, timing: transportTiming)
        let client = EngineClient(configuration: EngineClientConfiguration(
            transportFactory: {
                // swiftlint:disable:next force_cast
                let transport = RecordingTransport(inner() as! EngineTCPTransport, observeCompression: capabilities.contains(.deflate))
                log.append(transport)
                return transport
            },
            client: info, capabilities: capabilities,
            timing: clientTiming))
        addTeardownBlock { await client.disconnect() }
        return client
    }

    /// The iPhone's `HostConnection` to `primary` (and `fallback`) with the paired identity and
    /// pin, feeding `appState`; its transports are recorded in `log`. Stopped by the teardown.
    @MainActor
    func hostConnection(primary: EngineTCPEndpoint, fallback: EngineTCPEndpoint? = nil,
                        identity: EngineDeviceIdentity, trust: EngineServerTrust,
                        appState: AppState? = nil, log: IOSTransportLog = IOSTransportLog(),
                        info: ClientInfo = phoneInfo(),
                        timing: EngineClientConfiguration.Timing? = nil) -> HostConnection {
        var configuration = HostConnection.Configuration(primary: primary, fallback: fallback, identity: identity,
                                                         trust: trust, client: info)
        if let timing { configuration.timing = timing }
        configuration.wrapTransport = { inner in
            let transport = RecordingTransport(inner)
            log.append(transport)
            return transport
        }
        let connection = HostConnection(configuration: configuration, appState: appState)
        addTeardownBlock { await connection.stop() }
        return connection
    }

    /// The `HostConnection` of a paired test client to `engine`, with its pin.
    @MainActor
    func hostConnection(_ engine: EngineHarness, _ paired: IOSTestClient, appState: AppState? = nil,
                        log: IOSTransportLog = IOSTransportLog(), info: ClientInfo = phoneInfo()) throws -> HostConnection {
        hostConnection(primary: try endpoint(engine), identity: paired.device,
                       trust: .pinned(paired.engineCertificate), appState: appState, log: log, info: info)
    }

    func connectOrFail(_ client: EngineClient, _ engine: EngineHarness,
                       file: StaticString = #filePath, line: UInt = #line) async throws {
        let state = await client.connect()
        guard state.info != nil else {
            throw IOSClientSetupError("not connected: \(state)\n\(engine.logSinceStart())")
        }
    }

    // MARK: Pairing

    /// «The test client»: a throwaway P-256 identity paired with `engine` — `pairing.open` over
    /// the Unix socket, then the PIN exchange over TCP in pairing mode — holding the
    /// `engine_certificate` it got, to pin.
    func pairTestClient(_ engine: EngineHarness, name: String = "Test iPhone",
                        tablet: Bool = false) async throws -> IOSTestClient {
        let identity = try IOSTestIdentity.make(commonName: name, in: engine.root)
        let unix = unixClient(engine, name: "pairing")
        try await connectOrFail(unix, engine)
        let window = try await unix.call(RPCMethods.PairingOpen.self, .init(), timeout: .seconds(10))
        await unix.disconnect()

        let log = IOSTransportLog()
        let phone = tcpClient(primary: try endpoint(engine), identity: identity.device, trust: .pairing, log: log,
                              info: Self.phoneInfo(tablet: tablet, name: name))
        let state = await phone.connect()
        guard case .unauthenticated = state else {
            throw IOSClientSetupError("pairing connection: \(state)\n\(engine.logSinceStart())")
        }
        let claim = try await pinPair(phone, pin: window.pin, serverCertificate: log.last?.inner.serverCertificateDER,
                                      identity: identity, info: Self.phoneInfo(tablet: tablet, name: name))
        await phone.disconnect()
        return IOSTestClient(identity: identity, deviceID: claim.deviceID,
                             engineCertificate: claim.engineCertificate,
                             pairingServerCertificate: log.last?.inner.serverCertificateDER)
    }
}

extension IOSClientScenarios {
    /// The PIN exchange by hand on a connection in pairing mode, as `EnginePairingFlow` runs
    /// it: `pairing.pin_exchange`, `pairing.pin_confirm`, and the engine's `Tb` checked.
    func pinPair(_ phone: EngineClient, pin: String, serverCertificate: Data?, identity: IOSTestIdentity,
                 info: ClientInfo) async throws -> PairingPinConfirmResult {
        let server = try XCTUnwrap(serverCertificate, "no certificate seen in TLS")
        var exchange = try EngineCPaceInitiator(pin: pin, serverCertificate: server,
                                                clientCertificate: identity.certificateDER)
        let shared = try await phone.call(RPCMethods.PairingPinExchange.self,
                                          .init(sid: exchange.sid, share: exchange.share,
                                                deviceName: info.deviceName, client: info),
                                          timeout: .seconds(10))
        let confirmation = try exchange.confirm(engineShare: shared.share)
        let result = try await phone.call(RPCMethods.PairingPinConfirm.self, .init(confirmation: confirmation),
                                          timeout: .seconds(10))
        try exchange.verify(engineConfirmation: result.confirmation)
        return result
    }
}

struct IOSClientSetupError: Error, CustomStringConvertible {
    let description: String
    init(_ description: String) { self.description = description }
}

/// A device paired with an engine of the harness in a test's preparation.
struct IOSTestClient {
    let identity: IOSTestIdentity
    let deviceID: String
    let engineCertificate: Data
    /// The DER the TCP transport saw while pairing, to compare with `engineCertificate`.
    let pairingServerCertificate: Data?

    var device: EngineDeviceIdentity { identity.device }
}

/// A throwaway P-256 identity: CryptoKit's key, a self-signed certificate made by
/// `/usr/bin/openssl` in the test's temporary folder, and a `SecIdentity` imported from a
/// PKCS#12 with `kSecImportToMemoryOnly`, so nothing reaches any keychain.
struct IOSTestIdentity {
    let privateKey: P256.Signing.PrivateKey
    let certificateDER: Data
    let device: EngineDeviceIdentity

    static func make(commonName: String, in root: URL) throws -> IOSTestIdentity {
        // Now and then SecPKCS12Import answers success with no identity in its items; a new
        // key and certificate import fine.
        for attempt in 1... {
            do {
                return try makeOnce(commonName: commonName, in: root)
            } catch let error as IOSClientSetupError where attempt < 3 && error.description.hasPrefix("SecPKCS12Import") {
                continue
            }
        }
        fatalError("unreachable")
    }

    private static func makeOnce(commonName: String, in root: URL) throws -> IOSTestIdentity {
        let dir = root.appendingPathComponent("identity-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let key = P256.Signing.PrivateKey()
        let keyPEM = dir.appendingPathComponent("key.pem")
        let certPEM = dir.appendingPathComponent("cert.pem")
        let p12 = dir.appendingPathComponent("identity.p12")
        try Data(key.pemRepresentation.utf8).write(to: keyPEM)
        let subject = "/CN=" + commonName.replacingOccurrences(of: "/", with: "-")
        try openssl(["req", "-x509", "-new", "-key", keyPEM.path, "-subj", subject, "-days", "2",
                     "-sha256", "-out", certPEM.path], in: dir)
        let password = UUID().uuidString
        try openssl(["pkcs12", "-export", "-inkey", keyPEM.path, "-in", certPEM.path, "-out", p12.path,
                     "-passout", "pass:\(password)"], in: dir)
        let der = try pemBody(String(contentsOf: certPEM, encoding: .utf8))

        var items: CFArray?
        let options: [String: Any] = [kSecImportExportPassphrase as String: password,
                                      kSecImportToMemoryOnly as String: true]
        let status = SecPKCS12Import(try Data(contentsOf: p12) as CFData, options as CFDictionary, &items)
        guard status == errSecSuccess, let first = (items as? [[String: Any]])?.first,
              let value = first[kSecImportItemIdentity as String] else {
            throw IOSClientSetupError("SecPKCS12Import (memory only) failed: \(status)")
        }
        // swiftlint:disable:next force_cast
        let identity = EngineDeviceIdentity(value as! SecIdentity)
        guard identity.certificateDER == der else {
            throw IOSClientSetupError("the imported identity's certificate is not the one made")
        }
        return IOSTestIdentity(privateKey: key, certificateDER: der, device: identity)
    }

    private static func openssl(_ arguments: [String], in dir: URL) throws {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/openssl")
        process.arguments = arguments
        process.currentDirectoryURL = dir
        // A config of its own, so neither the user's OPENSSL_CONF nor ~/.rnd are read.
        process.environment = ["PATH": "/usr/bin:/bin", "HOME": dir.path, "RANDFILE": dir.appendingPathComponent(".rnd").path]
        let output = Pipe()
        process.standardOutput = output
        process.standardError = output
        try process.run()
        process.waitUntilExit()
        let text = String(decoding: output.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
        guard process.terminationStatus == 0 else {
            throw IOSClientSetupError("openssl \(arguments.first ?? "") failed (\(process.terminationStatus)): \(text)")
        }
    }

    private static func pemBody(_ pem: String) throws -> Data {
        let body = pem.split(separator: "\n").filter { !$0.hasPrefix("-----") }.joined()
        guard let data = Data(base64Encoded: body) else { throw IOSClientSetupError("unreadable PEM") }
        return data
    }
}

/// Wraps the TCP transport the core uses and records what the client sent through it.
final class RecordingTransport: EngineTransport, @unchecked Sendable {
    let inner: EngineTCPTransport
    private let lock = NSLock()
    private var _sent: [EngineTransportMessage] = []
    let createdAt = Date()

    private let observeCompression: Bool
    private var largestEnvelope = 0
    var largestCompressedFrame: Int { lock.withLock { largestEnvelope } }

    init(_ inner: EngineTCPTransport, observeCompression: Bool = false) {
        self.inner = inner
        self.observeCompression = observeCompression
    }

    var sent: [EngineTransportMessage] { lock.withLock { _sent } }
    var lastReceived: ContinuousClock.Instant? { inner.lastReceived }
    var incoming: AsyncStream<EngineTransportEvent> {
        guard observeCompression else { return inner.incoming }
        return AsyncStream { continuation in
            let reader = Task { [self] in
                for await event in inner.incoming {
                    if case .message(.binary(let data)) = event, data.first == 0xc1 {
                        lock.withLock { largestEnvelope = max(largestEnvelope, data.count) }
                    }
                    continuation.yield(event)
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in reader.cancel() }
        }
    }

    func open() async throws { try await inner.open() }

    func send(_ message: EngineTransportMessage) async throws {
        lock.withLock { _sent.append(message) }
        try await inner.send(message)
    }

    func ping() async throws { try await inner.ping() }
    func close() { inner.close() }
}

/// Every transport a core asked its factory for, in order.
final class IOSTransportLog: @unchecked Sendable {
    private let lock = NSLock()
    private var transports: [RecordingTransport] = []

    func append(_ transport: RecordingTransport) { lock.withLock { transports.append(transport) } }
    var all: [RecordingTransport] { lock.withLock { transports } }
    var count: Int { lock.withLock { transports.count } }
    var last: RecordingTransport? { lock.withLock { transports.last } }
    var sent: [EngineTransportMessage] { all.flatMap(\.sent) }
}

extension IOSClientScenarios {
    @MainActor
    func testConnectionSettingsOverSocketAndPairedDevice() async throws {
        var options = EngineHarness.Options()
        options.remoteAccess = false
        let engine = try await startTCPEngine(options)
        let paired = try await pairTestClient(engine)
        let local = unixClient(engine, name: "Settings")
        try await connectOrFail(local, engine)
        let device = try hostConnection(engine, paired)
        try await exerciseConnectionSettings(local: local, device: device)

        if ProcessInfo.processInfo.environment["KOE_TEST_OWN_RELAY"] == "1" {
            let binary = try XCTUnwrap(TailcatTestRelay.binary(configuration))
            let relay = try TailcatTestRelay(binary: binary, for: self)
            let own = Relay(kind: .own, url: "https://\(relay.hostPort)")
            let accepted = await device.settings.apply(.relay(own))
            guard accepted else { return XCTFail("The test relay was rejected") }
            try await checkConnectionSettings(local, device)
            XCTAssertTrue(local.settings.privateConnection)
            XCTAssertEqual(local.settings.remote?.relay, own)
            XCTAssertEqual(local.settings.remote?.enabled, false)
            guard local.settings.remote?.relay == own else { return }
            let started = await local.settings.apply(.remote(true))
            XCTAssertTrue(started)
            try await waitUntil(15, "custom relay running on both clients") {
                local.settings.remote?.state == .running && device.settings.remote?.state == .running
            }
            try await checkConnectionSettings(local, device)
            let stopped = await device.settings.apply(.remote(false))
            guard stopped else { return XCTFail("The test tunnel did not stop") }
            try await checkConnectionSettings(local, device)
            XCTAssertEqual(local.settings.remote?.relay, own)
            guard local.settings.remote?.enabled == false else { return XCTFail("Tunnel still enabled") }
            let restored = await local.settings.apply(.relay(.init(kind: .koecode)))
            XCTAssertTrue(restored)
            try await checkConnectionSettings(local, device)
            XCTAssertFalse(device.settings.privateConnection)
            XCTAssertEqual(device.settings.remote?.relay?.kind, .koecode)
            print("settings-test verified custom relay and restored recommended relay")
        }
    }
}
