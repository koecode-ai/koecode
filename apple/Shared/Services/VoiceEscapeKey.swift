// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// What a hardware keyboard's Escape does to the voice conversation, the same
/// on the Mac, the iPad and the iPhone.
///
/// - While Koe reads aloud, it skips the reading; while the microphone
///   captures, it cancels the capture. The key stays here: the view with the
///   keyboard (the terminal, the editor, the chat's field) does not get it.
/// - During the user's turn, it cancels the turn (through the engine, as the
///   chat's stop does). The key goes on to the view with the keyboard as well.
/// - While a permission waits, it shows it denied at once; the denial itself is
///   the agent reading the key, in its terminal. So only where the key reaches
///   the agent: on the Mac, whose terminal is the agent's own. On the iPad and
///   the iPhone the key reaches the agent only from the terminal, which sends
///   it on by itself.
/// - Otherwise it is not the voice's: the view with the keyboard gets it.
public enum VoiceEscapeKey: Equatable, Sendable {
    case skipReading
    case cancelCapture
    case denyPermission(sessionId: UUID)
    case cancelTurn(sessionId: UUID)

    /// What Escape does in `state`, or nil when it is not the voice's.
    /// `isBackgroundTurn`: the turn the engine opened, which is not the user's to stop.
    public static func action(in state: VoiceConversationState, activeSessionId: UUID?,
                              isBackgroundTurn: (UUID) -> Bool) -> VoiceEscapeKey? {
        switch state {
        case .speaking:
            return .skipReading
        case .capturing:
            return .cancelCapture
        case .awaitingPermission:
            return activeSessionId.map { .denyPermission(sessionId: $0) }
        case .waitingForAgent:
            guard let activeSessionId, !isBackgroundTurn(activeSessionId) else { return nil }
            return .cancelTurn(sessionId: activeSessionId)
        default:
            return nil
        }
    }

    /// Whether it is done only for the agent to read the key itself (the
    /// permission's denial).
    public var needsKeyAtAgent: Bool {
        if case .denyPermission = self { return true }
        return false
    }

    /// Whether the key stays here, out of the view with the keyboard.
    public var keepsKey: Bool {
        switch self {
        case .skipReading, .cancelCapture: return true
        case .denyPermission, .cancelTurn: return false
        }
    }
}

@MainActor
extension ActionDispatcher {
    /// What Escape does now (`VoiceEscapeKey`), or nil when it is not the voice's.
    public var voiceEscapeKey: VoiceEscapeKey? {
        guard let controller = activeVoiceController else { return nil }
        return VoiceEscapeKey.action(in: controller.state, activeSessionId: state.activeSessionId,
                                     isBackgroundTurn: { self.isBackgroundTurn($0) })
    }

    /// Does what Escape does now. `keyReachesAgent`: the key goes on to the
    /// agent's terminal when it is not kept (the Mac). Returns whether the key
    /// stays here: false when it is not the voice's or goes on to the view
    /// with the keyboard.
    @discardableResult
    public func handleVoiceEscapeKey(keyReachesAgent: Bool) -> Bool {
        guard let action = voiceEscapeKey, keyReachesAgent || !action.needsKeyAtAgent else { return false }
        switch action {
        case .skipReading:
            activeVoiceController?.skipTTS()
        case .cancelCapture:
            activeVoiceController?.send(.userCancelled)
        case .denyPermission(let sessionId):
            guard let requestId = state.sessions[sessionId]?.pendingPermissionRequestId else { break }
            processEvent(.permissionResponded(sessionId: sessionId, requestId: requestId, granted: false, always: false))
        case .cancelTurn(let sessionId):
            processEvent(.userCancelled(sessionId: sessionId))
        }
        return action.keepsKey
    }
}
