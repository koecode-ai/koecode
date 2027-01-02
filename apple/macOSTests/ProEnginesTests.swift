// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The lock on several engines (`ProEngines`, `MacRegistry.visibleMacs`): with Pro every pairing is
/// shown and connected; without it a phone shows its earliest-paired engine and the Mac its own engine
/// only, the other pairings kept untouched. The transitions are driven by a real account against the
/// accounts service on loopback (`BillingLocal`), and the connections follow them by difference
/// (`ProEngines.connectionChanges`), as `iOSServices.syncConnections` and `MacEngines.sync` do.
@MainActor
final class ProEnginesTests: XCTestCase {
    private var billing: BillingLocal?

    override func tearDown() async throws {
        billing?.stop()
        billing = nil
    }

    private final class Clock: @unchecked Sendable {
        var offset: TimeInterval = 0
        func now() -> Date { Date().addingTimeInterval(offset) }
    }

    /// A registry in a folder and defaults suite of its own, with `home` as the device it plays.
    private func makeRegistry(home: ProEngines.Home, state: ProState = .signedOut) throws -> (MacRegistry, CertificateService) {
        let (storage, pins) = try isolatedStorage()
        return (MacRegistry(certificateService: pins, pushRegistrar: nil, proState: state, storage: storage, home: home), pins)
    }

    private func isolatedStorage() throws -> (MacRegistryStorage, CertificateService) {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("pro-engines-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let suiteName = "ai.koecode.macos.testhost.pro-engines-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        addTeardownBlock {
            defaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: dir)
        }
        let pins = CertificateService(isolatedTrustedDevicesAt: dir.appendingPathComponent("trusted_devices.json"))
        return (.isolated(storeURL: dir.appendingPathComponent("paired_macs.json"), defaults: defaults), pins)
    }

    private static func engine(_ name: String, addedAt: Date, connectedAt: Date? = nil) -> PairedMac {
        PairedMac(id: UUID(), name: name, localHost: "\(name.lowercased()).local", remoteHost: nil, port: 40001,
                  deviceId: UUID(), addedAt: addedAt, lastConnectedAt: connectedAt, engineId: name)
    }

    /// A, B and C paired in that order, C the one in front (selected and connected last).
    private func pairThree(in registry: MacRegistry) -> (a: PairedMac, b: PairedMac, c: PairedMac) {
        let start = Date(timeIntervalSince1970: 1_800_000_000)
        let a = Self.engine("A", addedAt: start, connectedAt: start.addingTimeInterval(10))
        let b = Self.engine("B", addedAt: start.addingTimeInterval(60), connectedAt: start.addingTimeInterval(70))
        let c = Self.engine("C", addedAt: start.addingTimeInterval(120), connectedAt: start.addingTimeInterval(9_000))
        registry.add(a)
        registry.add(b)
        registry.add(c)
        registry.activeMacId = c.id
        return (a, b, c)
    }

