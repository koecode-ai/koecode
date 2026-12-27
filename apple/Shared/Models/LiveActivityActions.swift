// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Bridge between the widget's LiveActivityIntents and the app's ActionDispatcher.
// This file must be included in both targets: iOS and VoiceActivityWidgetExtension.

import Foundation

// MARK: - Bridge (Widget ↔ App)

/// The closures the widget's intents call. The app sets them in iOSServices.configureServices(), and
/// LiveActivityIntent.perform() runs in the app's process.
@MainActor
public enum LiveActivityActions {
    enum Control {
        case toggleMicrophone, skipTTS, cancelExecution
        case permission(requestId: String, granted: Bool)
    }

    static var onControl: ((Control, String) -> Void)?
}
