// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The iPhone's pairing flow (`EnginePairingFlow`, the object
/// `OnboardingView` and `AddMacPairingView` use) pairs with the PIN over KoeWire against an
/// engine of the harness. The registry of Macs, the pins and the identity are throwaway: a
/// file and a defaults suite of the test, an isolated pin store, an identity in memory.
extension IOSClientScenarios {

    // MARK: Pairing with the PIN

    @MainActor
    func testPin_pairsSavesAndReconnectsAuthenticated() async throws {
        let engine = try await startTCPEngine()
        let window = try await openPairingWindow(engine)
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let log = IOSTransportLog()
        let flow = pairingFlow(sandbox, identity: identity, log: log)
        let target = try endpoint(engine)

        await flow.connect(host: target.host, port: target.port)
        XCTAssertEqual(flow.phase, .awaitingPin, "the flow asks for the PIN once connected\n\(engine.logSinceStart())")
        await flow.pair(pin: window.pin)
        XCTAssertEqual(flow.phase, .success, "paired\n\(engine.logSinceStart())")

        // One PIN exchange, with the device's name and the iPhone's `ClientInfo`, and one
        // confirmation; no pairing.claim, and the PIN in no frame.
        let exchanges = Self.pinExchanges(log.sent)
        XCTAssertEqual(exchanges.count, 1, "a single pairing.pin_exchange goes out")
        XCTAssertEqual(exchanges.first?.sid.count, EngineCPace.sidSize)
        XCTAssertEqual(exchanges.first?.share.count, EngineCPace.shareSize)
        XCTAssertEqual(exchanges.first?.deviceName, "Test iPhone")
        XCTAssertEqual(exchanges.first?.client.kind, .ios)
        XCTAssertEqual(Self.pairingCalls(log.sent), [RPCMethods.PairingPinExchange.name, RPCMethods.PairingPinConfirm.name])
        XCTAssertFalse(Self.frames(log.sent, contain: window.pin), "the PIN travels in no frame")

        // Reconnected pinning the certificate, with an authenticated welcome.
        XCTAssertGreaterThanOrEqual(log.count, 2, "a second connection after the engine's close")
        let welcome = try XCTUnwrap(flow.pairedWelcome)
        XCTAssertTrue(welcome.authenticated)

        // What is saved.
        XCTAssertEqual(sandbox.registry.macs.count, 1)
        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        XCTAssertEqual(mac.name, welcome.engine.engineName)
        XCTAssertEqual(mac.localHost, "127.0.0.1")
        XCTAssertEqual(mac.port, target.port)
        XCTAssertNil(mac.remoteHost)
        let deviceId = try XCTUnwrap(welcome.deviceID)
        XCTAssertTrue(mac.hasDeviceId(deviceId), "deviceId \(mac.deviceId) is the engine's \(deviceId)")
        XCTAssertEqual(mac.engineId, welcome.engine.engineID)
        XCTAssertEqual(sandbox.registry.activeMacId, mac.id, "the first Mac becomes the active one")
        let presented = try XCTUnwrap(log.all.first?.inner.serverCertificateDER)
        XCTAssertEqual(sandbox.pins.pinnedCertificate(for: mac.id), presented,
                       "the pin is the certificate the engine presented in TLS (= engine_certificate)")
        XCTAssertEqual(sandbox.pins.trustedDevices.count, 1)
        XCTAssertEqual(flow.pairedMac?.id, mac.id)
    }

    // MARK: A wrong PIN