    func testReplacingPhonePairingFrom21WhenSaved() async throws {
        for (state, expected) in [(ProState.noPro, EnginePairingFlow.Phase.success), (.pro, .success),
                                  (.noPro, .failed(.reconnectFailed)), (.noPro, .awaitingPin)] {
            let (storage, pins) = try isolatedStorage()
            let old = UUID()
            let json = """
            [{"id":"\(old)","name":"Old","localHost":"old.local","port":40001,
              "deviceId":"\(UUID())","addedAt":700000000}]
            """
            try Data(json.utf8).write(to: storage.storeURL)
            let dir = storage.storeURL.deletingLastPathComponent()
            let cert = try IOSTestIdentity.make(commonName: "Old", in: dir).certificateDER
            try pins.addTrustedDevice(id: old, name: "Old", certificateDER: cert)
            let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: state,
                                       storage: storage, home: .firstPaired)
            registry.activeMacId = old
            let sandbox = PairingSandbox(registry: registry, pins: pins, storeURL: storage.storeURL)
            let phone = try IOSTestIdentity.make(commonName: "Phone", in: dir)
            let pin = try IOSTestIdentity.make(commonName: "New", in: dir).certificateDER
            let fake = FakeEngine()
            fake.welcome = FakeEngine.makeWelcome(authenticated: false)
            fake.rpcResponder = CPaceResponderDouble(pin: "123456", serverCertificate: pin,
                                                     clientCertificate: phone.certificateDER)
                .responder(engineCertificate: pin, engine: fake.welcome.engine)
            let flow = makeFlow(sandbox, identity: phone, engines: ["mac.test": (fake, pin)])
            await flow.connect(host: "mac.test", port: 9)
            XCTAssertEqual(flow.phase, .awaitingPin)
            fake.welcome.authenticated = true
            if expected == .failed(.reconnectFailed) {
                fake.openError = .connectionFailed(posixCode: ECONNREFUSED, description: "refused")
            }
            await flow.pair(pin: expected == .awaitingPin ? "654321" : "123456")
            XCTAssertEqual(flow.phase, expected)
            let saved = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: state,
                                    storage: storage, home: .firstPaired)
            if expected == .awaitingPin {
                XCTAssertEqual(flow.pinError, .wrongPin)
                XCTAssertEqual(saved.macs.map(\.id), [old])
                XCTAssertEqual(pins.pinnedCertificate(for: old), cert)
                continue
            }
            let new = try XCTUnwrap(flow.pairedMac)
            XCTAssertEqual(registry.visibleMacs.map(\.id), [new.id])
            XCTAssertEqual(saved.macs.map(\.id), [new.id])
            XCTAssertEqual(saved.visibleMacs.map(\.id), [new.id])
            XCTAssertEqual(saved.activeMacId, new.id)
            XCTAssertNil(pins.pinnedCertificate(for: old))
            XCTAssertEqual(pins.pinnedCertificate(for: new.id), pin)
            XCTAssertEqual(saved.allowsPairing(repairing: nil), state == .pro)
        }
    }

    // MARK: The rule

    func testWithProEveryPairingIsShown() {
        let now = Date()
        let pairings = ["A", "B", "C"].enumerated().map { Self.engine($1, addedAt: now.addingTimeInterval(Double($0))) }
        XCTAssertEqual(ProEngines.visibleEngines(pairings, state: .pro, home: .firstPaired), pairings)
        XCTAssertEqual(ProEngines.visibleEngines(pairings, state: .pro, home: .ownEngine), pairings)
    }

    func testWithoutProAPhoneShowsItsEarliestPairedAndTheMacNone() {
        let now = Date()
        let c = Self.engine("C", addedAt: now.addingTimeInterval(20), connectedAt: now.addingTimeInterval(100))
        let a = Self.engine("A", addedAt: now)
        let b = Self.engine("B", addedAt: now.addingTimeInterval(10))
        // Stored out of pairing order: the date decides, not the place in the list nor the last connection.
        let pairings = [c, b, a]
        for state in [ProState.signedOut, .noPro, .unreachable, .clockWrong] {
            XCTAssertEqual(ProEngines.visibleEngines(pairings, state: state, home: .firstPaired), [a], "\(state)")
            XCTAssertEqual(ProEngines.visibleEngines(pairings, state: state, home: .ownEngine), [], "\(state)")
        }
        XCTAssertEqual(ProEngines.visibleEngines([], state: .noPro, home: .firstPaired), [])
    }

    func testTiesBreakByTheStoredOrder() {
        let same = Date()
        let first = Self.engine("First", addedAt: same)
        let second = Self.engine("Second", addedAt: same)
        XCTAssertEqual(ProEngines.visibleEngines([first, second], state: .noPro, home: .firstPaired), [first])
        XCTAssertEqual(ProEngines.visibleEngines([second, first], state: .noPro, home: .firstPaired), [second])
    }

    func testPairingIsAllowedOnlyForTheFirstOrTheShownEngine() {
        let a = Self.engine("A", addedAt: Date())
        let b = Self.engine("B", addedAt: Date().addingTimeInterval(1))
        // A phone's first engine.
        XCTAssertTrue(ProEngines.allowsPairing([], state: .signedOut, repairing: nil, home: .firstPaired))
        XCTAssertFalse(ProEngines.allowsPairing([a], state: .signedOut, repairing: nil, home: .firstPaired))
        XCTAssertTrue(ProEngines.allowsPairing([a, b], state: .noPro, repairing: a.id, home: .firstPaired),
                      "the shown engine paired again")
        XCTAssertFalse(ProEngines.allowsPairing([a, b], state: .noPro, repairing: b.id, home: .firstPaired),
                       "a kept engine out of view is not paired again")
        // The Mac always shows its own engine.
        XCTAssertFalse(ProEngines.allowsPairing([], state: .signedOut, repairing: nil, home: .ownEngine))
        XCTAssertTrue(ProEngines.allowsPairing([a, b], state: .pro, repairing: nil, home: .ownEngine))
        XCTAssertTrue(ProEngines.allowsPairing([a, b], state: .pro, repairing: nil, home: .firstPaired))
    }

    func testTheSyncOnlyClosesWhatLeavesAndOpensWhatEnters() {
        let (a, b, c) = (UUID(), UUID(), UUID())
        let down = ProEngines.connectionChanges(connected: [a, b, c], visible: [a])
        XCTAssertEqual(Set(down.close), [b, c])
        XCTAssertEqual(down.open, [])
        let up = ProEngines.connectionChanges(connected: [a], visible: [a, b, c], first: c)
        XCTAssertEqual(up.close, [])
        XCTAssertEqual(up.open, [c, b], "the active engine opens first, then the stored order")
        let same = ProEngines.connectionChanges(connected: [a], visible: [a])
        XCTAssertTrue(same.close.isEmpty && same.open.isEmpty, "nothing reconnects")
    }

    // MARK: A phone, through the account's transitions

    /// The connections a sync leaves: what it opens added, what it closes removed. Fails if it closes
    /// `kept`, the engine that must stay connected through every transition.
    /// A removal (`unpaired`) closes the removed engine, which may be the only one connected.
    private func sync(_ connected: inout Set<UUID>, _ registry: MacRegistry, keeping kept: UUID?,
                      _ step: String, unpaired: Bool = false, file: StaticString = #filePath, line: UInt = #line) {
        let changes = ProEngines.connectionChanges(connected: connected, visible: registry.visibleMacs.map(\.id),
                                                   first: registry.activeMac?.id)
        if let kept {
            XCTAssertFalse(changes.close.contains(kept), "\(step): the kept engine is never closed", file: file, line: line)
        }
        XCTAssertFalse(!unpaired && !connected.isEmpty && changes.close.count == connected.count && !registry.visibleMacs.isEmpty,
                       "\(step): no transition drops every connection", file: file, line: line)
        connected.subtract(changes.close)
        connected.formUnion(changes.open)
    }

    func testAPhoneKeepsItsFirstPairedEngineThroughEveryTransition() async throws {
        let billing = try BillingLocal()
        self.billing = billing
        let email = "phone@example.com"
        let accountID = try await billing.checkout(email: email)
        let clock = Clock()
        let account = ProAccount(config: try billing.config, store: MemoryItems(), platform: "ios",
                                 label: "Test iPhone", clock: { clock.now() })
        let (registry, _) = try makeRegistry(home: .firstPaired)
        registry.follow(account)
        let (a, b, c) = pairThree(in: registry)

        // Signed out: A, not C in front.
        var connected = Set<UUID>()
        sync(&connected, registry, keeping: nil, "signed out")
        XCTAssertEqual(registry.visibleMacs.map(\.id), [a.id])
        XCTAssertEqual(registry.activeMac?.id, a.id, "the fallback never picks another engine")
        XCTAssertEqual(connected, [a.id])
        XCTAssertEqual(registry.macs.count, 3, "the other pairings are kept")
        XCTAssertFalse(registry.allowsPairing(repairing: nil), "a fourth is refused")

        // Pro: every engine, C in front again, no new pairing.
        await account.startSignIn(email: email)
        await account.finishSignIn(code: try await billing.code(for: email))
        XCTAssertEqual(account.state, .pro)
        sync(&connected, registry, keeping: a.id, "Pro")
        XCTAssertEqual(registry.visibleMacs.map(\.id), [a.id, b.id, c.id])
        XCTAssertEqual(registry.activeMac?.id, c.id)
        XCTAssertEqual(connected, [a.id, b.id, c.id])
        XCTAssertTrue(registry.allowsPairing(repairing: nil))
        XCTAssertFalse(registry.hiddenEnginesNotice)

        // The subscription ends: A stays, the others leave the view and stay paired; one notice.
        try await billing.setSubscription(accountID, status: "canceled")
        await account.refresh()
        XCTAssertEqual(account.state, .noPro)
        sync(&connected, registry, keeping: a.id, "subscription ended")
        XCTAssertEqual(connected, [a.id])
        XCTAssertEqual(registry.visibleMacs.map(\.id), [a.id])
        XCTAssertEqual(registry.macs.count, 3)
        XCTAssertEqual(registry.activeMacId, c.id, "the selection is kept for when Pro comes back")
        XCTAssertTrue(registry.hiddenEnginesNotice)
        registry.acknowledgeHiddenEngines()
        await account.refresh()
        XCTAssertFalse(registry.hiddenEnginesNotice, "once")

        // Pro back.
        try await billing.setSubscription(accountID, status: "active")
        await account.refresh()
        XCTAssertEqual(account.state, .pro)
        sync(&connected, registry, keeping: a.id, "Pro back")
        XCTAssertEqual(connected, [a.id, b.id, c.id])

        // The service unreachable past the proof's expiry.
        let expiry = try XCTUnwrap(account.proofExpiresAt)
        billing.stop()
        clock.offset = expiry.timeIntervalSinceNow + TimeInterval(ProProof.skew) + 1
        await account.refresh()
        XCTAssertEqual(account.state, .unreachable)
        sync(&connected, registry, keeping: a.id, "unreachable")
        XCTAssertEqual(connected, [a.id])
        XCTAssertEqual(registry.macs.count, 3)

        // Signing out: B and C leave the view again, and the notice says so.
        await account.signOut()
        XCTAssertEqual(account.state, .signedOut)
        sync(&connected, registry, keeping: a.id, "signed out again")
        XCTAssertEqual(connected, [a.id])
        XCTAssertEqual(registry.hiddenMacs.map(\.id), [b.id, c.id])
        XCTAssertTrue(registry.hiddenEnginesNotice, "the service down said nothing; signing out hides them")
        XCTAssertEqual(registry.macs.count, 3, "no transition unpairs an engine")
    }

    /// The first-paired engine offline (never connected) while B connected recently: A is the one shown,
    /// offline, and B does not take its place.
    func testTheFirstPairedEngineOfflineIsStillTheOneShown() throws {
        let (registry, _) = try makeRegistry(home: .firstPaired)
        let start = Date()
        let a = Self.engine("A", addedAt: start)
        let b = Self.engine("B", addedAt: start.addingTimeInterval(1), connectedAt: start.addingTimeInterval(100))
        registry.add(a)
        registry.add(b)
        registry.activeMacId = nil
        XCTAssertEqual(registry.visibleMacs.map(\.id), [a.id])
        XCTAssertEqual(registry.activeMac?.id, a.id)
        XCTAssertTrue(registry.isPaired)
    }

    func testRemovingTheShownEngineBringsUpTheNextKeptOne() async throws {
        let (registry, _) = try makeRegistry(home: .firstPaired)
        let (a, b, c) = pairThree(in: registry)
        XCTAssertEqual(registry.visibleMacs.map(\.id), [a.id])
        var connected: Set<UUID> = [a.id]
        await registry.remove(id: a.id)
        sync(&connected, registry, keeping: nil, "A removed", unpaired: true)
        XCTAssertEqual(registry.visibleMacs.map(\.id), [b.id])
        XCTAssertEqual(registry.activeMac?.id, b.id)
        XCTAssertEqual(connected, [b.id])
        XCTAssertEqual(registry.macs.map(\.id), [b.id, c.id])
        XCTAssertTrue(registry.allowsPairing(repairing: b.id), "the shown engine can be paired again")
        XCTAssertFalse(registry.allowsPairing(repairing: c.id))
    }

    /// A phone's connection settings list every pairing: the earliest-paired as its connection says, the
    /// others «Needs Pro» (`EngineLiveState(_:engine:in:)`, the one mapping the Mac's list reads too);
    /// with Pro every one is its connection's again.
    func testAPhoneListsItsHiddenEnginesAsNeedingPro() throws {
        let (registry, _) = try makeRegistry(home: .firstPaired)
        let (a, b, c) = pairThree(in: registry)
        registry.setProState(.signedOut)
        XCTAssertEqual(registry.hiddenMacs.map(\.id), [b.id, c.id])
        XCTAssertEqual(EngineLiveState(nil, engine: a.id, in: registry), .offline(nil))
        XCTAssertEqual(EngineLiveState(nil, engine: b.id, in: registry), .needsPro)
        XCTAssertEqual(EngineLiveState(nil, engine: c.id, in: registry).text, L10n.enginesStateNeedsPro)

        registry.setProState(.pro)
        XCTAssertEqual(registry.hiddenMacs, [])
        XCTAssertEqual(EngineLiveState(nil, engine: b.id, in: registry), .offline(nil))
    }

    // MARK: The Mac

    func testTheMacShowsItsOwnEngineOnlyWithoutPro() async throws {
        let (registry, _) = try makeRegistry(home: .ownEngine)
        registry.setProState(.pro)
        let (a, b, c) = pairThree(in: registry)
        var connected = Set<UUID>()
        sync(&connected, registry, keeping: nil, "Pro")
        XCTAssertEqual(connected, [a.id, b.id, c.id])

        registry.setProState(.noPro)
        sync(&connected, registry, keeping: nil, "Pro ended")
        XCTAssertEqual(registry.visibleMacs, [], "no remote engine: the own engine is shown apart")
        XCTAssertEqual(connected, [], "the remote connections close; the own engine is not among them")
        XCTAssertEqual(registry.macs.count, 3)
        XCTAssertTrue(registry.hiddenEnginesNotice)
        XCTAssertFalse(registry.allowsPairing(repairing: nil))
        XCTAssertFalse(registry.allowsPairing(repairing: a.id))

        registry.setProState(.pro)
        sync(&connected, registry, keeping: nil, "Pro back")
        XCTAssertEqual(connected, [a.id, b.id, c.id])
        XCTAssertFalse(registry.hiddenEnginesNotice)
    }

    /// The notice whenever an engine is hidden that it has not told of, whatever hid it; never for the
    /// service unreachable or a wrong clock, which say nothing about the subscription.
    func testTheNoticeTellsOfEveryHiddenEngineOnce() {
        let a = UUID(), b = UUID()
        let states: [ProState] = [.signedOut, .pro, .noPro, .unreachable, .clockWrong]
        let sets: [Set<UUID>] = [[], [a], [a, b]]
        for state in states {
            for told in sets {
                for hidden in sets {
                    let decided = ProEngines.hiddenNotice(told: told, hidden: hidden, state: state)
                    let step = "\(state.rawValue), told \(told.count), hidden \(hidden.count)"
                    switch state {
                    case .unreachable, .clockWrong:
                        XCTAssertFalse(decided.notice, step)
                        XCTAssertEqual(decided.told, told, step)
                    case .pro, .noPro, .signedOut:
                        XCTAssertEqual(decided.notice, !hidden.isSubset(of: told), step)
                        XCTAssertEqual(decided.told, decided.notice ? hidden : told.intersection(hidden), step)
                    }
                }
            }
        }
    }

    /// Through the registry, which keeps the engines told of across launches: the service down or a wrong
    /// clock after Pro says nothing, the end of Pro after them does, and so does signing out.
    func testTheNoticeFollowsTheServicesAnswerOnly() throws {
        let (registry, _) = try makeRegistry(home: .firstPaired)
        registry.setProState(.unreachable)
        _ = pairThree(in: registry)
        registry.setProState(.pro)
        XCTAssertFalse(registry.hiddenEnginesNotice, "with Pro no engine is hidden")

        registry.setProState(.unreachable)
        XCTAssertFalse(registry.hiddenEnginesNotice, "the service down hides the engines, with no notice")
        registry.setProState(.clockWrong)
        XCTAssertFalse(registry.hiddenEnginesNotice)
        registry.setProState(.noPro)
        XCTAssertTrue(registry.hiddenEnginesNotice, "the service's answer, after the outage, hides them")
        registry.acknowledgeHiddenEngines()

        registry.setProState(.pro)
        registry.setProState(.signedOut)
        XCTAssertTrue(registry.hiddenEnginesNotice, "signing out hides them too")
        registry.acknowledgeHiddenEngines()
        registry.setProState(.noPro)
        XCTAssertFalse(registry.hiddenEnginesNotice, "the same engines, already told of")
    }

    /// Engines paired before the lock, on a Mac that never had Pro: at the first launch with the lock they
    /// leave the view, listed as hidden and told of once; a relaunch does not tell again.
    func testEnginesPairedBeforeTheLockAreToldOfOnce() throws {
        let (storage, pins) = try isolatedStorage()
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, storage: storage, home: .ownEngine)
        let (a, b, c) = pairThree(in: registry)

        // The launch: the account, signed out, gives its state.
        registry.setProState(.signedOut)
        XCTAssertEqual(registry.visibleMacs, [])
        XCTAssertEqual(registry.hiddenMacs.map(\.id), [a.id, b.id, c.id], "kept and listed, never gone")
        XCTAssertTrue(registry.hiddenEnginesNotice)

        // Not acknowledged: the notice is still there after a relaunch.
        let relaunched = MacRegistry(certificateService: pins, pushRegistrar: nil, storage: storage, home: .ownEngine)
        XCTAssertTrue(relaunched.hiddenEnginesNotice)
        relaunched.setProState(.signedOut)
        relaunched.acknowledgeHiddenEngines()

        let again = MacRegistry(certificateService: pins, pushRegistrar: nil, storage: storage, home: .ownEngine)
        again.setProState(.signedOut)
        XCTAssertFalse(again.hiddenEnginesNotice, "once")
        XCTAssertEqual(again.hiddenMacs.count, 3)
    }

    /// The flow refuses a pairing the lock does not allow before anything is dialled, and lets the
    /// shown engine be paired again.
    func testAFourthPairingIsRefusedBeforeItBegins() throws {
        let (registry, pins) = try makeRegistry(home: .firstPaired)
        let (a, _, _) = pairThree(in: registry)
        final class Dials: @unchecked Sendable { var count = 0 }
        let dialled = Dials()
        let client = ClientInfo(kind: .ios, isTablet: false, deviceName: "Test iPhone", appVersion: "test",
                                osVersion: "iOS test", deviceModel: "iPhone")
        let environment = EnginePairingFlow.Environment(
            identity: { throw CancellationError() }, deviceName: client.deviceName, client: client,
            makeTransport: { endpoint, identity, trust in
                dialled.count += 1
                return EnginePairingFlow.tcpTransport(endpoint, identity, trust)
            })
        let flow = EnginePairingFlow(environment: environment, macRegistry: registry, pins: pins)
        addTeardownBlock { @MainActor in flow.cancel() }

        XCTAssertTrue(flow.showsEngineLimit())
        XCTAssertFalse(flow.showsEngineLimit(repairing: a.id))
        flow.start(host: "d.local")
        XCTAssertEqual(flow.phase, .failed(.severalEnginesArePro))
        flow.start(linkText: "koecode://pair?x=1")
        XCTAssertEqual(flow.phase, .failed(.severalEnginesArePro), "a link is refused the same way")
        XCTAssertEqual(registry.macs.count, 3)

        flow.start(repairing: a, host: a.localHost)
        XCTAssertNotEqual(flow.phase, .failed(.severalEnginesArePro), "the shown engine is paired again")
        flow.cancel()
        XCTAssertEqual(dialled.count, 0)
    }
}
