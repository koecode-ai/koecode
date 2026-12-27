// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// When the registrar registers, unregisters or stays quiet, and with what, on hosts that record
/// the calls. The real connection against an engine is `IOSClientPushScenarios`.
final class PushRegistrarTests: XCTestCase {

    final class Host: PushChannelHost, @unchecked Sendable {
        enum Call: Equatable {
            case register(DeviceRegisterPushParams)
            case unregister(PushProvider?)
        }
        private let lock = NSLock()
        private var _calls: [Call] = []
        var fails = false
        var calls: [Call] { lock.withLock { _calls } }
        var registers: [DeviceRegisterPushParams] {
            calls.compactMap { if case .register(let p) = $0 { p } else { nil } }
        }

        func registerPush(_ params: DeviceRegisterPushParams, timeout: Duration) async throws {
            lock.withLock { _calls.append(.register(params)) }
            if lock.withLock({ fails }) { throw CancellationError() }
        }

        func unregisterPush(_ params: DeviceUnregisterPushParams, timeout: Duration) async throws {
            lock.withLock { _calls.append(.unregister(params.provider)) }
        }
    }

    final class SettingsBox: @unchecked Sendable {
        private let lock = NSLock()
        private var value = PushRegistrar.Settings(allowed: true)
        var settings: PushRegistrar.Settings {
            get { lock.withLock { value } }
            set { lock.withLock { value = newValue } }
        }
    }

    final class Withdrawals: @unchecked Sendable {
        private let lock = NSLock()
        private var _all: [String] = []
        var all: [String] { lock.withLock { _all } }
        func add(_ s: String) { lock.withLock { _all.append(s) } }
    }

    private let keys = InMemoryPushKeyStore()
    private let box = SettingsBox()
    private let withdrawals = Withdrawals()
    private let token = Data([0xab, 0x01, 0xff])
    private lazy var registrar: PushRegistrar = {
        let box = box, withdrawals = withdrawals
        return PushRegistrar(keys: keys, environment: .development, settings: { box.settings },
                             withdraw: { engine, decisions in withdrawals.add("\(engine):\(decisions ? "decisions" : "all")") })
    }()

    private func connect(_ host: Host, id: UUID, engine: String = "e1", relay: Bool = true) async {
        await registrar.connected(host, hostID: id, engineID: engine, engineName: "Estudio", offersRelay: relay)
        await registrar.settle()
    }

    func testAConnectionRegistersTheWholeChannel() async throws {
        let host = Host(), id = UUID()
        await registrar.tokenArrived(token)
        await connect(host, id: id)
        let params = try XCTUnwrap(host.registers.first)
        XCTAssertEqual(host.calls.count, 1)
        XCTAssertEqual(params.provider, .apns)
        XCTAssertEqual(params.token, "ab01ff")
        XCTAssertEqual(params.environment, .development)
        let key = try XCTUnwrap(keys.existingPrivateKey())
        XCTAssertEqual(params.keys?.p256dh, key.publicKey.x963Representation.base64URLEncoded)
        XCTAssertEqual(params.keys?.auth, keys.engines()["e1"]?.auth.base64URLEncoded)
        XCTAssertEqual(keys.engines()["e1"]?.name, "Estudio")
        XCTAssertEqual(withdrawals.all, ["e1:decisions"], "connected, its inbox shows the decisions")
        let registered = await registrar.registeredHostIDs
        XCTAssertEqual(registered, [id])
    }

    /// The alert switches are the engine's: the registration carries none, and changing one
    /// registers nothing again.
    func testTheRegistrationCarriesNoAlertSwitches() async throws {
        let host = Host()
        await registrar.tokenArrived(token)
        await connect(host, id: UUID())
        let params = try XCTUnwrap(host.registers.first)
        let fields = Set(params.toValue().mapValue?.keys.map { $0 } ?? [])
        XCTAssertEqual(fields, ["provider", "token", "environment", "keys"])

        let switches = await MainActor.run { () -> EngineAlertSwitches in
            let switches = EngineAlertSwitches(now: { 1_000 })
            switches.received(AlertSettings(needsYou: true), from: UUID(),
                              write: { _ in AlertSettings(needsYou: false, needsYouAt: 1_000) })
            switches.setNeedsYou(false)
            return switches
        }
        _ = switches
        await registrar.settle()
        XCTAssertEqual(host.calls.count, 1, "a switch changed: no new registration")
    }