    @MainActor
    func testPin_wrongPinIsAskedAgainOnTheSameConnection() async throws {
        let engine = try await startTCPEngine()
        let window = try await openPairingWindow(engine)
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let log = IOSTransportLog()
        let flow = pairingFlow(sandbox, identity: identity, log: log)
        let target = try endpoint(engine)

        await flow.connect(host: target.host, port: target.port)
        await flow.pair(pin: Self.otherPin(than: window.pin))
        XCTAssertEqual(flow.phase, .awaitingPin)
        XCTAssertEqual(flow.pinError, .wrongPin)
        XCTAssertEqual(EnginePairingError.wrongPin.message, L10n.incorrectPin)
        XCTAssertEqual(log.count, 1, "no new connection for another try")
        XCTAssertTrue(sandbox.registry.macs.isEmpty)
        XCTAssertTrue(sandbox.pins.trustedDevices.isEmpty)

        await flow.pair(pin: window.pin)
        XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        XCTAssertEqual(Self.pinExchanges(log.all.first?.sent ?? []).count, 2, "both exchanges on the first connection")
        XCTAssertEqual(sandbox.registry.macs.count, 1)
        XCTAssertNotNil(sandbox.registry.macs.first.flatMap { sandbox.pins.pinnedCertificate(for: $0.id) })
    }

    // MARK: A closed window and the attempt limit

    @MainActor
    func testPin_closedWindowAndRateLimitedSaveNothing() async throws {
        let engine = try await startTCPEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let target = try endpoint(engine)

        // No window open.
        let flow = pairingFlow(sandbox, identity: identity, log: IOSTransportLog())
        await flow.connect(host: target.host, port: target.port)
        await flow.pair(pin: "123456")
        XCTAssertEqual(flow.phase, .failed(.pairingClosed))
        XCTAssertEqual(EnginePairingError.pairingClosed.message, L10n.pairingErrorClosed)

        // A window opened and then closed with pairing.close.
        let window = try await openPairingWindow(engine)
        try await closePairingWindow(engine)
        await flow.connect(host: target.host, port: target.port)
        await flow.pair(pin: window.pin)
        XCTAssertEqual(flow.phase, .failed(.pairingClosed))
        assertNothingSaved(sandbox)

        // Three wrong PINs from this address, then the engine says rate_limited.
        let open = try await openPairingWindow(engine)
        await flow.connect(host: target.host, port: target.port)
        for attempt in 1...3 {
            await flow.pair(pin: Self.otherPin(than: open.pin))
            XCTAssertEqual(flow.phase, .awaitingPin, "wrong PIN \(attempt)")
            XCTAssertEqual(flow.pinError, .wrongPin)
        }
        await flow.pair(pin: open.pin)
        XCTAssertEqual(flow.phase, .failed(.rateLimited))
        XCTAssertEqual(EnginePairingError.rateLimited.message, L10n.pairingErrorRateLimited)
        assertNothingSaved(sandbox)

        // Every error has its own text.
        let errors: [EnginePairingError] = [.wrongPin, .pairingClosed, .rateLimited, .certificateMismatch,
                                            .verificationFailed, .unreachable]
        XCTAssertEqual(Set(errors.map(\.message)).count, errors.count)
    }

    /// The attempt limit counts PIN exchanges, so an exchange cut
    /// before its `pin_confirm` costs an attempt like a wrong PIN, and the flow still shows the
    /// same errors: one abandoned and two wrong, then the right PIN is `rate_limited`.
    @MainActor
    func testPin_abandonedExchangeCountsAsAnAttempt() async throws {
        let engine = try await startTCPEngine()
        let window = try await openPairingWindow(engine)
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let target = try endpoint(engine)

        let info = Self.phoneInfo()
        let log = IOSTransportLog()
        let phone = tcpClient(primary: target, identity: identity.device, trust: .pairing, log: log, info: info)
        guard case .unauthenticated = await phone.connect() else {
            return XCTFail("pairing connection\n\(engine.logSinceStart())")
        }
        let presented = try XCTUnwrap(log.last?.inner.serverCertificateDER)
        let abandoned = try EngineCPaceInitiator(pin: window.pin, serverCertificate: presented,
                                                 clientCertificate: identity.certificateDER)
        _ = try await phone.call(RPCMethods.PairingPinExchange.self,
                                 .init(sid: abandoned.sid, share: abandoned.share, deviceName: info.deviceName,
                                       client: info),
                                 timeout: .seconds(10))
        await phone.disconnect()

        let flow = pairingFlow(sandbox, identity: identity, log: IOSTransportLog())
        await flow.connect(host: target.host, port: target.port)
        for attempt in 1...2 {
            await flow.pair(pin: Self.otherPin(than: window.pin))
            XCTAssertEqual(flow.phase, .awaitingPin, "wrong PIN \(attempt)\n\(engine.logSinceStart())")
            XCTAssertEqual(flow.pinError, .wrongPin)
        }
        await flow.pair(pin: window.pin)
        XCTAssertEqual(flow.phase, .failed(.rateLimited), "\(engine.logSinceStart())")
        assertNothingSaved(sandbox)
    }

