// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import UserNotifications
import KoeWire
import XCTest
@testable import KoeCode

/// The notification centre of the tests: what is up, by identifier, and every notification added.
private actor CenterDouble: AlertNotificationCenter {
    private(set) var up: [String: AlertNotification] = [:]
    private(set) var added: [AlertNotification] = []

    func current() -> [PresentedAlertNotification] {
        up.values.map {
            PresentedAlertNotification(identifier: $0.identifier,
                                       engineID: $0.userInfo[PushNotifications.Key.engineID],
                                       alertID: $0.userInfo[PushNotifications.Key.alertID])
        }
    }

    func add(_ notification: AlertNotification) {
        up[notification.identifier] = notification
        added.append(notification)
    }

    func remove(_ identifiers: [String]) {
        for id in identifiers { up[id] = nil }
    }

    /// The user clears it from the notification centre.
    func dismiss(_ identifier: String) { up[identifier] = nil }

    func alertIDs(of engine: String) -> Set<String> {
        Set(up.values.filter { $0.userInfo[PushNotifications.Key.engineID] == engine }
            .compactMap { $0.userInfo[PushNotifications.Key.alertID] })
    }
}

final class EngineAlertPresenterTests: XCTestCase {
    private var center: CenterDouble!
    private var shown: ShownAlerts!
    private var presenter: EngineAlertPresenter!

    override func setUp() {
        super.setUp()
        center = CenterDouble()
        shown = ShownAlerts(storage: InMemoryShownAlertsStorage())
        presenter = EngineAlertPresenter(center: center, shown: shown,
                                         builder: PushAlertContentBuilder(language: "en"))
    }

    private func list(_ ids: [String], engine: String = "engine-a", load: UUID) -> EngineAlertList {
        EngineAlertList(alerts: ids.map { testAlert(id: $0) }, engineID: engine, engineName: "Studio", load: load)
    }

    /// What the notification service extension does with a push of `id`.
    private func push(_ id: String, engine: String = "engine-a") async {
        guard shown.claim(id, of: engine, viaPush: true),
              let parts = PushNotifications.parts(of: testAlert(id: id), engineID: engine, engineName: "Studio",
                                                  subtitle: nil) else { return }
        await center.add(parts)
    }

    func testConnectionShowsEachAlertOnceWithEngineAndID() async {
        let load = UUID()
        await presenter.present(list(["a1"], load: load), namesEngine: false)
        await presenter.present(list(["a2", "a1"], load: load), namesEngine: false)
        let added = await center.added
        XCTAssertEqual(added.map { $0.userInfo[PushNotifications.Key.alertID] }, ["a1", "a2"])
        XCTAssertEqual(added.first?.userInfo[PushNotifications.Key.engineID], "engine-a")
        XCTAssertEqual(added.first?.identifier, PushNotifications.identifier(engineID: "engine-a", alertID: "a1"))
        XCTAssertEqual(added.first?.title, "Build")
        XCTAssertEqual(added.first?.subtitle, "")
    }

    func testPushThenConnectionMakesOneNotification() async {
        await push("a1")
        await presenter.present(list(["a1"], load: UUID()), namesEngine: false)
        let added = await center.added
        XCTAssertEqual(added.count, 1)
    }

    func testConnectionThenPushMakesOneNotification() async {
        await presenter.present(list(["a1"], load: UUID()), namesEngine: false)
        await push("a1")
        let added = await center.added
        XCTAssertEqual(added.count, 1)
    }

    func testWithdrawalBeforeTheAlertLeavesNone() async {
        let load = UUID()
        await presenter.present(list(["a1"], load: load), namesEngine: false)
        await presenter.present(list([], load: load), namesEngine: false)
        // The push of the same alert, delivered late by the relay.
        await push("a1")
        let up = await center.alertIDs(of: "engine-a")
        XCTAssertEqual(up, [])
    }

    func testResolvedPushBeforeTheAlertPushLeavesNone() async {
        await presenter.withdraw("a1", of: "engine-a")
        await push("a1")
        let up = await center.alertIDs(of: "engine-a")
        XCTAssertEqual(up, [])
    }

    func testRemovedAndResolvedWithdrawDeliveredAlerts() async {
        let load = UUID()
        await presenter.present(list(["a1", "a2"], load: load), namesEngine: false)
        await presenter.present(list(["a2"], load: load), namesEngine: false)
        var up = await center.alertIDs(of: "engine-a")
        XCTAssertEqual(up, ["a2"])
        await presenter.withdraw("a2", of: "engine-a")
        up = await center.alertIDs(of: "engine-a")
        XCTAssertEqual(up, [])
    }