    func testEachEngineGetsItsOwnSecretAndTheSameKey() async throws {
        let a = Host(), b = Host()
        await registrar.tokenArrived(token)
        await connect(a, id: UUID(), engine: "e1")
        await connect(b, id: UUID(), engine: "e2")
        let pa = try XCTUnwrap(a.registers.first), pb = try XCTUnwrap(b.registers.first)
        XCTAssertEqual(pa.keys?.p256dh, pb.keys?.p256dh)
        XCTAssertNotEqual(pa.keys?.auth, pb.keys?.auth)
    }

    func testTheTokenComingLaterRegistersTheConnectedEngines() async {
        let host = Host()
        await connect(host, id: UUID())
        XCTAssertTrue(host.calls.isEmpty, "no token yet")
        await registrar.tokenArrived(token)
        await registrar.settle()
        XCTAssertEqual(host.registers.count, 1)
        // The same token again changes nothing; a new one registers again.
        await registrar.tokenArrived(token)
        await registrar.settle()
        XCTAssertEqual(host.registers.count, 1)
        await registrar.tokenArrived(Data([1]))
        await registrar.settle()
        XCTAssertEqual(host.registers.last?.token, "01")
    }

    func testAnEngineWithoutTheRelayGetsNothing() async {
        let host = Host()
        await registrar.tokenArrived(token)
        await connect(host, id: UUID(), relay: false)
        XCTAssertTrue(host.calls.isEmpty)
        XCTAssertTrue(keys.engines().isEmpty, "no secret made for it")
    }

    func testSettingsChangesAreSentOnlyWhenTheyChangeSomething() async {
        let host = Host()
        await registrar.tokenArrived(token)
        await connect(host, id: UUID())
        await registrar.settingsChanged()
        await registrar.settle()
        XCTAssertEqual(host.calls.count, 1, "nothing changed")

        box.settings.allowed = false
        await registrar.settingsChanged()
        await registrar.settle()
        XCTAssertEqual(host.calls.last, .unregister(.apns))
        await registrar.settingsChanged()
        await registrar.settle()
        XCTAssertEqual(host.calls.count, 2, "unregistered once")

        box.settings.allowed = true
        await registrar.settingsChanged()
        await registrar.settle()
        XCTAssertEqual(host.registers.count, 2, "registered again once allowed")
    }

    func testNotAllowedOnConnectionUnregisters() async {
        let host = Host()
        box.settings.allowed = false
        await registrar.tokenArrived(token)
        await connect(host, id: UUID())
        XCTAssertEqual(host.calls, [.unregister(.apns)])
    }

    func testAFailedRegistrationIsSentAgainOnTheNextConnection() async {
        let first = Host(), id = UUID()
        first.fails = true
        await registrar.tokenArrived(token)
        await connect(first, id: id)
        var registered = await registrar.registeredHostIDs
        XCTAssertTrue(registered.isEmpty)
        // A settings change resends it, since nothing was taken.
        first.fails = false
        await registrar.settingsChanged()
        await registrar.settle()
        XCTAssertEqual(first.registers.count, 2)

        await registrar.disconnected(first, hostID: id)
        let second = Host()
        await connect(second, id: id)
        XCTAssertEqual(second.registers.count, 1)
        registered = await registrar.registeredHostIDs
        XCTAssertEqual(registered, [id])
    }

    func testAnOldConnectionEndingLeavesTheNewOne() async {
        let old = Host(), new = Host(), id = UUID()
        await registrar.tokenArrived(token)
        await connect(old, id: id)
        await connect(new, id: id)
        await registrar.disconnected(old, hostID: id)
        let registered = await registrar.registeredHostIDs
        XCTAssertEqual(registered, [id])
        await registrar.tokenArrived(Data([9]))
        await registrar.settle()
        XCTAssertEqual(new.registers.last?.token, "09")
        XCTAssertEqual(old.registers.count, 1)
    }

    func testForgettingAnEngineDropsItsSecretAndItsAlerts() async {
        await registrar.tokenArrived(token)
        await connect(Host(), id: UUID(), engine: "e1")
        await connect(Host(), id: UUID(), engine: "e2")
        await registrar.forget(engineID: "e1")
        XCTAssertEqual(Set(keys.engines().keys), ["e2"])
        XCTAssertEqual(withdrawals.all.last, "e1:all")
        await registrar.retain(engineIDs: [])
        XCTAssertTrue(keys.engines().isEmpty)
    }
}
