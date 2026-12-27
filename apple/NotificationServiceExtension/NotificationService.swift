// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import os
import UserNotifications

/// Opens each alert of KoeCode's push relay and writes it in the device's language:
/// the payload `p` is decrypted with the keys the app shares in the keychain (`PushKeychain`), read as
/// the engine's `PushPayload`, and built with `PushAlertContentBuilder`. The same alert delivered
/// again, or already shown over the app's connection, shows nothing with the filtering entitlement and
/// replaces the one up without it. A push it cannot open, or one that runs out of time, shows
/// the localized `push_alert_fallback` the relay sends; with Apple's filtering entitlement
/// (`KoeCodeNotificationFiltering` in Info.plist) it shows nothing instead.
final class NotificationService: UNNotificationServiceExtension {
    private let lock = NSLock()
    private var pending: (handler: (UNNotificationContent) -> Void, original: UNNotificationContent)?

    override func didReceive(
        _ request: UNNotificationRequest,
        withContentHandler contentHandler: @escaping (UNNotificationContent) -> Void
    ) {
        lock.withLock { pending = (contentHandler, request.content) }
        let keys = PushKeychain()
        let message: PushMessage
        do {
            message = try PushMessage.read(request.content.userInfo, keys: keys)
        } catch {
            Logger.push.info("Push dropped: \(error.rawValue, privacy: .public)")
            deliver { Self.unopened($0) }
            return
        }
        let engines = keys.engines()
        guard case .alert(let payload) = message,
              let engine = engines[payload.engineID],
              let content = PushNotifications.content(for: payload, engineName: engine.name,
                                                      subtitle: engines.count > 1 ? engine.name : nil,
                                                      original: request.content)
        else {
            deliver { Self.unopened($0) }
            return
        }
        // One notification per engine and alert, whether the connection or a push showed it first
        // (`ShownAlerts`, which the app reads too).
        let first = ShownAlerts.shared(keychain: keys).claim(payload.alert.id, of: payload.engineID, viaPush: true)
        if !first, Self.filtering {
            deliver { _ in UNNotificationContent() }
            return
        }
        let category = AlertReplies.category(for: payload.alert.reply)
        Task {
            // Its actions must be known before it shows: the app may not have run since they changed.
            await AlertReplies.register(category)
            // Shown already: without the filtering entitlement the push shows anyway, so it
            // replaces the one up and there is still only one.
            await PushNotifications.withdraw(alert: payload.alert.id, of: payload.engineID)
            self.deliver { _ in content }
        }
    }

    override func serviceExtensionTimeWillExpire() {
        deliver { Self.unopened($0) }
    }

    /// What shows for a push that did not open: nothing with the filtering entitlement, the push's
    /// fallback text otherwise (iOS shows any alert the extension hands back).
    private static func unopened(_ original: UNNotificationContent) -> UNNotificationContent {
        filtering ? UNNotificationContent() : original
    }

    private static var filtering: Bool {
        Bundle.main.object(forInfoDictionaryKey: "KoeCodeNotificationFiltering") as? String == "YES"
    }

    /// Calls the handler once, whichever of the paths gets here first.
    private func deliver(_ content: (UNNotificationContent) -> UNNotificationContent) {
        guard let pending = lock.withLock({ () -> (handler: (UNNotificationContent) -> Void, original: UNNotificationContent)? in
            defer { self.pending = nil }
            return self.pending
        }) else { return }
        pending.handler(content(pending.original))
    }
}
