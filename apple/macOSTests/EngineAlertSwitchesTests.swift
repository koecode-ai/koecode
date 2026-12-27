// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import XCTest
@testable import KoeCode

/// The alert switches of Settings › Notifications: read from every connected engine, the newest
/// value in force, a change sent to every connected engine with its time, and an engine that
/// connects later brought up to the latest value. The engines are doubles that record the calls.
@MainActor
final class EngineAlertSwitchesTests: XCTestCase {
    func testDeviceAlertMatchesDeliveryByIDAndExplainsMissingRegistration() {
        let phone = PushDeviceStatus(deviceID: "one", provider: .apns)
        let other = PushDeviceStatus(deviceID: "two")
        let test = DeviceAlertTest(devices: [other, phone], outcome: .init(pushDeliveries: [
            .init(deviceID: "one", result: "sent")
        ]))
        XCTAssertEqual(test.message(for: phone), L10n.pushAlertsSent)
        XCTAssertEqual(test.message(for: other), L10n.pushAlertsTestNoDevices)
    }


    /// One engine that keeps switches the way `alert.update_settings` says: a value with an older
    /// `at` than the one it keeps is ignored.
    final class Engine: @unchecked Sendable {
        private let lock = NSLock()
        private var _settings: AlertSettings
        private var _calls: [AlertUpdateSettingsParams] = []

        init(_ settings: AlertSettings) { _settings = settings }

        var settings: AlertSettings { lock.withLock { _settings } }
        var calls: [AlertUpdateSettingsParams] { lock.withLock { _calls } }

        var write: EngineAlertSwitches.Writer {
            { [self] params in
                lock.withLock {
                    _calls.append(params)
                    let at = params.at ?? 0
                    if let value = params.needsYou, at >= (_settings.needsYouAt ?? 0) {
                        _settings.needsYou = value
                        _settings.needsYouAt = at
                    }
                    if let value = params.turnEnded, at >= (_settings.turnEndedAt ?? 0) {
                        _settings.turnEnded = value
                        _settings.turnEndedAt = at
                    }
                    return _settings
                }
            }
        }
    }

    private static let defaults = AlertSettings(needsYou: true, turnEnded: false)

    private func switches(now: Int64 = 5_000) -> EngineAlertSwitches {
        EngineAlertSwitches(now: { now })
    }

    /// Lets the writes' tasks run and their answers come back.
    private func settle() async {
        for _ in 0..<20 { await Task.yield() }
    }

    // MARK: Reading

    func testNoEngineMeansNoSwitchesAndNothingToChange() {
        let switches = switches()
        XCTAssertNil(switches.settings)
        XCTAssertFalse(switches.isAvailable)
        switches.setNeedsYou(false)
        XCTAssertNil(switches.settings, "with no engine connected the switches cannot be changed")
    }

    func testTheEnginesValuesAreShownAndGoWithTheLastEngine() async {
        let switches = switches()
        let engine = Engine(Self.defaults)
        let key = UUID()
        switches.received(engine.settings, from: key, write: engine.write)
        XCTAssertEqual(switches.settings?.needsYou, true)
        XCTAssertEqual(switches.settings?.turnEnded, false)
        XCTAssertTrue(switches.isAvailable)
        await settle()
        XCTAssertTrue(engine.calls.isEmpty, "an engine with the latest value is told nothing")

        switches.forget(key)
        XCTAssertNil(switches.settings)
        XCTAssertFalse(switches.isAvailable)
    }

    func testAChangeEventOfTheEngineIsShown() {
        let switches = switches()
        let engine = Engine(Self.defaults)
        let key = UUID()
        switches.received(engine.settings, from: key, write: engine.write)
        switches.received(AlertSettings(needsYou: false, needsYouAt: 4_000, turnEnded: false), from: key, write: engine.write)
        XCTAssertEqual(switches.settings?.needsYou, false, "another device turned it off")
    }

    // MARK: Changing

    func testAChangeGoesToEveryConnectedEngineWithItsTime() async {
        let switches = switches(now: 9_000)
        let a = Engine(Self.defaults), b = Engine(Self.defaults)
        switches.received(a.settings, from: UUID(), write: a.write)
        switches.received(b.settings, from: UUID(), write: b.write)

        switches.setTurnEnded(true)
        XCTAssertEqual(switches.settings?.turnEnded, true, "shown at once")
        XCTAssertEqual(switches.settings?.turnEndedAt, 9_000)
        await settle()
        for engine in [a, b] {
            XCTAssertEqual(engine.calls, [AlertUpdateSettingsParams(at: 9_000, turnEnded: true)])
            XCTAssertEqual(engine.settings.turnEnded, true)
        }
        XCTAssertEqual(switches.settings?.needsYou, true, "the other switch is left as it was")
    }

