// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import os

/// The reverse-DNS name every log and dispatch queue of the apps shares, so Console, Instruments and
/// the debugger group them under one name.
nonisolated enum DiagnosticNames {
    static let logSubsystem = "ai.koecode"

    /// A dispatch queue label under the apps' prefix: `queueLabel("audio-pipeline")` is
    /// `ai.koecode.audio-pipeline`.
    static func queueLabel(_ name: String) -> String {
        "\(logSubsystem).\(name)"
    }
}

extension Logger {
    private nonisolated static let subsystem = DiagnosticNames.logSubsystem

    // Shared Services
    nonisolated static let notifications = Logger(subsystem: subsystem, category: "Notifications")
    nonisolated static let audioCapture = Logger(subsystem: subsystem, category: "AudioCapture")
    nonisolated static let tts = Logger(subsystem: subsystem, category: "TTS")
    nonisolated static let asr = Logger(subsystem: subsystem, category: "ASR")
    nonisolated static let voiceServices = Logger(subsystem: subsystem, category: "VoiceServices")
    nonisolated static let feedbackSounds = Logger(subsystem: subsystem, category: "FeedbackSounds")
    nonisolated static let headphoneControl = Logger(subsystem: subsystem, category: "HeadphoneControl")
    nonisolated static let actionDispatcher = Logger(subsystem: subsystem, category: "ActionDispatcher")
    nonisolated static let cloudSettings = Logger(subsystem: subsystem, category: "CloudSettings")
    nonisolated static let pairing = Logger(subsystem: subsystem, category: "Pairing")
    nonisolated static let certificate = Logger(subsystem: subsystem, category: "Certificate")
    nonisolated static let gitDiff = Logger(subsystem: subsystem, category: "GitDiff")
    nonisolated static let push = Logger(subsystem: subsystem, category: "Push")
    /// The KoeCode account. Never the address, a code or the key.
    nonisolated static let account = Logger(subsystem: subsystem, category: "Account")
    nonisolated static let taskStore = Logger(subsystem: subsystem, category: "TaskStore")

    // FSM
    nonisolated static let voiceFSM = Logger(subsystem: subsystem, category: "VoiceFSM")

    // macOS Services
    nonisolated static let sessionVideoRecorder = Logger(subsystem: subsystem, category: "SessionVideoRecorder")
    nonisolated static let openPanels = Logger(subsystem: subsystem, category: "MacOpenPanels")
    nonisolated static let macServices = Logger(subsystem: subsystem, category: "MacServices")
    nonisolated static let agentDetector = Logger(subsystem: subsystem, category: "AgentDetector")
    nonisolated static let koeSession = Logger(subsystem: subsystem, category: "MacPanelResources")
    nonisolated static let mcpServers = Logger(subsystem: subsystem, category: "MCPServers")

    // iOS Services
    nonisolated static let iOSServices = Logger(subsystem: subsystem, category: "iOSServices")
    nonisolated static let liveActivity = Logger(subsystem: subsystem, category: "LiveActivity")
    nonisolated static let watchBridge = Logger(subsystem: subsystem, category: "WatchBridge")
    nonisolated static let liveVideoSource = Logger(subsystem: subsystem, category: "LiveVideoSource")
    nonisolated static let contentOverlay = Logger(subsystem: subsystem, category: "ContentOverlay")

    // watchOS
    nonisolated static let phoneLink = Logger(subsystem: subsystem, category: "PhoneLink")

    // Terminal
    nonisolated static let terminal = Logger(subsystem: subsystem, category: "Terminal")

    // Engine (KoeWire client core, Shared/Engine)
    nonisolated static let engine = Logger(subsystem: subsystem, category: "Engine")
    /// The Mac app's move from its own sessions to the engine's.
    nonisolated static let cutOver = Logger(subsystem: subsystem, category: "CutOver")

    // UI
    nonisolated static let ui = Logger(subsystem: subsystem, category: "UI")

    // Health (freezes, starvation, captures)
    nonisolated static let health = Logger(subsystem: subsystem, category: "Health")
}