    // MARK: And «the engine already trusts this device»

    @MainActor
    func testPin_repairingAKnownMacUpdatesItsEntry() async throws {
        let engine = try await startTCPEngine()
        let target = try endpoint(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)

        // The user repairs an entry whose Mac made another certificate (a reinstalled one): it is kept.
        let byHost = try makeSandbox(engine)
        let oldPin = try IOSTestIdentity.make(commonName: "Old Mac", in: engine.root).certificateDER
        let known = PairedMac(id: UUID(), name: "Old name", localHost: "127.0.0.1", remoteHost: "mac.tail0.ts.net",
                              port: target.port, deviceId: UUID(), addedAt: Date(), lastConnectedAt: nil)
        byHost.registry.add(known)
        try byHost.pins.addTrustedDevice(id: known.id, name: known.name, certificateDER: oldPin)
        var window = try await openPairingWindow(engine)
        let flow = pairingFlow(byHost, identity: identity, log: IOSTransportLog())
        await flow.connect(repairing: known, host: target.host)
        await flow.pair(pin: window.pin)
        XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        XCTAssertEqual(byHost.registry.macs.count, 1)
        let updated = try XCTUnwrap(byHost.registry.macs.first)
        XCTAssertEqual(updated.id, known.id)
        XCTAssertEqual(updated.remoteHost, "mac.tail0.ts.net")
        XCTAssertEqual(updated.port, known.port)
        XCTAssertNotEqual(updated.deviceId, known.deviceId)
        let certificate = try XCTUnwrap(byHost.pins.pinnedCertificate(for: known.id))
        XCTAssertNotEqual(certificate, oldPin)
        XCTAssertEqual(byHost.pins.trustedDevices.count, 1)

        // The same certificate under another host: that entry is updated, none is added. The
        // engine already trusts this device, so the connection comes up authenticated and
        // the PIN exchange is admitted all the same.
        let byCertificate = try makeSandbox(engine)
        let edited = PairedMac(id: UUID(), name: "My Mac", localHost: "studio.local", remoteHost: "studio.tail0.ts.net",
                               port: target.port, deviceId: UUID(), addedAt: Date(), lastConnectedAt: nil)
        byCertificate.registry.add(edited)
        try byCertificate.pins.addTrustedDevice(id: edited.id, name: edited.name, certificateDER: certificate)
        window = try await openPairingWindow(engine)
        let again = pairingFlow(byCertificate, identity: identity, log: IOSTransportLog())
        await again.connect(host: target.host, port: target.port)
        XCTAssertEqual(again.phase, .awaitingPin)
        await again.pair(pin: window.pin)
        XCTAssertEqual(again.phase, .success, "\(engine.logSinceStart())")
        XCTAssertEqual(byCertificate.registry.macs.map(\.id), [edited.id])
        XCTAssertEqual(byCertificate.registry.macs.first?.remoteHost, "studio.tail0.ts.net")
        XCTAssertEqual(byCertificate.registry.macs.first?.port, target.port)

        // The engine trusts this device but the iPhone lost its entry: the PIN makes it again.
        let empty = try makeSandbox(engine)
        window = try await openPairingWindow(engine)
        let fresh = pairingFlow(empty, identity: identity, log: IOSTransportLog())
        await fresh.connect(host: target.host, port: target.port)
        await fresh.pair(pin: window.pin)
        XCTAssertEqual(fresh.phase, .success, "\(engine.logSinceStart())")
        XCTAssertEqual(empty.registry.macs.count, 1)
        XCTAssertEqual(empty.registry.macs.first.flatMap { empty.pins.pinnedCertificate(for: $0.id) }, certificate)
    }