    func testAnEngineConnectingLaterGetsTheLatestValue() async {
        let switches = switches(now: 9_000)
        let a = Engine(Self.defaults)
        let keyA = UUID()
        switches.received(a.settings, from: keyA, write: a.write)
        switches.setNeedsYou(false)
        await settle()
        switches.forget(keyA)

        let b = Engine(Self.defaults)
        switches.received(b.settings, from: UUID(), write: b.write)
        XCTAssertEqual(switches.settings?.needsYou, false, "the newest value wins over a default")
        await settle()
        XCTAssertEqual(b.calls, [AlertUpdateSettingsParams(needsYou: false, at: 9_000)])
        XCTAssertEqual(b.settings.needsYou, false)
        XCTAssertTrue(b.calls.allSatisfy { $0.turnEnded == nil }, "a switch never changed is not sent")
    }

    func testAnEngineWithANewerValueBringsTheOthersUp() async {
        let switches = switches()
        let a = Engine(AlertSettings(needsYou: true, needsYouAt: 1_000, turnEnded: false))
        let b = Engine(AlertSettings(needsYou: false, needsYouAt: 2_000, turnEnded: true, turnEndedAt: 500))
        switches.received(a.settings, from: UUID(), write: a.write)
        switches.received(b.settings, from: UUID(), write: b.write)
        XCTAssertEqual(switches.settings, b.settings)
        await settle()
        XCTAssertEqual(Set(a.calls.map(\.at)), [2_000, 500])
        XCTAssertEqual(a.settings, b.settings)
        XCTAssertTrue(b.calls.isEmpty)
    }

    func testAWriteThatFailsRestoresTheEngineValue() async {
        let switches = switches(now: 9_000)
        switches.received(Self.defaults, from: UUID(), write: { _ in throw CancellationError() })
        switches.setNeedsYou(false)
        await settle()
        XCTAssertEqual(switches.settings?.needsYou, true)
        XCTAssertTrue(switches.saveFailed)
    }

    func testTheSwitchesAreThereWhileAnEngineIs() async {
        let board = switches()
        XCTAssertFalse(board.isAvailable)
        let engine = Engine(Self.defaults)
        let key = UUID()
        board.received(engine.settings, from: key, write: engine.write)
        XCTAssertTrue(board.isAvailable)
        board.setTurnEnded(true)
        await settle()
        XCTAssertEqual(engine.calls, [AlertUpdateSettingsParams(at: 5_000, turnEnded: true)])
        board.forget(key)
        XCTAssertFalse(board.isAvailable)
    }

    func testPlanAndKoeHaveIndependentClocks() {
        var a = Self.defaults
        a.planFinished = false
        a.planFinishedAt = 10
        var b = Self.defaults
        b.koeMessage = false
        b.koeMessageAt = 20
        let merged = EngineAlertSwitches.merged(a, b)
        XCTAssertEqual(merged.planFinished, false)
        XCTAssertEqual(merged.koeMessage, false)
    }

    // MARK: Merging

    func testEachSwitchTakesItsNewerValue() {
        let known = AlertSettings(needsYou: false, needsYouAt: 3_000, turnEnded: false, turnEndedAt: 1_000)
        let engine = AlertSettings(needsYou: true, needsYouAt: 2_000, turnEnded: true, turnEndedAt: 4_000)
        let merged = EngineAlertSwitches.merged(known, engine)
        XCTAssertEqual(merged, AlertSettings(needsYou: false, needsYouAt: 3_000, turnEnded: true, turnEndedAt: 4_000))
        XCTAssertEqual(EngineAlertSwitches.merged(nil, engine), engine)
        XCTAssertEqual(EngineAlertSwitches.merged(Self.defaults, engine), engine, "a value never changed is the oldest")
        let tie = AlertSettings(needsYou: false, needsYouAt: 2_000, turnEnded: true, turnEndedAt: 4_000)
        XCTAssertEqual(EngineAlertSwitches.merged(tie, engine), engine, "on a tie the engine's reading wins")
    }

    // MARK: The engine's event

    func testTheMirrorFollowsTheChangeEvent() {
        var mirror = EngineAlertSwitchesMirror(settings: Self.defaults)
        let off = AlertSettings(needsYou: false, needsYouAt: 7, turnEnded: false)
        XCTAssertEqual(mirror.apply(EngineEvent(seq: 1, message: .alertSettingsChanged(.init(settings: off)))), .changed)
        XCTAssertEqual(mirror.settings, off)
        XCTAssertEqual(mirror.apply(EngineEvent(seq: 2, message: .alertSettingsChanged(.init(settings: off)))), .unchanged)

        var none = EngineAlertSwitchesMirror()
        XCTAssertEqual(none.apply(EngineEvent(seq: 3, message: .alertSettingsChanged(.init(settings: off)))), .unchanged,
                       "before the first read an event changes nothing")
        XCTAssertNil(none.settings)
    }
}
