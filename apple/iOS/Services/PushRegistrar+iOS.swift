// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The iPhone's and iPad's push registrar: the keys in the keychain group the
// notification service extension shares, the system's notification permission, and the delivered
// alerts it withdraws. AppDelegate feeds it the APNs token
// and the `resolved` pushes; each connection to a paired engine tells it when it authenticates.

import KoeWire
import UIKit
import UserNotifications
import os

extension PushRegistrar {
    nonisolated static let shared = PushRegistrar(
        keys: PushKeychain(),
        settings: {
            let status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
            let allowed = switch status {
            case .authorized, .provisional, .ephemeral: true
            default: false
            }
            return Settings(allowed: allowed)
        },
        // On connecting, the engine's alert list withdraws what is no longer in force
        // (`EngineAlertPresenter`); unpairing withdraws all of the engine's.
        withdraw: { engineID, connectedOnly in
            guard !connectedOnly else { return }
            await EngineAlertPresenter.shared.withdrawAll(of: engineID)
        },
        // Alerts outside the app are Pro: the relay is asked, with the account's proof, only while that
        // proof is valid for push (`ProAccount.pushProof`).
        relayRegister: { ask in try await ProAccount.shared.registerPush(ask) }
    )
}

/// Starts the pushes at launch: asks APNs for the token (a build signed without push gets an error and
/// no token, and registers with no engine), and tells the registrar when the system's permission may
/// have changed. The alert switches are the engine's: changing one registers nothing again.
@MainActor
enum PushLaunch {
    private static var observers: [NSObjectProtocol] = []

    static func start() {
        UIApplication.shared.registerForRemoteNotifications()
        guard observers.isEmpty else { return }
        // The system's permission can only change outside the app.
        observers.append(NotificationCenter.default.addObserver(forName: UIApplication.didBecomeActiveNotification,
                                                                object: nil, queue: .main) { _ in
            Task { await PushRegistrar.shared.settingsChanged() }
        })
    }

    /// A background push of the relay: its `resolved` withdraws the alert it names. The rest is
    /// ignored. Returns once the alert is gone, so iOS keeps the app awake for it.
    nonisolated static func receive(_ userInfo: [AnyHashable: Any]) async -> UIBackgroundFetchResult {
        guard userInfo[PushMessage.payloadField] != nil else { return .noData }
        do {
            guard case .resolved(let resolved) = try PushMessage.read(userInfo, keys: PushKeychain()) else {
                return .noData
            }
            await EngineAlertPresenter.shared.withdraw(resolved.id, of: resolved.engineID)
            return .newData
        } catch {
            Logger.push.info("Push dropped: \(error.rawValue, privacy: .public)")
            return .noData
        }
    }
}
