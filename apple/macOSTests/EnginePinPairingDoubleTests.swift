// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The iPhone's pairing flow (`EnginePairingFlow`) against engine doubles in memory: someone in
/// between, cancelling or switching Macs mid-exchange and a connection cut mid-way. No socket, no
/// process, no keychain: the transports are `FakeEngine`'s, the identities `IOSTestIdentity`'s
/// (memory only), the registry and pins a `PairingSandbox` in a temporary folder. Unlike
/// `IOSClientScenarios` it needs no engine, so `scripts/run-mac-tests.sh` runs it.
final class EnginePinPairingDoubleTests: XCTestCase {
    private let pin = "123456"
    private var root: URL!

    override func setUpWithError() throws {
        try super.setUpWithError()
        root = FileManager.default.temporaryDirectory.appendingPathComponent("pin-pairing-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        let root = root!
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
    }

    // MARK: Someone in between relays to the engine

    /// The relay presents its own certificate to the iPhone and its own client certificate to
    /// the engine, so the two sides' `CI` differ: with the right PIN the engine's check of `Ta`
    /// fails and it says `invalid_credentials`, which the iPhone cannot tell from a wrong PIN.
    @MainActor
    func test_relayingIntermediary_isAWrongPinAndSavesNothing() async throws {
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        let relayServer = try certificate("Relay server")
        let relayClient = try certificate("Relay client")
        let engineCertificate = try certificate("Real Mac")
        let sandbox = try makeSandbox(root: root)

        let fake = FakeEngine()
        fake.welcome = FakeEngine.makeWelcome(authenticated: false)
        // What the engine sees on its leg: its own certificate and the relay's client one.
        let engine = CPaceResponderDouble(pin: pin, serverCertificate: engineCertificate,
                                          clientCertificate: relayClient)
        fake.rpcResponder = engine.responder(engineCertificate: engineCertificate, engine: fake.welcome.engine)
        let flow = makeFlow(sandbox, identity: phone, engines: ["mac.test": (fake, relayServer)])

        await flow.connect(host: "mac.test", port: 9)
        XCTAssertEqual(flow.phase, .awaitingPin)
        await flow.pair(pin: pin)
        XCTAssertEqual(flow.phase, .awaitingPin, "asked again, as for a wrong PIN")
        XCTAssertEqual(flow.pinError, .wrongPin)
        XCTAssertEqual(flow.pinError?.message, L10n.incorrectPin)
        XCTAssertEqual(engine.confirmed, 0, "the engine never accepts a relayed Ta")
        assertNothingSaved(sandbox)

        // Another try through the same relay fails the same way, on the same connection.
        await flow.pair(pin: pin)
        XCTAssertEqual(flow.pinError, .wrongPin)
        XCTAssertEqual(engine.confirmed, 0)
        XCTAssertEqual(fake.transports.count, 1)
        XCTAssertEqual(pairingCalls(fake), [exchange, confirm, exchange, confirm])
        let wire = fake.transports.flatMap(\.sentFrames).map { $0.encode() }
        XCTAssertFalse(wire.contains { $0.range(of: Data(pin.utf8)) != nil }, "the relay never sees the PIN")
        assertNothingSaved(sandbox)
    }

    // MARK: Someone in between answers by itself

    /// It plays the engine with a guessed PIN and hands its own certificate (the one it
    /// presented in TLS): its `Tb` does not verify.
    @MainActor
    func test_answeringIntermediary_withAGuessedPin_failsVerification() async throws {
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        let relayServer = try certificate("Relay server")
        let sandbox = try makeSandbox(root: root)

        let fake = FakeEngine()
        fake.welcome = FakeEngine.makeWelcome(authenticated: false)
        let impostor = CPaceResponderDouble(pin: "654321", serverCertificate: relayServer,
                                            clientCertificate: phone.certificateDER, behaviour: .answersAnyway)
        fake.rpcResponder = impostor.responder(engineCertificate: relayServer, engine: fake.welcome.engine)
        let flow = makeFlow(sandbox, identity: phone, engines: ["mac.test": (fake, relayServer)])

        await flow.connect(host: "mac.test", port: 9)
        await flow.pair(pin: pin)
        XCTAssertEqual(flow.phase, .failed(.verificationFailed))
        XCTAssertEqual(impostor.confirmed, 0)
        assertVerificationFailedText()
        assertNothingSaved(sandbox)
        XCTAssertEqual(pairingCalls(fake), [exchange, confirm])
        XCTAssertEqual(fake.transports.count, 1, "no pinned reconnection")
    }

    /// The right exchange but a `Tb` with one bit flipped.
    @MainActor
    func test_wrongEngineConfirmation_failsVerification() async throws {
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        let presented = try certificate("Mac")
        let sandbox = try makeSandbox(root: root)

        let fake = FakeEngine()
        fake.welcome = FakeEngine.makeWelcome(authenticated: false)
        let responder = CPaceResponderDouble(pin: pin, serverCertificate: presented,
                                             clientCertificate: phone.certificateDER, behaviour: .badConfirmation)
        fake.rpcResponder = responder.responder(engineCertificate: presented, engine: fake.welcome.engine)
        let flow = makeFlow(sandbox, identity: phone, engines: ["mac.test": (fake, presented)])

        await flow.connect(host: "mac.test", port: 9)
        await flow.pair(pin: pin)
        XCTAssertEqual(responder.confirmed, 1, "only Tb is wrong")
        XCTAssertEqual(flow.phase, .failed(.verificationFailed))
        assertNothingSaved(sandbox)
        XCTAssertEqual(fake.transports.count, 1)
    }

    /// An engine double that runs its side of the exchange right (its `Tb` verifies) but hands
    /// over another certificate than the one it presented in TLS.
    @MainActor
    func test_engineCertificateNotThePresentedOne_failsVerification() async throws {
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        let presented = try certificate("Presented Mac")
        let claimed = try certificate("Claimed Mac")
        let sandbox = try makeSandbox(root: root)

        let fake = FakeEngine()
        fake.welcome = FakeEngine.makeWelcome(authenticated: false)
        let responder = CPaceResponderDouble(pin: pin, serverCertificate: presented,
                                             clientCertificate: phone.certificateDER)
        fake.rpcResponder = responder.responder(engineCertificate: claimed, engine: fake.welcome.engine)
        let flow = makeFlow(sandbox, identity: phone, engines: ["mac.test": (fake, presented)])

        await flow.connect(host: "mac.test", port: 9)
        XCTAssertEqual(flow.phase, .awaitingPin)
        await flow.pair(pin: pin)
        XCTAssertEqual(responder.confirmed, 1, "the double's Tb is a good one: only the certificate is wrong")
        XCTAssertEqual(flow.phase, .failed(.verificationFailed))
        assertVerificationFailedText()
        assertNothingSaved(sandbox)
        XCTAssertEqual(pairingCalls(fake), [exchange, confirm])
        XCTAssertEqual(fake.transports.count, 1, "no reconnection with a certificate that does not match")
    }

    /// A low-order share from the other side: abandoned before any `Ta` goes out.
    @MainActor
    func test_lowOrderEngineShare_failsVerificationWithoutConfirming() async throws {
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        let presented = try certificate("Mac")
        let sandbox = try makeSandbox(root: root)

        let fake = FakeEngine()
        fake.welcome = FakeEngine.makeWelcome(authenticated: false)
        let responder = CPaceResponderDouble(pin: pin, serverCertificate: presented,
                                             clientCertificate: phone.certificateDER, behaviour: .lowOrderShare)
        fake.rpcResponder = responder.responder(engineCertificate: presented, engine: fake.welcome.engine)
        let flow = makeFlow(sandbox, identity: phone, engines: ["mac.test": (fake, presented)])

        await flow.connect(host: "mac.test", port: 9)
        await flow.pair(pin: pin)
        XCTAssertEqual(flow.phase, .failed(.verificationFailed))
        XCTAssertEqual(pairingCalls(fake), [exchange], "no pin_confirm after an unusable share")
        assertNothingSaved(sandbox)
    }

    // MARK: Edge cases: cancelling or switching Macs mid-exchange

    /// Cancelled while `pin_exchange` waits for its answer, and again (another attempt) while
    /// `pin_confirm` does: nothing saved, the pairing task ends, a late answer goes nowhere,
    /// and the next attempt starts a fresh exchange.
    @MainActor
    func test_cancelMidExchange_savesNothingAndDoesNotHang() async throws {
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        let presented = try certificate("Mac")
        let sandbox = try makeSandbox(root: root)

        for held in [exchange, confirm] {
            let fake = FakeEngine()
            fake.welcome = FakeEngine.makeWelcome(authenticated: false)
            let responder = CPaceResponderDouble(pin: pin, serverCertificate: presented,
                                                 clientCertificate: phone.certificateDER)
            let late = HeldAnswer(method: held, responder.responder(engineCertificate: presented,
                                                                    engine: fake.welcome.engine))
            fake.rpcResponder = late.responder
            let flow = makeFlow(sandbox, identity: phone, engines: ["mac.test": (fake, presented)])

            await flow.connect(host: "mac.test", port: 9)
            XCTAssertEqual(flow.phase, .awaitingPin)
            let pairing = Task { await flow.pair(pin: pin) }
            try await waitUntil("\(held) sent") { late.answer != nil }
            XCTAssertEqual(flow.phase, .verifying)
            let transport = try XCTUnwrap(fake.current)

            flow.cancel()
            XCTAssertEqual(flow.phase, .idle)
            let settled = await settles(pairing)
            XCTAssertTrue(settled, "the pairing task ends after cancel (\(held))")
            if let answer = late.answer { transport.deliver(Frame(answer)) }
            try await Task.sleep(for: .milliseconds(100))
            XCTAssertEqual(flow.phase, .idle, "a late \(held) answer goes nowhere")
            XCTAssertNil(flow.pinError)
            XCTAssertNil(flow.pairedMac)
            assertNothingSaved(sandbox)
            if held == exchange {
                XCTAssertEqual(pairingCalls(fake), [exchange], "no Ta once cancelled")
            }

            // A new attempt on a new connection: a fresh exchange (another sid), up to Tb.
            fake.rpcResponder = { _ in nil }
            await flow.connect(host: "mac.test", port: 9)
            XCTAssertEqual(flow.phase, .awaitingPin)
            let retry = Task { await flow.pair(pin: pin) }
            try await waitUntil("a new pin_exchange") { self.exchanges(fake).count == 2 }
            let sids = exchanges(fake).map(\.sid)
            XCTAssertNotEqual(sids[0], sids[1], "the abandoned exchange is not reused")
            flow.cancel()
            let retried = await settles(retry)
            XCTAssertTrue(retried)
            assertNothingSaved(sandbox)
        }
    }

    /// Switching to another Mac while the first one's `pin_confirm` is pending: the first
    /// Mac's late `Tb` saves nothing, and the second Mac pairs with its own certificate.
    @MainActor
    func test_switchingMacsMidExchange_pairsOnlyTheNewOne() async throws {
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        let first = try certificate("First Mac")
        let second = try certificate("Second Mac")
        let sandbox = try makeSandbox(root: root)

        let fakeA = FakeEngine()
        fakeA.welcome = FakeEngine.makeWelcome(authenticated: false)
        let responderA = CPaceResponderDouble(pin: pin, serverCertificate: first, clientCertificate: phone.certificateDER)
        let lateA = HeldAnswer(method: confirm, responderA.responder(engineCertificate: first, engine: fakeA.welcome.engine))
        fakeA.rpcResponder = lateA.responder

        // The second Mac's engine already trusts nobody; its pinned reconnection is authenticated.
        let fakeB = FakeEngine()
        let pinB = "246802"
        let responderB = CPaceResponderDouble(pin: pinB, serverCertificate: second, clientCertificate: phone.certificateDER)
        fakeB.rpcResponder = responderB.responder(engineCertificate: second, engine: fakeB.welcome.engine)

        let flow = makeFlow(sandbox, identity: phone, engines: ["a.test": (fakeA, first), "b.test": (fakeB, second)])
        await flow.connect(host: "a.test", port: 9)
        XCTAssertEqual(flow.phase, .awaitingPin)
        let pairingA = Task { await flow.pair(pin: pin) }
        try await waitUntil("the first Mac's pin_confirm sent") { lateA.answer != nil }
        let transportA = try XCTUnwrap(fakeA.current)

        await flow.connect(host: "b.test", port: 9)
        XCTAssertEqual(flow.phase, .awaitingPin, "the second Mac asks for its PIN")
        let settled = await settles(pairingA)
        XCTAssertTrue(settled, "the first Mac's exchange is abandoned")
        if let answer = lateA.answer { transportA.deliver(Frame(answer)) }
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(flow.phase, .awaitingPin, "the first Mac's late Tb goes nowhere")
        assertNothingSaved(sandbox)

        await flow.pair(pin: pinB)
        XCTAssertEqual(flow.phase, .success)
        XCTAssertEqual(responderA.confirmed, 1, "the first Mac did see a good Ta")
        XCTAssertEqual(responderB.confirmed, 1)
        XCTAssertEqual(sandbox.registry.macs.count, 1)
        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        XCTAssertEqual(mac.localHost, "b.test")
        XCTAssertEqual(sandbox.pins.pinnedCertificate(for: mac.id), second)
        XCTAssertEqual(sandbox.pins.trustedDevices.count, 1)
    }

    // MARK: Edge cases: the connection cut mid-way

    /// The engine's connection breaks while `pin_exchange`, then (another attempt) while
    /// `pin_confirm`, waits for its answer: «cannot connect», nothing saved, no hang.
    @MainActor
    func test_connectionCutMidExchange_failsUnreachableWithoutHanging() async throws {
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        let presented = try certificate("Mac")
        let sandbox = try makeSandbox(root: root)

        for held in [exchange, confirm] {
            let fake = FakeEngine()
            fake.welcome = FakeEngine.makeWelcome(authenticated: false)
            let responder = CPaceResponderDouble(pin: pin, serverCertificate: presented,
                                                 clientCertificate: phone.certificateDER)
            let late = HeldAnswer(method: held, responder.responder(engineCertificate: presented,
                                                                    engine: fake.welcome.engine))
            fake.rpcResponder = late.responder
            let flow = makeFlow(sandbox, identity: phone, engines: ["mac.test": (fake, presented)])

            await flow.connect(host: "mac.test", port: 9)
            let pairing = Task { await flow.pair(pin: pin) }
            try await waitUntil("\(held) sent") { late.answer != nil }
            try XCTUnwrap(fake.current).cut()
            let settled = await settles(pairing)
            XCTAssertTrue(settled, "the flow does not hang on a cut connection (\(held))")
            XCTAssertEqual(flow.phase, .failed(.unreachable), "cut while \(held)")
            XCTAssertEqual(EnginePairingError.unreachable.message, L10n.pairingErrorUnreachable)
            assertNothingSaved(sandbox)
            flow.cancel()
        }
    }

    // MARK: The tests touch no real identity

    /// The pairing tests use only throwaway identities, loopback and free ports:
    /// no code line of theirs names the app's keychain identity, the app's port or every
    /// interface. (The literals are split so this file does not match itself.)
    func test_pairingTests_touchNoRealIdentityPortOrEveryInterface() throws {
        let tests = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        let files = ["EnginePinPairingDoubleTests.swift", "EngineCPaceVectorTests.swift", "EngineClientTests.swift",
                     "IOSClientScenarios/IOSClientScenarios.swift", "IOSClientScenarios/IOSClientPairingScenarios.swift",
                     "IOSClientScenarios/IOSClientLinkPairingScenarios.swift",
                     "IOSClientScenarios/IOSClientExistingPairingScenarios.swift"]
        let forbidden = ["com.koecode." + "identity", "87" + "65", "0.0." + "0.0", "\"[" + "::]\"", "\"" + "::\"",
                         "SecItem" + "Add", "SecItem" + "CopyMatching", "SecItem" + "Delete", "KeychainService" + "."]
        for name in files {
            let text = try String(contentsOf: tests.appendingPathComponent(name), encoding: .utf8)
            for (number, line) in text.split(separator: "\n", omittingEmptySubsequences: false).enumerated() {
                let code = line.trimmingCharacters(in: .whitespaces)
                if code.hasPrefix("//") { continue }
                for literal in forbidden where code.contains(literal) {
                    XCTFail("\(name):\(number + 1) uses \(literal): \(code)")
                }
            }
        }
    }

    // MARK: Which entry an engine gets

    /// Two engines behind one host name, on different ports, are two pairings.
    @MainActor
    func test_secondEngineOnTheSameHost_keepsTheFirst() async throws {
        let sandbox = try makeSandbox(root: root)
        let first = try await pairEngine(sandbox, id: "first", certificate: certificate("First"), port: 9)
        let second = try await pairEngine(sandbox, id: "second", certificate: certificate("Second"), port: 10)
        XCTAssertNotEqual(first?.id, second?.id)
        XCTAssertEqual(sandbox.registry.macs.map(\.engineId), ["first", "second"])
        XCTAssertEqual(sandbox.registry.macs.map(\.port), [9, 10])
        XCTAssertEqual(sandbox.pins.trustedDevices.count, 2)
    }

    /// The engine's own id tells it when it made another certificate.
    @MainActor
    func test_knownEngineWithANewCertificate_keepsItsEntry() async throws {
        let sandbox = try makeSandbox(root: root)
        let renewed = try certificate("Renewed")
        let first = try await pairEngine(sandbox, id: "first", certificate: certificate("First"), port: 9)
        let again = try await pairEngine(sandbox, id: "first", certificate: renewed, port: 10)
        XCTAssertEqual(again?.id, first?.id)
        XCTAssertEqual(sandbox.registry.macs.count, 1)
        XCTAssertEqual(first.flatMap { sandbox.pins.pinnedCertificate(for: $0.id) }, renewed)
    }

    /// The user repairs one entry: an engine nobody knows takes it (it was reinstalled), and one that
    /// has its own keeps to it.
    @MainActor
    func test_repairing_takesTheEntryUnlessTheEngineHasItsOwn() async throws {
        let sandbox = try makeSandbox(root: root)
        let other = try certificate("Other")
        let home = try await pairEngine(sandbox, id: "home", certificate: certificate("Home"), port: 9)
        let work = try await pairEngine(sandbox, id: "work", certificate: other, port: 10)
        let answered = try await pairEngine(sandbox, id: "work", certificate: other, port: 10, repairing: home)
        XCTAssertEqual(answered?.id, work?.id)
        XCTAssertEqual(sandbox.registry.macs.map(\.engineId), ["home", "work"])
        XCTAssertEqual(sandbox.pins.trustedDevices.count, 2)

        let reinstalled = try await pairEngine(sandbox, id: "home-2", certificate: certificate("Home 2"), port: 9, repairing: home)
        XCTAssertEqual(reinstalled?.id, home?.id)
        XCTAssertEqual(sandbox.registry.macs.map(\.engineId), ["home-2", "work"])
        XCTAssertEqual(sandbox.pins.trustedDevices.count, 2)
    }

    /// The entry cannot be saved: the pairing fails and its certificate does not stay either.
    @MainActor
    func test_entryThatCannotBeSaved_leavesNothing() async throws {
        let sandbox = try makeSandbox(root: root)
        try Data("[]".utf8).write(to: sandbox.storeURL)
        let saved = try await pairEngine(sandbox, id: "first", certificate: certificate("First"), port: 9)
        XCTAssertNil(saved)
        XCTAssertTrue(sandbox.registry.macs.isEmpty)
        XCTAssertTrue(sandbox.pins.trustedDevices.isEmpty)
    }

    /// The certificates cannot be read now: nobody is taken for a new engine, and they stay.
    @MainActor
    func test_certificatesThatCannotBeRead_saveNothing() async throws {
        let sandbox = try makeSandbox(root: root)
        let known = try certificate("First")
        let first = try await pairEngine(sandbox, id: "", certificate: known, port: 9)
        let file = sandbox.storeURL.deletingLastPathComponent().appendingPathComponent("trusted_devices.json")
        let before = try Data(contentsOf: file)
        try FileManager.default.setAttributes([.posixPermissions: 0], ofItemAtPath: file.path)
        let relaunched = PairingSandbox(registry: sandbox.registry, pins: CertificateService(isolatedTrustedDevicesAt: file),
                                        storeURL: sandbox.storeURL)
        let refused = try await pairEngine(relaunched, id: "", certificate: known, port: 9)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        XCTAssertNil(refused)
        XCTAssertEqual(try Data(contentsOf: file), before)

        let again = try await pairEngine(relaunched, id: "", certificate: known, port: 9)
        XCTAssertEqual(again?.id, first?.id)
        XCTAssertEqual(sandbox.registry.macs.count, 1)
    }

    /// Pairs by PIN with an engine of that id and certificate at «mac.test»; the entry saved, if any.
    @MainActor
    private func pairEngine(_ sandbox: PairingSandbox, id: String, certificate: Data, port: UInt16,
                            repairing: PairedMac? = nil) async throws -> PairedMac? {
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        let fake = FakeEngine()
        fake.welcome = FakeEngine.makeWelcome(authenticated: false)
        fake.welcome.engine.engineID = id
        fake.rpcResponder = CPaceResponderDouble(pin: pin, serverCertificate: certificate,
                                                 clientCertificate: phone.certificateDER)
            .responder(engineCertificate: certificate, engine: fake.welcome.engine)
        let flow = makeFlow(sandbox, identity: phone, engines: ["mac.test": (fake, certificate)])
        if let repairing {
            await flow.connect(repairing: repairing, host: "mac.test")
        } else {
            await flow.connect(host: "mac.test", port: port)
        }
        await flow.pair(pin: pin)
        return flow.pairedMac
    }

    // MARK: Helpers

    private let exchange = RPCMethods.PairingPinExchange.name
    private let confirm = RPCMethods.PairingPinConfirm.name

    private func certificate(_ name: String) throws -> Data {
        try IOSTestIdentity.make(commonName: name, in: root).certificateDER
    }
}

extension XCTestCase {
    /// The app's flow over in-memory engines, by host: each host's transports come from its
    /// `FakeEngine` and say they presented its certificate in TLS.
    @MainActor
    func makeFlow(_ sandbox: PairingSandbox, identity: IOSTestIdentity,
                  engines: [String: (FakeEngine, Data)]) -> EnginePairingFlow {
        var environment = EnginePairingFlow.Environment(
            identity: { identity.device }, deviceName: "Test iPhone", client: IOSClientScenarios.phoneInfo(),
            makeTransport: { primary, _, _ in
                guard let entry = engines[primary.host] else {
                    preconditionFailure("no engine double at \(primary.host)")
                }
                // swiftlint:disable:next force_cast
                return DoubleWithCertificate(entry.0.factory() as! EngineTransportDouble, certificate: entry.1,
                                             endpoint: primary)
            })
        environment.timing.handshakeTimeout = .seconds(2)
        environment.timing.reconnectInitialDelay = .seconds(30)
        environment.claimTimeout = .seconds(5)
        let flow = EnginePairingFlow(environment: environment, macRegistry: sandbox.registry, pins: sandbox.pins)
        addTeardownBlock { @MainActor in flow.cancel() }
        return flow
    }
}

extension EnginePinPairingDoubleTests {
    private func pairingCalls(_ engine: FakeEngine) -> [String] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame -> String? in
            if case .rpc(let rpc) = frame.message { return rpc.method }
            return nil
        }.filter { $0.hasPrefix("pairing.") }
    }

    private func exchanges(_ engine: FakeEngine) -> [PairingPinExchangeParams] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame -> PairingPinExchangeParams? in
            guard case .rpc(let rpc) = frame.message, rpc.method == exchange else { return nil }
            return try? PairingPinExchangeParams(value: .map(rpc.params ?? [:]))
        }
    }

    @MainActor
    private func assertVerificationFailedText(file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(EnginePairingError.verificationFailed.message, L10n.pairingErrorVerificationFailed,
                       file: file, line: line)
        XCTAssertNotEqual(L10n.pairingErrorVerificationFailed, L10n.incorrectPin, file: file, line: line)
    }

    @MainActor
    private func waitUntil(_ what: String, timeout: Duration = .seconds(3),
                           _ condition: () -> Bool) async throws {
        let deadline = ContinuousClock.now + timeout
        while !condition() {
            guard ContinuousClock.now < deadline else { throw IOSClientSetupError("never happened: \(what)") }
            try await Task.sleep(for: .milliseconds(10))
        }
    }

    /// Whether `task` ends within `limit`; it is cancelled when it does not.
    private func settles(_ task: Task<Void, Never>, within limit: Duration = .seconds(3)) async -> Bool {
        let done = await withTaskGroup(of: Bool.self) { group in
            group.addTask { await task.value; return true }
            group.addTask { try? await Task.sleep(for: limit); return false }
            let first = await group.next() ?? false
            if !first { task.cancel() }
            group.cancelAll()
            return first
        }
        return done
    }
}

/// Answers every rpc through `inner` except `method`, whose answer it keeps for the test to
/// deliver late (or never).
private final class HeldAnswer: @unchecked Sendable {
    private let lock = NSLock()
    private let method: String
    private let inner: @Sendable (RPC) -> RPCResult?
    private var _answer: RPCResult?

    var answer: RPCResult? { lock.withLock { _answer } }

    init(method: String, _ inner: @escaping @Sendable (RPC) -> RPCResult?) {
        self.method = method
        self.inner = inner
    }

    var responder: @Sendable (RPC) -> RPCResult? {
        { [self] rpc in
            let result = inner(rpc)
            guard rpc.method == method else { return result }
            lock.withLock { _answer = result }
            return nil
        }
    }
}
