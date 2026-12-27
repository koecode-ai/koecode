// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import UserNotifications

/// What becomes of the relay's pushes on this device: the notification service extension turns an
/// alert into its notification, and the app withdraws one when its `resolved` push comes, when the user
/// connects to its engine (a decision) or unpairs the engine (all of them). Each notification carries
/// its engine and alert ids in `userInfo`, so a withdrawal finds exactly it.
///
/// Lives in Shared, not in the extension, so macOSTests can check it.
nonisolated enum PushNotifications {
    enum Key {
        static let engineID = "koe_push_engine_id"
        static let alertID = "koe_push_alert_id"
        static let kind = "koe_push_kind"
        static let sessionID = "koe_push_session_id"
        static let planID = "koe_push_plan_id"
        static let decisionID = "koe_push_decision_id"
        static let projectID = "koe_push_project_id"
        /// How the alert is answered from the notification (`AlertReplyKind`), and what the
        /// answer needs (`AlertReplies`).
        static let replyKind = "koe_push_reply_kind"
        static let requestID = "koe_push_request_id"
        /// The engine a notification of the app's own opens, which is not an engine's alert.
        static let targetEngineID = "koe_push_target_engine_id"
    }

    /// The request identifier of `alertID` of `engineID`, the same whether the connection or the
    /// extension shows it.
    static func identifier(engineID: String, alertID: String) -> String {
        "alert/\(engineID)/\(alertID)"
    }

    /// The notification of `payload`, of the engine `engineName`, built on `original` (the push as it
    /// came: its sound and fallback text are replaced). Nil when there is nothing to show.
    static func content(for payload: PushPayload, engineName: String, subtitle: String? = nil,
                        original: UNNotificationContent,
                        builder: PushAlertContentBuilder = PushAlertContentBuilder()) -> UNNotificationContent? {
        guard let parts = parts(of: payload.alert, engineID: payload.engineID, engineName: engineName,
                                subtitle: subtitle, builder: builder),
              let content = original.mutableCopy() as? UNMutableNotificationContent else { return nil }
        parts.fill(content, sound: SharedAlertSounds.read(informational: parts.informational))
        return content
    }

    /// What a notification of `alert` shows and carries, however it came. Nil when there is nothing
    /// to show.
    static func parts(of alert: Alert, engineID: String, engineName: String, subtitle: String?,
                      builder: PushAlertContentBuilder = PushAlertContentBuilder()) -> AlertNotification? {
        guard let built = builder.build(alert) else { return nil }
        var info: [String: String] = [
            Key.engineID: engineID,
            Key.alertID: alert.id,
            Key.kind: alert.reason.rawValue,
        ]
        if let session = alert.sessionID, !session.isEmpty { info[Key.sessionID] = session }
        if let plan = alert.planID, !plan.isEmpty { info[Key.planID] = plan }
        if let decision = alert.decisionID, !decision.isEmpty { info[Key.decisionID] = decision }
        if let project = alert.projectID, !project.isEmpty { info[Key.projectID] = project }
        info.merge(AlertReplies.userInfo(of: alert.reply)) { current, _ in current }
        return AlertNotification(
            identifier: identifier(engineID: engineID, alertID: alert.id),
            // No title of its own: the engine's name.
            title: built.title.isEmpty ? engineName : built.title,
            subtitle: subtitle ?? "",
            body: built.body,
            threadIdentifier: "push/\(engineID)",
            userInfo: info,
            category: AlertReplies.category(for: alert.reply),
            informational: alert.family == .informsYou)
    }

    /// The engine and alert of a delivered notification of the relay; nil for any other notification.
    static func identity(of content: UNNotificationContent) -> (engineID: String, alertID: String, kind: String)? {
        guard let engine = content.userInfo[Key.engineID] as? String,
              let alert = content.userInfo[Key.alertID] as? String else { return nil }
        return (engine, alert, content.userInfo[Key.kind] as? String ?? "")
    }

    /// The session a tap on the notification opens, as the engine names it.
    static func session(of content: UNNotificationContent) -> (engineID: String, sessionID: String)? {
        guard let engine = content.userInfo[Key.engineID] as? String,
              let session = content.userInfo[Key.sessionID] as? String else { return nil }
        return (engine, session)
    }

    /// Which delivered notifications to remove, by their request identifiers.
    static func matching(_ delivered: [(identifier: String, content: UNNotificationContent)],
                         _ include: (_ engineID: String, _ alertID: String, _ kind: String) -> Bool) -> [String] {
        delivered.compactMap { item in
            guard let id = identity(of: item.content), include(id.engineID, id.alertID, id.kind) else { return nil }
            return item.identifier
        }
    }

    /// Removes the delivered notifications of the relay that `include` names.
    static func withdraw(from center: UNUserNotificationCenter = .current(),
                         _ include: @escaping @Sendable (_ engineID: String, _ alertID: String, _ kind: String) -> Bool) async {
        let delivered = await center.deliveredNotifications()
        let ids = matching(delivered.map { ($0.request.identifier, $0.request.content) }, include)
        if !ids.isEmpty { center.removeDeliveredNotifications(withIdentifiers: ids) }
    }

    /// The alert `alertID` of `engineID`: its `resolved` push, or the same alert delivered again.
    static func withdraw(alert alertID: String, of engineID: String,
                         from center: UNUserNotificationCenter = .current()) async {
        await withdraw(from: center) { engine, alert, _ in engine == engineID && alert == alertID }
    }

    /// Every alert of `engineID`: it was unpaired.
    static func withdrawAll(of engineID: String, from center: UNUserNotificationCenter = .current()) async {
        await withdraw(from: center) { engine, _, _ in engine == engineID }
    }
}

/// One notification of an engine's alert, as the app or the extension hands it to the system.
nonisolated struct AlertNotification: Equatable, Sendable {
    var identifier: String
    var title: String
    var subtitle: String
    var body: String
    var threadIdentifier: String
    /// Engine and alert ids (`PushNotifications.Key`), what the alert opens and how to answer it.
    var userInfo: [String: String]
    /// Its actions (`AlertReplies`), registered before it shows.
    var category: AlertCategory
    var informational = false
    /// It replaces the notification of the same alert, already up, whose content changed: no sound.
    var silent = false

    /// The same text, threading, ids and actions: nothing the user would see or answer differs.
    func showsTheSame(as other: AlertNotification) -> Bool {
        title == other.title && subtitle == other.subtitle && body == other.body
            && threadIdentifier == other.threadIdentifier && userInfo == other.userInfo && category == other.category
    }

    func fill(_ content: UNMutableNotificationContent, sound: UNNotificationSound?) {
        content.title = title
        content.subtitle = subtitle
        content.body = body
        content.sound = silent ? nil : sound
        content.threadIdentifier = threadIdentifier
        content.categoryIdentifier = category.identifier
        // The ciphertext of a push is not kept with the notification.
        content.userInfo = userInfo
    }
}

/// Only the names are shared. iOS resolves them in the containing app's Library/Sounds.
nonisolated enum SharedAlertSounds {
    static let account = "notification-sounds"

    static func read(informational: Bool) -> UNNotificationSound? {
        guard let data = PushKeychain().item(account) else { return .default }
        return resolve(data, informational: informational)
    }

    static func resolve(_ data: Data, informational: Bool) -> UNNotificationSound? {
        guard let names = try? JSONDecoder().decode([String].self, from: data), names.count == 2 else { return .default }
        switch names[informational ? 1 : 0] {
        case "silent": return nil
        case "standard": return .default
        case let name: return UNNotificationSound(named: UNNotificationSoundName(name))
        }
    }
}
