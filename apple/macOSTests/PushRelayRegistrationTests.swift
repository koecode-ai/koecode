// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// When the iPhone's and iPad's push registrar asks the push relay in account mode,
/// with a relay that records each request so the registrar's own decisions can be read: with Pro a permit
/// per shown engine, each engine its own in `relay_permit`; without Pro nothing asked and no permit. The
/// relay is asked again on a new token and a new set of shown engines, with a renewed proof only once the
/// permits are past half their life, never again for a request it refused, and not before the delay a
/// busy relay gave. What the relay itself does with the request is `PushRelayAccountTests`, against the
/// real relay.
final class PushRelayRegistrationTests: XCTestCase {

    /// A relay that records every request and answers a permit per engine, valid for `lifetime`, or fails.
    final class FakeRelay: @unchecked Sendable {
        private let lock = NSLock()
        private var _asks: [PushRegistrar.RelayAsk] = []
        var failure: PushRelayError?
        var lifetime: TimeInterval = 72 * 3600
        var asks: [PushRegistrar.RelayAsk] { lock.withLock { _asks } }

        static func permit(_ engine: String, _ ask: PushRegistrar.RelayAsk) -> String {
            #"{"engine":"\#(engine)","token":"\#(ask.token)","proof":"\#(ask.proof)"}"#
        }

        func register(_ ask: PushRegistrar.RelayAsk, now: Date) throws -> [String: ProServiceClient.RelayPermit] {
            let (failure, lifetime) = lock.withLock { () -> (PushRelayError?, TimeInterval) in
                _asks.append(ask)
                return (self.failure, self.lifetime)
            }
            if let failure { throw failure }
            let expiresAt = Int64(now.addingTimeInterval(lifetime).timeIntervalSince1970)
            return Dictionary(uniqueKeysWithValues: ask.engines.map {
                ($0, ProServiceClient.RelayPermit(permit: Self.permit($0, ask), expiresAt: expiresAt))
            })
        }
    }

    /// The registrar's clock, which the test moves.
    final class Clock: @unchecked Sendable {
        private let lock = NSLock()
        private var _now = Date()
        var now: Date { lock.withLock { _now } }
        func advance(_ seconds: TimeInterval) { lock.withLock { _now = _now.addingTimeInterval(seconds) } }
    }

    private typealias Host = PushRegistrarTests.Host

    private let keys = InMemoryPushKeyStore()
    private let relay = FakeRelay()
    private let token = Data([0xab, 0x01, 0xff])
    private let idA = UUID(), idB = UUID(), idC = UUID()
    private let fpA = String(repeating: "a", count: 64)
    private let fpB = String(repeating: "b", count: 64)
    private let fpC = String(repeating: "c", count: 64)
    private let relayConfig = PushRelayConfig.local(baseURL: URL(string: "http://relay.test")!, audience: "relay.test")!

    private let clock = Clock()

    private lazy var registrar: PushRegistrar = {
        let relay = relay, clock = clock
        return PushRegistrar(keys: keys, environment: .development,
                             settings: { PushRegistrar.Settings(allowed: true) },
                             relay: relayConfig, relayRegister: { try relay.register($0, now: clock.now) },
                             now: { clock.now })
    }()

    private func connect(_ host: Host, id: UUID, engine: String) async {
        await registrar.connected(host, hostID: id, engineID: engine, engineName: engine, offersRelay: true)
        await registrar.settle()
    }

    private func account(_ proof: String?, _ engines: [UUID: String]) async {
        await registrar.account(PushRegistrar.Account(proof: proof, engines: engines))
        await registrar.settle()
    }