    // MARK: Cancel

    @MainActor
    func testPin_cancelLeavesNothing() async throws {
        let engine = try await startTCPEngine()
        let window = try await openPairingWindow(engine)
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let flow = pairingFlow(sandbox, identity: identity, log: IOSTransportLog())
        let target = try endpoint(engine)

        await flow.connect(host: target.host, port: target.port)
        XCTAssertEqual(flow.phase, .awaitingPin)
        flow.cancel()
        XCTAssertEqual(flow.phase, .idle)
        flow.submitPin(window.pin)
        XCTAssertEqual(flow.phase, .idle, "a PIN after cancelling goes nowhere")
        assertNothingSaved(sandbox)

        // Unreachable: a port nobody listens on.
        await flow.connect(host: "127.0.0.1", port: try Self.closedPort())
        XCTAssertEqual(flow.phase, .failed(.unreachable))
        XCTAssertEqual(EnginePairingError.unreachable.message, L10n.pairingErrorUnreachable)
        assertNothingSaved(sandbox)
    }

    // MARK: Helpers

    typealias Sandbox = PairingSandbox

    /// A registry and a pin store of the test: a file in `root` and a defaults suite of the
    /// test host's own, removed by the teardown.
    @MainActor
    func makeSandbox(_ engine: EngineHarness) throws -> Sandbox {
        try makeSandbox(root: engine.root)
    }

    /// The app's flow with a test identity, whose TCP transports are recorded in `log`.
    @MainActor
    func pairingFlow(_ sandbox: Sandbox, identity: IOSTestIdentity, log: IOSTransportLog,
                     info: ClientInfo = phoneInfo()) -> EnginePairingFlow {
        let environment = EnginePairingFlow.Environment(
            identity: { identity.device }, deviceName: info.deviceName, client: info,
            makeTransport: { endpoint, identity, trust in
                let transport = RecordingTransport(EngineTCPTransport(primary: endpoint, identity: identity,
                                                                      trust: trust))
                log.append(transport)
                return transport
            })
        let flow = EnginePairingFlow(environment: environment, macRegistry: sandbox.registry, pins: sandbox.pins)
        addTeardownBlock { @MainActor in flow.cancel() }
        return flow
    }

    func openPairingWindow(_ engine: EngineHarness) async throws -> PairingOpenResult {
        let unix = unixClient(engine, name: "pairing window")
        try await connectOrFail(unix, engine)
        let window = try await unix.call(RPCMethods.PairingOpen.self, .init(), timeout: .seconds(10))
        await unix.disconnect()
        return window
    }

    func closePairingWindow(_ engine: EngineHarness) async throws {
        let unix = unixClient(engine, name: "pairing window")
        try await connectOrFail(unix, engine)
        _ = try await unix.call(RPCMethods.PairingClose.self, .init(), timeout: .seconds(10))
        await unix.disconnect()
    }

    /// The rpcs among what a client sent.
    static func rpcs(_ messages: [EngineTransportMessage]) -> [RPC] {
        messages.compactMap { message in
            guard case .binary(let data) = message, let frame = try? Frame.decode(data),
                  case .rpc(let rpc) = frame.message else { return nil }
            return rpc
        }
    }

    /// The `pairing.*` methods a client called, in order.
    static func pairingCalls(_ messages: [EngineTransportMessage]) -> [String] {
        rpcs(messages).map(\.method).filter { $0.hasPrefix("pairing.") }
    }

    /// The `pairing.claim` params among what a client sent.
    static func claims(_ messages: [EngineTransportMessage]) -> [PairingClaimParams] {
        rpcs(messages).filter { $0.method == RPCMethods.PairingClaim.name }
            .compactMap { try? PairingClaimParams(value: .map($0.params ?? [:])) }
    }

    /// The `pairing.pin_exchange` params among what a client sent.
    static func pinExchanges(_ messages: [EngineTransportMessage]) -> [PairingPinExchangeParams] {
        rpcs(messages).filter { $0.method == RPCMethods.PairingPinExchange.name }
            .compactMap { try? PairingPinExchangeParams(value: .map($0.params ?? [:])) }
    }

