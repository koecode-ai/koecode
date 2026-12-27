// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Intents for the interactive buttons in the Dynamic Island and on the Lock Screen.
// Let the user skip TTS and answer permissions without opening the app.
//
// ARCHITECTURE:
// LiveActivityIntent.perform() always runs in the app's process, not in the
// widget extension. LiveActivityActions (in Shared/Models/) acts as a bridge:
// the app sets up the closures at launch, and the intents invoke them.
//
// This file must be included in both targets: iOS and VoiceActivityWidgetExtension.
//
// On a locked iPhone, iOS waits for authentication before running a third-party
// Live Activity button. The intent's authenticationPolicy cannot override that.
// See WidgetKit, “Adding interactivity to widgets and Live Activities”.
// https://developer.apple.com/documentation/widgetkit/adding-interactivity-to-widgets-and-live-activities

#if os(iOS)
import AppIntents

// MARK: - Toggle Microphone Intent

struct ToggleMicrophoneIntent: LiveActivityIntent {
    static var title: LocalizedStringResource = "Toggle Microphone"
    static let authenticationPolicy: IntentAuthenticationPolicy = .alwaysAllowed

    init() {}

    init(sessionId: String) { self.sessionId = sessionId }

    @Parameter(title: "Session")
    var sessionId: String

    @MainActor
    func perform() async throws -> some IntentResult {
        LiveActivityActions.onControl?(.toggleMicrophone, sessionId)
        return .result()
    }
}

// MARK: - Skip TTS Intent

struct SkipTTSIntent: LiveActivityIntent {
    static var title: LocalizedStringResource = "Skip TTS"
    static let authenticationPolicy: IntentAuthenticationPolicy = .alwaysAllowed

    init() {}

    init(sessionId: String) { self.sessionId = sessionId }

    @Parameter(title: "Session")
    var sessionId: String

    @MainActor
    func perform() async throws -> some IntentResult {
        LiveActivityActions.onControl?(.skipTTS, sessionId)
        return .result()
    }
}

// MARK: - Cancel Execution Intent

struct CancelExecutionIntent: LiveActivityIntent {
    static var title: LocalizedStringResource = "Cancel Execution"
    static let authenticationPolicy: IntentAuthenticationPolicy = .alwaysAllowed

    init() {}

    init(sessionId: String) { self.sessionId = sessionId }

    @Parameter(title: "Session")
    var sessionId: String

    @MainActor
    func perform() async throws -> some IntentResult {
        LiveActivityActions.onControl?(.cancelExecution, sessionId)
        return .result()
    }
}

// MARK: - Allow Permission Intent

struct AllowPermissionIntent: LiveActivityIntent {
    static var title: LocalizedStringResource = "Allow Permission"
    static let authenticationPolicy: IntentAuthenticationPolicy = .alwaysAllowed

    /// The request the activity showed with the button (`ContentState.permissionRequestId`).
    @Parameter(title: "Request")
    var requestId: String

    init() {}

    init(sessionId: String, requestId: String) {
        self.sessionId = sessionId
        self.requestId = requestId
    }

    @Parameter(title: "Session")
    var sessionId: String

    @MainActor
    func perform() async throws -> some IntentResult {
        LiveActivityActions.onControl?(.permission(requestId: requestId, granted: true), sessionId)
        return .result()
    }
}

// MARK: - Deny Permission Intent

struct DenyPermissionIntent: LiveActivityIntent {
    static var title: LocalizedStringResource = "Deny Permission"
    static let authenticationPolicy: IntentAuthenticationPolicy = .alwaysAllowed

    /// The request the activity showed with the button (`ContentState.permissionRequestId`).
    @Parameter(title: "Request")
    var requestId: String

    init() {}

    init(sessionId: String, requestId: String) {
        self.sessionId = sessionId
        self.requestId = requestId
    }

    @Parameter(title: "Session")
    var sessionId: String

    @MainActor
    func perform() async throws -> some IntentResult {
        LiveActivityActions.onControl?(.permission(requestId: requestId, granted: false), sessionId)
        return .result()
    }
}

#endif