    func testSetInForceAtConnectWithdrawsTheRestAndDoesNotRepeat() async {
        await presenter.present(list(["a1", "a2"], load: UUID()), namesEngine: false)
        // The user cleared a2; then the device reconnects and a1 is no longer in force.
        await center.dismiss(PushNotifications.identifier(engineID: "engine-a", alertID: "a2"))
        await presenter.present(list(["a2"], load: UUID()), namesEngine: false)
        let up = await center.alertIDs(of: "engine-a")
        let added = await center.added
        XCTAssertEqual(up, [])
        XCTAssertEqual(added.count, 2)
    }

    func testFirstConnectionShowsWhatWasNeverShown() async {
        await presenter.present(list(["a1", "a2"], load: UUID()), namesEngine: false)
        let up = await center.alertIDs(of: "engine-a")
        XCTAssertEqual(up, ["a1", "a2"])
    }

    func testUnpairWithdrawsOnlyThatEngine() async {
        await presenter.present(list(["a1"], load: UUID()), namesEngine: true)
        await presenter.present(list(["a1"], engine: "engine-b", load: UUID()), namesEngine: true)
        await presenter.withdrawAll(of: "engine-a")
        let a = await center.alertIDs(of: "engine-a"), b = await center.alertIDs(of: "engine-b")
        XCTAssertEqual(a, [])
        XCTAssertEqual(b, ["a1"])
        XCTAssertFalse(shown.isShown("a1", of: "engine-a"))
    }

    func testTwoEnginesWithTheSameIDDoNotClashAndNameTheEngine() async {
        await presenter.present(list(["a1"], load: UUID()), namesEngine: true)
        await presenter.present(EngineAlertList(alerts: [testAlert(id: "a1")], engineID: "engine-b",
                                                engineName: "Lab", load: UUID()), namesEngine: true)
        let added = await center.added
        XCTAssertEqual(added.count, 2)
        XCTAssertEqual(added.map(\.subtitle), ["Studio", "Lab"])
        XCTAssertNotEqual(added[0].identifier, added[1].identifier)
    }

    func testRepublishedAlertShowsAgain() async {
        let load = UUID()
        await presenter.present(list(["a1"], load: load), namesEngine: false)
        await presenter.present(list([], load: load), namesEngine: false)
        await presenter.present(list(["a1"], load: load), namesEngine: false)
        let added = await center.added
        let up = await center.alertIDs(of: "engine-a")
        XCTAssertEqual(added.count, 2)
        XCTAssertEqual(up, ["a1"])
    }

    /// A question with its options, as the engine publishes it.
    private func question(_ id: String, options: [String]) -> Alert {
        var alert = testAlert(id: id)
        alert.reply = AlertReply(kind: .question, requestID: "q-1",
                                 options: options.map { AlertReplyOption(label: $0) })
        return alert
    }

    func testAChangedAlertReplacesItsNotificationSilently() async {
        let load = UUID()
        let first = question("a1", options: ["8080", "3000"])
        await presenter.present(EngineAlertList(alerts: [first], engineID: "engine-a", engineName: "Studio", load: load),
                                namesEngine: false)
        var changed = question("a1", options: ["5432"])
        changed.body = TextType(code: "alert_question", args: ["question": .string("Which database port?")],
                                text: "Asks: Which database port?")
        await presenter.present(EngineAlertList(alerts: [changed], engineID: "engine-a", engineName: "Studio", load: load),
                                namesEngine: false)
        let added = await center.added
        XCTAssertEqual(added.count, 2)
        XCTAssertEqual(added[0].identifier, added[1].identifier)
        XCTAssertFalse(added[0].silent)
        XCTAssertTrue(added[1].silent)
        XCTAssertNotEqual(added[0].category, added[1].category)
        XCTAssertNotEqual(added[0].body, added[1].body)
        let id = PushNotifications.identifier(engineID: "engine-a", alertID: "a1")
        let up = await center.up[id]
        XCTAssertEqual(up, added[1])
        let content = SystemAlertNotificationCenter.content(of: added[1], sound: .standard)
        XCTAssertNil(content.sound)
    }

    func testAChangedAlertTheUserClearedDoesNotComeBack() async {
        let load = UUID()
        await presenter.present(EngineAlertList(alerts: [question("a1", options: ["8080"])], engineID: "engine-a",
                                                engineName: "Studio", load: load), namesEngine: false)
        await center.dismiss(PushNotifications.identifier(engineID: "engine-a", alertID: "a1"))
        await presenter.present(EngineAlertList(alerts: [question("a1", options: ["5432"])], engineID: "engine-a",
                                                engineName: "Studio", load: load), namesEngine: false)
        let added = await center.added
        let up = await center.alertIDs(of: "engine-a")
        XCTAssertEqual(added.count, 1)
        XCTAssertEqual(up, [])
    }