    func testWithProItRegistersWithTheRelayAndHandsEachEngineItsPermit() async throws {
        let hostA = Host(), hostB = Host()
        await account("proof-1", [idA: fpA, idB: fpB])
        await registrar.tokenArrived(token)
        await connect(hostA, id: idA, engine: "engine-a")
        await connect(hostB, id: idB, engine: "engine-b")

        XCTAssertEqual(relay.asks.count, 1, "one request for every shown engine")
        let ask = try XCTUnwrap(relay.asks.first)
        XCTAssertEqual(ask.proof, "proof-1")
        XCTAssertEqual(ask.engines, [fpA, fpB])
        XCTAssertEqual(ask.token, "ab01ff")
        XCTAssertEqual(ask.environment, "sandbox", "the relay's name for the development environment")
        XCTAssertEqual(ask.relay, relayConfig)
        XCTAssertEqual(hostA.registers.last?.relayPermit, FakeRelay.permit(fpA, ask))
        XCTAssertEqual(hostB.registers.last?.relayPermit, FakeRelay.permit(fpB, ask))
        XCTAssertEqual(hostA.registers.last?.token, "ab01ff")
    }

    func testWithoutProNoRelayCallAndNoPermit() async throws {
        let host = Host()
        await account(nil, [idA: fpA])
        await registrar.tokenArrived(token)
        await connect(host, id: idA, engine: "engine-a")

        XCTAssertTrue(relay.asks.isEmpty)
        let params = try XCTUnwrap(host.registers.last)
        XCTAssertNil(params.relayPermit)
        XCTAssertEqual(params.token, "ab01ff", "registered with the engine as before")
    }

    func testANewTokenAsksAgainAndRegistersTheNewPermits() async throws {
        let host = Host()
        await account("proof-1", [idA: fpA])
        await registrar.tokenArrived(token)
        await connect(host, id: idA, engine: "engine-a")
        XCTAssertEqual(relay.asks.count, 1)

        await registrar.tokenArrived(Data([0x01, 0x02]))
        await registrar.settle()
        XCTAssertEqual(relay.asks.count, 2)
        XCTAssertEqual(relay.asks.last?.token, "0102")
        XCTAssertEqual(host.registers.count, 2)
        XCTAssertEqual(host.registers.last?.relayPermit, FakeRelay.permit(fpA, try XCTUnwrap(relay.asks.last)))
    }

    func testAChangeOfTheShownEnginesAsksAgain() async throws {
        let hostA = Host(), hostC = Host()
        await account("proof-1", [idA: fpA])
        await registrar.tokenArrived(token)
        await connect(hostA, id: idA, engine: "engine-a")
        XCTAssertEqual(relay.asks.map(\.engines), [[fpA]])

        // Another engine is shown (Pro shows every pairing): one request for both.
        await account("proof-1", [idA: fpA, idC: fpC])
        await connect(hostC, id: idC, engine: "engine-c")
        XCTAssertEqual(relay.asks.map(\.engines), [[fpA], [fpA, fpC]])
        let ask = try XCTUnwrap(relay.asks.last)
        XCTAssertEqual(hostA.registers.last?.relayPermit, FakeRelay.permit(fpA, ask))
        XCTAssertEqual(hostC.registers.last?.relayPermit, FakeRelay.permit(fpC, ask))

        // The same account again asks nothing and registers nothing again.
        let registers = hostA.registers.count
        await account("proof-1", [idA: fpA, idC: fpC])
        await registrar.settingsChanged()
        await registrar.settle()
        XCTAssertEqual(relay.asks.count, 2)
        XCTAssertEqual(hostA.registers.count, registers)
    }

    /// Every account answer renews the proof. While the permits in hand have more than half their life
    /// left, a renewed proof asks the relay nothing and registers no engine again; past that, it asks.
    /// The same proof never asks again, however old the permits: it would get the same ones.
    func testARenewedProofAsksAgainOnlyPastHalfThePermitsLife() async throws {
        let host = Host()
        await account("proof-1", [idA: fpA])
        await registrar.tokenArrived(token)
        await connect(host, id: idA, engine: "engine-a")
        XCTAssertEqual(host.registers.count, 1)

        clock.advance(12 * 3600)
        await account("proof-2", [idA: fpA])
        XCTAssertEqual(relay.asks.map(\.proof), ["proof-1"], "the permits are still young")
        XCTAssertEqual(host.registers.count, 1, "the engine is not registered again")

        clock.advance(25 * 3600)
        await account("proof-3", [idA: fpA])
        XCTAssertEqual(relay.asks.map(\.proof), ["proof-1", "proof-3"])
        XCTAssertEqual(host.registers.count, 2)
        XCTAssertEqual(host.registers.last?.relayPermit, FakeRelay.permit(fpA, try XCTUnwrap(relay.asks.last)))

        clock.advance(37 * 3600)
        await account("proof-3", [idA: fpA])
        await connect(host, id: idA, engine: "engine-a")
        XCTAssertEqual(relay.asks.map(\.proof), ["proof-1", "proof-3"], "the same proof is not asked again")
    }

