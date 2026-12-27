// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Native macOS notifications (UNUserNotificationCenter): the delegate that lets the engines'
// alerts show even with the app in front (an alert may refer to a session other than the one the
// user is looking at), and the app's own health warnings.

import Foundation
import AppKit
import UserNotifications
import os

@MainActor
final class MacNotificationService: NSObject, UNUserNotificationCenterDelegate {

    static let shared = MacNotificationService()

    private var authorizationRequested = false

    /// Sets the delegate and asks for permission. Safe to call again; if the user denied it, `post`
    /// shows nothing.
    func configure() {
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        // The permission prompt waits for the end of onboarding on first run.
        if UserDefaults.standard.bool(forKey: "hasCompletedOnboarding") {
            requestAuthorizationIfNeeded()
        }
    }

    func requestAuthorizationIfNeeded() {
        guard !authorizationRequested else { return }
        authorizationRequested = true
        UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound]) { granted, error in
            if let error {
                Logger.macServices.error("Notification auth error: \(error.localizedDescription, privacy: .public)")
            } else if !granted {
                Logger.macServices.info("Notifications not granted on macOS")
            }
        }
    }

    /// - Parameters:
    ///   - identifier: stable for one event, so that later notices of the same origin replace the
    ///     earlier one instead of piling up.
    ///   - subtitle: who it comes from when that is not the title (a remote engine's name).
    func post(title: String, body: String, subtitle: String? = nil, identifier: String? = nil) {
        let content = UNMutableNotificationContent()
        content.title = title
        if let subtitle { content.subtitle = subtitle }
        content.body = body
        content.sound = NotificationPreferences.sound().sound

        let request = UNNotificationRequest(
            identifier: identifier ?? UUID().uuidString,
            content: content,
            trigger: nil
        )
        UNUserNotificationCenter.current().add(request) { error in
            if let error {
                Logger.macServices.error("Notification add error: \(error.localizedDescription, privacy: .public)")
            }
        }
    }

    // MARK: - UNUserNotificationCenterDelegate

    /// Shows the banner with the app in front too: which alerts there are is the engine's decision,
    /// and it holds none back for the session on screen.
    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        willPresent notification: UNNotification,
        withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
    ) {
        if notification.request.identifier == NotificationPreferences.previewID {
            completionHandler([.sound])
            return
        }
        completionHandler([.banner, .sound])
    }

    /// Answers an alert from its action (`AlertReplies`); set once the engines are known.
    var responder: AlertReplyResponder?
    /// Opens what an alert names: a tap, its Open, or the notification of an answer that failed.
    var open: ((AlertTarget?) -> Void)?

    /// An action answers the alert without bringing the app to the front; a tap or Open brings it
    /// and opens what the alert names. The system waits until the engine answers the call.
    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        didReceive response: UNNotificationResponse,
        withCompletionHandler completionHandler: @escaping () -> Void
    ) {
        let action = response.actionIdentifier
        let content = response.notification.request.content
        let info = AlertReplies.strings(content.userInfo), title = content.title
        Task { @MainActor in
            let outcome = await self.responder?.respond(action: action, title: title, userInfo: info)
                ?? (action == AlertReplies.dismissAction ? .none : .open(AlertReplies.target(of: info)))
            if case .open(let target) = outcome {
                NSApp.activate(ignoringOtherApps: true)
                self.open?(target)
            }
            completionHandler()
        }
    }
}