    func testAnAlertPublishedAgainUnchangedIsNotAddedAgain() async {
        let load = UUID()
        await presenter.present(list(["a1"], load: load), namesEngine: false)
        var same = testAlert(id: "a1")
        same.since = 99  // Not shown in the notification.
        await presenter.present(EngineAlertList(alerts: [same], engineID: "engine-a", engineName: "Studio", load: load),
                                namesEngine: false)
        let added = await center.added
        XCTAssertEqual(added.count, 1)
    }

    func testAnEngineWithoutAlertsShowsNothing() async {
        await presenter.present(EngineAlertList(), namesEngine: false)
        let added = await center.added
        XCTAssertEqual(added, [])
    }
}

/// How the engine's events change the mirrored alert list.
final class EngineAlertListTests: XCTestCase {
    private func event(_ message: Message) -> EngineEvent {
        EngineEvent(seq: 1, message: message)
    }

    func testUpsertAddsOrReplacesAndRemovedTakesAway() {
        var list = EngineAlertList(alerts: [testAlert(id: "a1")], engineID: "e", engineName: "E")
        XCTAssertEqual(list.apply(event(.alertUpsert(AlertUpsert(alert: testAlert(id: "a2"))))), .changed)
        XCTAssertEqual(list.alerts.map(\.id), ["a2", "a1"])
        XCTAssertEqual(list.apply(event(.alertUpsert(AlertUpsert(alert: testAlert(id: "a1"))))), .unchanged)
        XCTAssertEqual(list.apply(event(.alertUpsert(AlertUpsert(alert: testAlert(id: "a1", title: "New"))))), .changed)
        XCTAssertEqual(list.apply(event(.alertRemoved(AlertRemoved(alertID: "a1")))), .changed)
        XCTAssertEqual(list.apply(event(.alertRemoved(AlertRemoved(alertID: "a1")))), .unchanged)
        XCTAssertEqual(list.alerts.map(\.id), ["a2"])
    }

    func testNothingAppliesBeforeALoad() {
        var list = EngineAlertList()
        XCTAssertEqual(list.apply(event(.alertUpsert(AlertUpsert(alert: testAlert(id: "a1"))))), .unchanged)
    }
}

/// The memory of shown alerts the app and the extension share.
final class ShownAlertsTests: XCTestCase {
    func testWithdrawalOutweighsALatePushOnlyForAWhile() {
        let shown = ShownAlerts(storage: InMemoryShownAlertsStorage())
        let now = Date()
        XCTAssertTrue(shown.claim("a1", of: "e", viaPush: false, now: now))
        shown.withdraw(["a1"], of: "e", now: now)
        XCTAssertFalse(shown.claim("a1", of: "e", viaPush: true, now: now.addingTimeInterval(5)))
        XCTAssertTrue(shown.claim("a1", of: "e", viaPush: true,
                                  now: now.addingTimeInterval(ShownAlerts.withdrawnWindow + 60)))
    }

    func testTheMemorySurvivesANewInstance() {
        let storage = InMemoryShownAlertsStorage()
        XCTAssertTrue(ShownAlerts(storage: storage).claim("a1", of: "e", viaPush: true))
        XCTAssertFalse(ShownAlerts(storage: storage).claim("a1", of: "e", viaPush: false))
    }
}

/// The engine's alerts sound as Settings › Notifications says on this device.
final class EngineAlertSoundTests: XCTestCase {
    private func content(_ sound: NotificationSoundChoice) -> UNMutableNotificationContent {
        let notification = AlertNotification(identifier: "alert/e/a1", title: "T", subtitle: "S", body: "B",
                                             threadIdentifier: "e", userInfo: [:],
                                             category: AlertReplies.category(for: nil))
        return SystemAlertNotificationCenter.content(of: notification, sound: sound)
    }

    func testTheChosenSoundReplacesTheSystemOne() {
        XCTAssertEqual(content(.standard).sound, .default)
        XCTAssertNil(content(.silent).sound)
        let tone = content(.chime).sound
        XCTAssertNotNil(tone)
        XCTAssertNotEqual(tone, .default)
        XCTAssertEqual(content(.silent).title, "T")
    }

    func testTheStoredChoiceIsTheDefault() throws {
        let defaults = try XCTUnwrap(UserDefaults(suiteName: "EngineAlertSoundTests"))
        defaults.removePersistentDomain(forName: "EngineAlertSoundTests")
        defaults.set(NotificationSoundChoice.silent.rawValue, forKey: NotificationPreferences.soundKey)
        XCTAssertEqual(NotificationPreferences.sound(defaults), .silent)
        defaults.removePersistentDomain(forName: "EngineAlertSoundTests")
    }
}