    func testWhenProEndsTheEngineIsRegisteredWithoutAPermit() async throws {
        let host = Host()
        await account("proof-1", [idA: fpA])
        await registrar.tokenArrived(token)
        await connect(host, id: idA, engine: "engine-a")
        XCTAssertNotNil(host.registers.last?.relayPermit)

        await account(nil, [idA: fpA])
        XCTAssertEqual(relay.asks.count, 1, "no relay call without Pro")
        XCTAssertEqual(host.registers.count, 2)
        XCTAssertNil(host.registers.last?.relayPermit, "the registration replaces the engine's permit")
    }

    func testARefusalIsNotAskedAgain() async throws {
        let host = Host()
        relay.failure = .refused("not_entitled")
        await account("proof-1", [idA: fpA])
        await registrar.tokenArrived(token)
        await connect(host, id: idA, engine: "engine-a")
        XCTAssertEqual(relay.asks.count, 1)
        XCTAssertNil(host.registers.last?.relayPermit, "registered with the engine without a permit")

        // A reconnection and a settings check send the same request: not asked again.
        await connect(host, id: idA, engine: "engine-a")
        await registrar.settingsChanged()
        await registrar.settle()
        XCTAssertEqual(relay.asks.count, 1)

        // A new proof is a new request.
        relay.failure = nil
        await account("proof-2", [idA: fpA])
        XCTAssertEqual(relay.asks.count, 2)
        XCTAssertNotNil(host.registers.last?.relayPermit)
    }

    func testAnUnreachableRelayIsAskedAgainOnTheNextConnection() async throws {
        let host = Host()
        relay.failure = .transient(retryAfter: nil)
        await account("proof-1", [idA: fpA])
        await registrar.tokenArrived(token)
        await connect(host, id: idA, engine: "engine-a")
        XCTAssertNil(host.registers.last?.relayPermit)

        relay.failure = nil
        await connect(host, id: idA, engine: "engine-a")
        XCTAssertEqual(relay.asks.count, 2)
        XCTAssertEqual(host.registers.last?.relayPermit, FakeRelay.permit(fpA, try XCTUnwrap(relay.asks.last)))
    }

    /// A busy relay's delay holds: the next occasions ask nothing before it ends, and the first after asks.
    func testABusyRelaysDelayIsKept() async throws {
        let host = Host()
        relay.failure = .transient(retryAfter: 600)
        await account("proof-1", [idA: fpA])
        await registrar.tokenArrived(token)
        await connect(host, id: idA, engine: "engine-a")
        XCTAssertEqual(relay.asks.count, 1)

        relay.failure = nil
        clock.advance(300)
        await connect(host, id: idA, engine: "engine-a")
        XCTAssertEqual(relay.asks.count, 1, "not before the relay's delay")
        XCTAssertNil(host.registers.last?.relayPermit)

        clock.advance(301)
        await connect(host, id: idA, engine: "engine-a")
        XCTAssertEqual(relay.asks.count, 2)
        XCTAssertNotNil(host.registers.last?.relayPermit)
    }

