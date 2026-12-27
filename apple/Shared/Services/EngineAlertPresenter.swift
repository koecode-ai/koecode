// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import UserNotifications
import os

/// The one place the app shows and withdraws the engines' alerts.
/// The engine decides every alert; the app decides nothing: it shows each alert in force as it comes
/// (also with the app in front), once per engine and id, and withdraws it when the engine does.
///
/// Each connection to an engine hands it the engine's alert list (`EngineAlertList`). A freshly
/// loaded list is the whole set in force: whatever else of that engine is up goes. Then each change
/// shows what came and withdraws what left. An alert the engine publishes again with new content
/// replaces its notification, silently, while that is up. On iOS the notification service extension shows the same
/// alerts by push, and `ShownAlerts`, which both read, keeps them to one notification.
actor EngineAlertPresenter {
    static let shared = EngineAlertPresenter()

    private let center: any AlertNotificationCenter
    private let shown: ShownAlerts
    private let builder: PushAlertContentBuilder
    /// The last list of each engine, to tell what an update added or took away.
    private var lists: [String: EngineAlertList] = [:]

    init(center: any AlertNotificationCenter = SystemAlertNotificationCenter(),
         shown: ShownAlerts = .shared(),
         builder: PushAlertContentBuilder = PushAlertContentBuilder()) {
        self.center = center
        self.shown = shown
        self.builder = builder
    }

    /// An engine's alerts as its connection mirrors them. `namesEngine`: the app shows alerts of
    /// several engines, so the subtitle names this one.
    func present(_ list: EngineAlertList, namesEngine: Bool) async {
        guard list.load != nil, !list.engineID.isEmpty else { return }
        let engineID = list.engineID, engineName = list.engineName
        let subtitle = namesEngine && !engineName.isEmpty ? engineName : nil
        let previous = lists[engineID]
        lists[engineID] = list
        let inForce = Set(list.alerts.map(\.id))
        let fresh = previous?.load != list.load
        let up = await center.current()
        if fresh {
            shown.retain(inForce, of: engineID)
            let stale = up.filter { $0.engineID == engineID && !inForce.contains($0.alertID ?? "") }
            await center.remove(stale.map(\.identifier))
        } else if let previous {
            let gone = Set(previous.alerts.map(\.id)).subtracting(inForce)
            if !gone.isEmpty {
                shown.withdraw(gone, of: engineID)
                await center.remove(up.filter { $0.engineID == engineID && gone.contains($0.alertID ?? "") }.map(\.identifier))
            }
        }
        let before = Dictionary(previous?.alerts.map { ($0.id, $0) } ?? [], uniquingKeysWith: { a, _ in a })
        let known: [String: Alert] = fresh ? [:] : before
        let showing = Set(up.filter { $0.engineID == engineID }.compactMap(\.alertID))
        // Oldest first, so the newest ends on top.
        for alert in list.alerts.reversed() {
            if known[alert.id] == nil {
                await show(alert, engineID: engineID, engineName: engineName, subtitle: subtitle, up: showing)
            }
            if let old = before[alert.id], old != alert, showing.contains(alert.id) {
                await replace(old, with: alert, engineID: engineID, engineName: engineName, subtitle: subtitle)
            }
        }
    }

    /// `alertID` of `engineID` was withdrawn outside a connection: its `resolved` push.
    func withdraw(_ alertID: String, of engineID: String) async {
        shown.withdraw([alertID], of: engineID)
        lists[engineID] = lists[engineID]?.removing(alertID)
        let up = await center.current()
        await center.remove(up.filter { $0.engineID == engineID && $0.alertID == alertID }.map(\.identifier))
    }

    /// Every alert of `engineID`: it was unpaired.
    func withdrawAll(of engineID: String) async {
        lists[engineID] = nil
        shown.forget(engineID)
        let up = await center.current()
        await center.remove(up.filter { $0.engineID == engineID }.map(\.identifier))
    }

    private func show(_ alert: Alert, engineID: String, engineName: String, subtitle: String?,
                      up: Set<String>) async {
        // Up already (shown by push): it counts as shown, and is not shown twice.
        guard shown.claim(alert.id, of: engineID, viaPush: false), !up.contains(alert.id) else { return }
        guard let notification = PushNotifications.parts(of: alert, engineID: engineID, engineName: engineName,
                                                          subtitle: subtitle, builder: builder) else {
            Logger.push.error("Engine alert with nothing to show: \(alert.body.code, privacy: .public)")
            return
        }
        await center.add(notification)
    }

    /// The engine published `alert` again with new content (its body, the reason of a block, the
    /// options): its notification, still up, takes the new text and actions under the same identifier,
    /// so its buttons answer what is in force now. Silent: it is the same alert. One the user cleared
    /// stays cleared (the caller only replaces what is up).
    private func replace(_ old: Alert, with alert: Alert, engineID: String, engineName: String,
                         subtitle: String?) async {
        guard var notification = PushNotifications.parts(of: alert, engineID: engineID, engineName: engineName,
                                                          subtitle: subtitle, builder: builder) else { return }
        if let shownBefore = PushNotifications.parts(of: old, engineID: engineID, engineName: engineName,
                                                      subtitle: subtitle, builder: builder),
           shownBefore.showsTheSame(as: notification) { return }
        notification.silent = true
        await center.add(notification)
    }
}

/// A notification up in the centre, delivered or pending, with the engine and alert it shows (nil
/// for a notification that is not an engine's alert).
nonisolated struct PresentedAlertNotification: Equatable, Sendable {
    var identifier: String
    var engineID: String?
    var alertID: String?
}

/// The system's notification centre as the presenter uses it; the tests put a double in its place.
protocol AlertNotificationCenter: Sendable {
    /// The delivered and the pending notifications.
    func current() async -> [PresentedAlertNotification]
    func add(_ notification: AlertNotification) async
    /// Removes the delivered and the pending notifications with these identifiers.
    func remove(_ identifiers: [String]) async
}

nonisolated struct SystemAlertNotificationCenter: AlertNotificationCenter {
    func current() async -> [PresentedAlertNotification] {
        let center = UNUserNotificationCenter.current()
        let delivered = await center.deliveredNotifications().map(\.request)
        let pending = await center.pendingNotificationRequests()
        return (delivered + pending).map { request in
            let info = request.content.userInfo
            return PresentedAlertNotification(identifier: request.identifier,
                                              engineID: info[PushNotifications.Key.engineID] as? String,
                                              alertID: info[PushNotifications.Key.alertID] as? String)
        }
    }

    func add(_ notification: AlertNotification) async {
        await AlertReplies.register(notification.category)
        let content = Self.content(of: notification)
        let request = UNNotificationRequest(identifier: notification.identifier, content: content, trigger: nil)
        do {
            try await UNUserNotificationCenter.current().add(request)
        } catch {
            Logger.push.error("Engine alert not shown: \(error.localizedDescription, privacy: .public)")
        }
    }

    /// The notification's content with this device's alert sound (Settings › Notifications).
    static func content(of notification: AlertNotification,
                        sound: NotificationSoundChoice? = nil) -> UNMutableNotificationContent {
        let content = UNMutableNotificationContent()
        let choice = sound ?? NotificationPreferences.sound(informational: notification.informational)
        notification.fill(content, sound: choice.sound)
        return content
    }

    func remove(_ identifiers: [String]) async {
        guard !identifiers.isEmpty else { return }
        let center = UNUserNotificationCenter.current()
        center.removeDeliveredNotifications(withIdentifiers: identifiers)
        center.removePendingNotificationRequests(withIdentifiers: identifiers)
    }
}
