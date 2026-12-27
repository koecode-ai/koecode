// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// AppDelegate that handles dynamic orientations and the UNUserNotificationCenter delegate.

import UIKit
import ActivityKit
import UserNotifications
import os

/// `UNUserNotificationCenter`'s delegate, of which it takes only one for the whole app.
@MainActor
final class NotificationDelegate: NSObject, UNUserNotificationCenterDelegate {
    static let shared = NotificationDelegate()

    /// Answers an alert from its action (`AlertReplies`).
    var responder: AlertReplyResponder?
    /// Opens what an alert names: a tap, its Open, or the notification of an answer that failed.
    var open: ((AlertTarget?) -> Void)?

    /// Asks for notification permission. Called once onboarding is done (not
    /// at first launch, before the user knows the app). Safe to call again: iOS
    /// only prompts while the permission is undetermined.
    static func requestAuthorization() {
        UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) { granted, error in
            if let error {
                Logger.liveActivity.error("Notification auth error: \(error.localizedDescription, privacy: .public)")
            } else if !granted {
                Logger.liveActivity.info("Notifications not granted")
            }
        }
    }

    // Notifications show with banner and sound in the foreground too.
    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        willPresent notification: UNNotification,
        withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
    ) {
        if notification.request.identifier == NotificationPreferences.previewID {
            completionHandler([.sound])
            return
        }
        completionHandler([.banner, .sound, .list])
    }

    // An action answers the alert without opening the app (iOS asks to unlock first for all but
    // Deny); a tap or Open opens what the alert names. iOS waits until the engine answers the call.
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
            if case .open(let target) = outcome { self.open?(target) }
            completionHandler()
        }
    }
}

class AppDelegate: NSObject, UIApplicationDelegate {

    func application(
        _ application: UIApplication,
        supportedInterfaceOrientationsFor window: UIWindow?
    ) -> UIInterfaceOrientationMask {
        .all
    }

    func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey : Any]? = nil
    ) -> Bool {
        // Set early: a tap on a notification that launches the app would be lost otherwise.
        UNUserNotificationCenter.current().delegate = NotificationDelegate.shared
        // The engines' alerts through KoeCode's push relay.
        NotificationPreferences.prepare()
        PushLaunch.start()
        return true
    }

    // The APNs token goes only to the paired engines that push through the relay, and is never
    // logged.
    func application(
        _ application: UIApplication,
        didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data
    ) {
        Task { await PushRegistrar.shared.tokenArrived(deviceToken) }
    }

    func application(
        _ application: UIApplication,
        didFailToRegisterForRemoteNotificationsWithError error: Error
    ) {
        Logger.push.error("Remote notification registration failed: \(error.localizedDescription, privacy: .public)")
    }

    // A `resolved` push of the relay withdraws the alert it names.
    nonisolated func application(
        _ application: UIApplication,
        didReceiveRemoteNotification userInfo: [AnyHashable: Any]
    ) async -> UIBackgroundFetchResult {
        if CloudSettingsService.isSettingsPush(userInfo) {
            return await CloudSettingsService.shared.receivePush() ? .newData : .noData
        }
        return await PushLaunch.receive(userInfo)
    }

    /// Ends the Live Activities with the app.
    func applicationWillTerminate(_ application: UIApplication) {
        for activity in Activity<VoiceActivityAttributes>.activities {
            let finalState = VoiceActivityAttributes.ContentState(
                state: .paused,
                statusMessage: nil,
                duration: 0
            )
            Task {
                await activity.end(
                    .init(state: finalState, staleDate: nil),
                    dismissalPolicy: .immediate
                )
            }
        }
    }
}