    func testTheShownEnginesFingerprintsComeFromTheirPinnedCertificates() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("push-relay-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let engine = try IOSTestIdentity.make(commonName: "Studio", in: root)
        let expected = SHA256.hash(data: engine.privateKey.publicKey.derRepresentation)
            .map { String(format: "%02x", $0) }.joined()
        let mac = PairedMac(id: idA, name: "Studio", localHost: "studio.local", remoteHost: nil, port: 8765,
                            deviceId: UUID(), addedAt: Date(), lastConnectedAt: nil)
        let other = PairedMac(id: idB, name: "Other", localHost: "other.local", remoteHost: nil, port: 8765,
                              deviceId: UUID(), addedAt: Date(), lastConnectedAt: nil)
        let account = ProEngines.pushAccount(proof: "p", shown: [mac, other],
                                             certificates: [idA: engine.certificateDER])
        XCTAssertEqual(account.engines[idA], expected, "the engine's identity fingerprint, 64 lower-case hex")
        XCTAssertNil(account.engines[idB], "no pinned certificate, no permit")
        XCTAssertEqual(account.proof, "p")
    }
}

/// Signed registration and per-engine permits against the shared app simulator.
@MainActor
final class PushRelayAccountTests: XCTestCase {
    private var billing: BillingLocal!
    private let fpA = String(repeating: "a", count: 64)
    private let fpB = String(repeating: "b", count: 64)

    override func setUp() async throws {
        billing = try BillingLocal()
    }

    override func tearDown() async throws {
        billing?.stop()
        billing = nil
    }

    private func phone() throws -> ProAccount {
        ProAccount(config: try billing.config, store: MemoryItems(), platform: "ios", label: "Test ios")
    }

    /// A phone signed in to `email`'s account, with Pro unless `pro` is false.
    private func signedIn(_ email: String, pro: Bool = true) async throws -> ProAccount {
        let accountID = try await billing.checkout(email: email)
        if !pro { try await billing.setSubscription(accountID, status: "canceled") }
        let account = try phone()
        await account.startSignIn(email: email)
        await account.finishSignIn(code: try await billing.code(for: email))
        XCTAssertNil(account.failure)
        return account
    }

    private func ask(_ proof: String, engines: [String]) throws -> PushRegistrar.RelayAsk {
        PushRegistrar.RelayAsk(relay: try billing.relayConfig, proof: proof, environment: "sandbox", token: "ab01ff",
                               engines: engines.sorted())
    }

