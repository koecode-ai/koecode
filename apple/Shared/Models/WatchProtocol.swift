// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Common vocabulary between the Apple Watch and the iPhone (WatchConnectivity).
// The watch is a remote button panel: it sends WatchCommand and receives WatchStateSnapshot.

import Foundation

/// The commands the watch sends to the iPhone.
public enum WatchCommand: String, Codable, Sendable {
    case skipTTS
    case toggleMicrophone
    case toggleVoiceMode
    case cancelExecution
    case selectSession
    /// Clears the session's context.
    case clearSession
    case requestState
}

/// The keys of the dictionaries that travel over WCSession.
nonisolated public enum WatchMessageKey {
    public static let command = "cmd"
    public static let sessionId = "sessionId"
    public static let state = "state"
    public static let alert = "alert"
}

/// What the iPhone answers to a command it could not run. The watch shows it, since the user is
/// looking at the watch and not at the iPhone.
public enum WatchAlert: String, Codable, Sendable {
    /// iOS does not let an app in the background start the microphone.
    case voiceNeedsForeground
}

/// A simpler `VoiceConversationState`, to show on the watch.
public enum WatchVoicePhase: String, Codable, Sendable {
    case inactive
    case starting
    case listening
    case processing
    case speaking
    case permission
    case error
}

/// A session in short, for the watch's list.
public struct WatchSessionInfo: Codable, Sendable, Equatable, Identifiable {
    public let id: UUID
    public let name: String
    public let isRunning: Bool
    public let isProcessing: Bool
    public let isWaitingPermission: Bool
    /// The session's project, repeated here so the watch can group by it. `projectIcon` is an SF
    /// Symbol's name: custom images do not travel to the watch, which shows a folder instead.
    public let projectName: String?
    public let projectColor: String?
    public let projectIcon: String?

    public init(
        id: UUID,
        name: String,
        isRunning: Bool,
        isProcessing: Bool,
        isWaitingPermission: Bool,
        projectName: String? = nil,
        projectColor: String? = nil,
        projectIcon: String? = nil
    ) {
        self.id = id
        self.name = name
        self.isRunning = isRunning
        self.isProcessing = isProcessing
        self.isWaitingPermission = isWaitingPermission
        self.projectName = projectName
        self.projectColor = projectColor
        self.projectIcon = projectIcon
    }
}

/// The state the iPhone pushes to the watch (JSON under `WatchMessageKey.state`).
public struct WatchStateSnapshot: Codable, Sendable, Equatable {
    public var phoneConnectedToMac: Bool
    public var macName: String?
    public var voicePhase: WatchVoicePhase
    public var isMicMuted: Bool
    public var activeSessionId: UUID?
    public var sessions: [WatchSessionInfo]
    /// The iPhone's filter for active sessions only, so the watch shows the same list. Optional, to
    /// decode the contexts that earlier versions of the iPhone app left stored.
    public var activeSessionsOnly: Bool?

    public init(
        phoneConnectedToMac: Bool,
        macName: String?,
        voicePhase: WatchVoicePhase,
        isMicMuted: Bool,
        activeSessionId: UUID?,
        sessions: [WatchSessionInfo],
        activeSessionsOnly: Bool? = nil
    ) {
        self.phoneConnectedToMac = phoneConnectedToMac
        self.macName = macName
        self.voicePhase = voicePhase
        self.isMicMuted = isMicMuted
        self.activeSessionId = activeSessionId
        self.sessions = sessions
        self.activeSessionsOnly = activeSessionsOnly
    }

    public var activeSession: WatchSessionInfo? {
        guard let activeSessionId else { return nil }
        return sessions.first { $0.id == activeSessionId }
    }

    /// The sessions left by the iPhone's filter for active sessions only.
    public var visibleSessions: [WatchSessionInfo] {
        (activeSessionsOnly ?? false) ? sessions.filter(\.isRunning) : sessions
    }

    /// The running sessions in the iPhone's order: the watch swipes through them as the iPhone does.
    public var runningSessions: [WatchSessionInfo] {
        sessions.filter(\.isRunning)
    }

    /// The visible sessions in the order the watch's list draws them: by project, in order of first
    /// appearance, with the sessions of no project at the end.
    public var orderedVisibleSessions: [WatchSessionInfo] {
        var order: [String] = []
        var byKey: [String: [WatchSessionInfo]] = [:]
        for session in visibleSessions {
            let key = session.projectName ?? ""
            if byKey[key] == nil { order.append(key) }
            byKey[key, default: []].append(session)
        }
        if let index = order.firstIndex(of: ""), order.count > 1 {
            order.remove(at: index)
            order.append("")
        }
        return order.flatMap { byKey[$0] ?? [] }
    }
}