    /// Whether `text` shows up, as UTF-8, in any frame a client sent.
    static func frames(_ messages: [EngineTransportMessage], contain text: String) -> Bool {
        let needle = Data(text.utf8)
        return messages.contains { $0.data.range(of: needle) != nil }
    }

    static func otherPin(than pin: String) -> String {
        String(format: "%06d", ((Int(pin) ?? 0) + 1) % 1_000_000)
    }

    /// A loopback port that was free a moment ago (bound and released).
    static func closedPort() throws -> UInt16 {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { throw IOSClientSetupError("socket failed") }
        defer { Darwin.close(fd) }
        var address = sockaddr_in()
        address.sin_family = sa_family_t(AF_INET)
        address.sin_addr.s_addr = inet_addr("127.0.0.1")
        address.sin_port = 0
        var length = socklen_t(MemoryLayout<sockaddr_in>.size)
        let bound = withUnsafeMutablePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                Darwin.bind(fd, $0, length) == 0 && getsockname(fd, $0, &length) == 0
            }
        }
        guard bound else { throw IOSClientSetupError("bind failed") }
        return UInt16(bigEndian: address.sin_port)
    }
}

extension RecordingTransport: EnginePairingTransport {
    var serverCertificateDER: Data? { inner.serverCertificateDER }
    var connectedEndpoint: EngineTCPEndpoint? { inner.connectedEndpoint }
}

/// An in-memory engine connection that says it presented `certificate` in TLS.
final class DoubleWithCertificate: EnginePairingTransport, @unchecked Sendable {
    let inner: EngineTransportDouble
    let serverCertificateDER: Data?
    let connectedEndpoint: EngineTCPEndpoint?

    init(_ inner: EngineTransportDouble, certificate: Data, endpoint: EngineTCPEndpoint) {
        self.inner = inner
        serverCertificateDER = certificate
        connectedEndpoint = endpoint
    }

    var lastReceived: ContinuousClock.Instant? { inner.lastReceived }
    var incoming: AsyncStream<EngineTransportEvent> { inner.incoming }
    func open() async throws { try await inner.open() }
    func send(_ message: EngineTransportMessage) async throws { try await inner.send(message) }
    func ping() async throws { try await inner.ping() }
    func close() { inner.close() }
}

/// A registry and a pin store of a test, nothing of the app's.
@MainActor
struct PairingSandbox {
    let registry: MacRegistry
    let pins: CertificateService
    /// The registry's `paired_macs.json`.
    var storeURL: URL
}

extension XCTestCase {
    /// A registry and a pin store of the test: a file in `root` and a defaults suite of the
    /// test host's own, removed by the teardown.
    @MainActor
    func makeSandbox(root: URL, tailcatCredentials: TailcatCredentialStore = .inMemory()) throws -> PairingSandbox {
        let dir = root.appendingPathComponent("sandbox-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let suiteName = "ai.koecode.macos.testhost.pairing-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        addTeardownBlock { defaults.removePersistentDomain(forName: suiteName) }
        let pins = CertificateService(isolatedTrustedDevicesAt: dir.appendingPathComponent("trusted_devices.json"))
        let storeURL = dir.appendingPathComponent("paired_macs.json")
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                                   storage: .isolated(storeURL: storeURL, defaults: defaults,
                                                     tailcatCredentials: tailcatCredentials))
        return PairingSandbox(registry: registry, pins: pins, storeURL: storeURL)
    }

    @MainActor
    func assertNothingSaved(_ sandbox: PairingSandbox, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(sandbox.registry.macs.isEmpty, "no entry: \(sandbox.registry.macs)", file: file, line: line)
        XCTAssertTrue(sandbox.pins.trustedDevices.isEmpty, "no pin", file: file, line: line)
        XCTAssertNil(sandbox.registry.activeMacId, file: file, line: line)
    }
}