    /// The fields of a permit's signed payload.
    private func fields(_ permit: String) throws -> [String: Any] {
        let envelope = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(permit.utf8)) as? [String: Any])
        let payload = try XCTUnwrap(Data(base64Encoded: try XCTUnwrap(envelope["payload"] as? String)))
        return try XCTUnwrap(JSONSerialization.jsonObject(with: payload) as? [String: Any])
    }

    /// With Pro, the registrar registers with the relay, and each engine gets the permit the relay bound to
    /// it and to this installation, for this destination.
    func testWithProEachEngineGetsTheRelaysPermit() async throws {
        let account = try await signedIn("ana@example.com")
        XCTAssertEqual(account.state, .pro)
        let proof = try XCTUnwrap(account.pushProof)
        let registrar = PushRegistrar(keys: InMemoryPushKeyStore(), environment: .development,
                                      settings: { PushRegistrar.Settings(allowed: true) },
                                      relay: try billing.relayConfig, relayRegister: { try await account.registerPush($0) })
        let idA = UUID(), idB = UUID()
        await registrar.account(PushRegistrar.Account(proof: proof, engines: [idA: fpA, idB: fpB]))
        await registrar.tokenArrived(Data([0xab, 0x01, 0xff]))
        let hostA = PushRegistrarTests.Host(), hostB = PushRegistrarTests.Host()
        await registrar.connected(hostA, hostID: idA, engineID: "engine-a", engineName: "A", offersRelay: true)
        await registrar.connected(hostB, hostID: idB, engineID: "engine-b", engineName: "B", offersRelay: true)
        await registrar.settle()

        let registrations = try await billing.registrations()
        XCTAssertEqual(registrations, 1, "one request for every shown engine")
        for (host, engine) in [(hostA, fpA), (hostB, fpB)] {
            let permit = try fields(try XCTUnwrap(host.registers.last?.relayPermit, engine))
            XCTAssertEqual(permit["typ"] as? String, "koecode.push-permit.v1")
            XCTAssertEqual(permit["identity"] as? String, engine, "bound to that engine")
            XCTAssertEqual(permit["installation"] as? String, account.installationID, "and to this installation")
            XCTAssertEqual(permit["token"] as? String, "ab01ff")
            XCTAssertEqual(permit["environment"] as? String, "sandbox")
        }
    }

    func testWithoutProNothingReachesTheRelay() async throws {
        let account = try await signedIn("bo@example.com", pro: false)
        XCTAssertEqual(account.state, .noPro)
        XCTAssertNil(account.pushProof)
        let registrar = PushRegistrar(keys: InMemoryPushKeyStore(), environment: .development,
                                      settings: { PushRegistrar.Settings(allowed: true) },
                                      relay: try billing.relayConfig, relayRegister: { try await account.registerPush($0) })
        let id = UUID()
        await registrar.account(PushRegistrar.Account(proof: account.pushProof, engines: [id: fpA]))
        await registrar.tokenArrived(Data([0xab]))
        let host = PushRegistrarTests.Host()
        await registrar.connected(host, hostID: id, engineID: "engine-a", engineName: "A", offersRelay: true)
        await registrar.settle()

        let registrations = try await billing.registrations()
        XCTAssertEqual(registrations, 0)
        XCTAssertNotNil(host.registers.last, "registered with the engine")
        XCTAssertNil(host.registers.last?.relayPermit, "without a permit")
    }

    /// The registrar asked with a proof the account has renewed since: the relay judges that proof by its
    /// own clock and takes it, so the renewal is never a refusal.
    func testAProofRenewedMeanwhileStillRegisters() async throws {
        let account = try await signedIn("cy@example.com")
        let first = try XCTUnwrap(account.pushProof)
        try await Task.sleep(for: .milliseconds(1100))
        await account.refresh()
        let renewed = try XCTUnwrap(account.pushProof)
        XCTAssertNotEqual(first, renewed, "each answer renews the proof")

        let permits = try await account.registerPush(try ask(first, engines: [fpA]))
        XCTAssertEqual(Set(permits.keys), [fpA])
    }

    /// More engines than the relay takes in one request go in several, and every engine gets its permit.
    func testMoreEnginesThanOneRequestTakesGoInSeveral() async throws {
        let account = try await signedIn("dee@example.com")
        let config = try billing.relayConfig
        let engines = (0...config.maxEngines).map { String(format: "%064x", $0 + 1) }
        let permits = try await account.registerPush(try ask(try XCTUnwrap(account.pushProof), engines: engines))
        XCTAssertEqual(Set(permits.keys), Set(engines))
        let registrations = try await billing.registrations()
        XCTAssertEqual(registrations, 2)
    }

    /// The relay's answers are read by its own contract: a proof that is not this installation's is a
    /// refusal, and the relay over its rate limit is transient, with its delay.
    func testTheRelaysRefusalsAreItsOwn() async throws {
        let account = try await signedIn("eve@example.com")
        let previous = try await billing.code(for: "eve@example.com")
        let other = try phone()
        await other.startSignIn(email: "eve@example.com")
        await other.finishSignIn(code: try await billing.code(for: "eve@example.com", notAgain: previous))
        let othersProof = try XCTUnwrap(other.pushProof)
        do {
            _ = try await account.registerPush(try ask(othersProof, engines: [fpA]))
            XCTFail("another installation's proof is refused")
        } catch PushRelayError.refused(let code) {
            XCTAssertEqual(code, "not_entitled")
        }

        let proof = try XCTUnwrap(account.pushProof)
        try await billing.refuseRegistrations()
        do {
            _ = try await account.registerPush(try ask(proof, engines: [fpA]))
            XCTFail("expected the relay's delay")
        } catch PushRelayError.transient(let retryAfter?) {
            XCTAssertEqual(retryAfter, 30)
        }
    }
}