/// The engine's side (party B) of the PIN exchange, for engine doubles: it answers
/// `pairing.pin_exchange` with its Yb and `pairing.pin_confirm` with a good `Tb` when the
/// client's `Ta` matches, `invalid_credentials` otherwise. Built from `EngineCPace`'s
/// primitives, which the shared vectors check. `behaviour` makes it someone in between
/// answering by itself.
final class CPaceResponderDouble: @unchecked Sendable {
    enum Behaviour {
        /// The engine: `Tb` only after a good `Ta`.
        case honest
        /// Answers `pin_confirm` with its own `Tb` whatever `Ta` was (someone in between who
        /// guessed a PIN and plays the engine).
        case answersAnyway
        /// Honest, but its `Tb` has a flipped bit.
        case badConfirmation
        /// Answers `pin_exchange` with a low-order share (all zeros).
        case lowOrderShare
    }

    private let lock = NSLock()
    private let behaviour: Behaviour
    private let pin: String
    private let ci: [UInt8]
    private var pending: (sid: [UInt8], ya: [UInt8], yb: [UInt8], macKey: [UInt8])?
    private var _confirmed = 0

    /// How many `Ta` matched.
    var confirmed: Int { lock.withLock { _confirmed } }

    init(pin: String, serverCertificate: Data, clientCertificate: Data, behaviour: Behaviour = .honest) {
        self.pin = pin
        self.behaviour = behaviour
        ci = EngineCPace.channelID(serverCertificate: serverCertificate, clientCertificate: clientCertificate)
    }

    /// A `FakeEngine.rpcResponder` that pairs with `engineCertificate` and `engine`.
    func responder(engineCertificate: Data, engine: EngineInfo,
                   deviceID: String = UUID().uuidString.lowercased()) -> @Sendable (RPC) -> RPCResult? {
        { [self] rpc in
            switch rpc.method {
            case RPCMethods.PairingPinExchange.name:
                guard let params = try? PairingPinExchangeParams(value: .map(rpc.params ?? [:])),
                      let yb = try? exchange(sid: Array(params.sid), ya: Array(params.share)) else {
                    return .failure(id: rpc.id, code: .invalidParams, message: "bad share")
                }
                return RPCResult(id: rpc.id, RPCMethods.PairingPinExchange.self, result: .init(share: Data(yb)))
            case RPCMethods.PairingPinConfirm.name:
                guard let params = try? PairingPinConfirmParams(value: .map(rpc.params ?? [:])),
                      let tb = confirm(ta: Array(params.confirmation)) else {
                    return .failure(id: rpc.id, code: .invalidCredentials, message: "wrong confirmation")
                }
                return RPCResult(id: rpc.id, RPCMethods.PairingPinConfirm.self, result: .init(
                    deviceID: deviceID, engineCertificate: engineCertificate, engine: engine, confirmation: Data(tb)))
            default:
                return nil
            }
        }
    }

    private func exchange(sid: [UInt8], ya: [UInt8]) throws -> [UInt8] {
        let generator = EngineCPace.calculateGenerator(prs: Array(pin.utf8), ci: ci, sid: sid)
        let scalar = try EngineCPace.randomBytes(32)
        let share = try EngineCPace.scalarMultVfy(scalar: scalar, point: generator)
        let k = try EngineCPace.scalarMultVfy(scalar: scalar, point: ya)
        let isk = EngineCPace.isk(sid: sid, k: k, ya: ya, yb: share)
        lock.withLock { pending = (sid, ya, share, EngineCPace.macKey(sid: sid, isk: isk)) }
        return behaviour == .lowOrderShare ? [UInt8](repeating: 0, count: share.count) : share
    }

    private func confirm(ta: [UInt8]) -> [UInt8]? {
        lock.withLock {
            defer { pending = nil }
            guard let pending else { return nil }
            let matches = EngineCPace.tag(macKey: pending.macKey, share: pending.ya) == ta
            if matches { _confirmed += 1 }
            guard matches || behaviour == .answersAnyway else { return nil }
            var tb = EngineCPace.tag(macKey: pending.macKey, share: pending.yb)
            if behaviour == .badConfirmation { tb[0] ^= 0x01 }
            return tb
        }
    }
}
