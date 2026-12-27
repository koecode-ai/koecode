// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Input events for the conversational voice FSM.
// The single entry point for state changes.
//
// CATEGORIES:
// ===========
// - User: explicit user actions
// - Services: callbacks from the audio/voice services
// - Agent: Claude/agent events

import Foundation

/// Input events of the voice conversation FSM.
public enum VoiceConversationEvent: Equatable, Sendable {

    // MARK: - User Events

    case userActivatedVoice

    case userDeactivatedVoice

    /// The mic's mute changed; `AppState` already holds the new value.
    case userToggledMute

    /// The speaker's mute changed; `AppState` already holds the new value.
    case userToggledSpeakerMute(muted: Bool)

    case userSkippedTTS

    /// The user said their answer to the permission `requestId`.
    case userRespondedPermission(granted: Bool, always: Bool, requestId: String?)

    /// The answer to the permission `requestId` already went out, such as from its card: voice moves on.
    case permissionAnswerSent(granted: Bool, requestId: String?)

    /// The user cancelled what was going on (Escape).
    case userCancelled

    // MARK: - Service Events

    /// The voice services (VAD, ASR) are loaded.
    case servicesReady

    case initializationFailed(error: String)

    case readyToneCompleted

    case speechStarted

    /// The VAD heard the silence that ends an utterance.
    case speechEnded(audioSamples: [Float])

    /// The speech heard since `speechStarted` was dropped (no words in it, or too short): no `speechEnded` will come.
    case speechDiscarded

    case transcriptionCompleted(text: String)

    case transcriptionFailed(error: String)

    /// Another app claimed the microphone, or the engine failed silently.
    case audioInterrupted

    case audioRecovered

    /// The audio will not come back by itself (retries exhausted, or another app holds the
    /// microphone), so no `audioRecovered` follows.
    case audioRecoveryFailed(reason: String)

    case ttsStartedSpeaking

    /// The speech sounded to its end.
    case ttsFinishedSpeaking

    /// The speech ended before its end: stopped, cut by the audio or not synthesized.
    case ttsCut

    /// The speech will not start.
    case ttsFailed(error: String)

    // MARK: - Agent Events

    case agentProcessingStarted

    /// The turn about to start was not opened by the user (a background task
    /// notification or a message from another session). Comes right before
    /// its `agentProcessingStarted`.
    case backgroundTurnStarted

    /// The user has been quiet long enough to read the held replies.
    case heldResponsesFlushDue

    case agentProcessingFinished
    case permissionCleared

    /// The pending question asks its part `part`, which the user has not heard: the one before was
    /// answered by voice, on its card or on another device, or its answer did not go.
    case questionPartChanged(part: Int)

    case agentRequestedPermission(tool: String, message: String?, allowAlways: Bool)

    /// The agent sent a reply to read aloud.
    case agentResponseReceived(text: String)

    case agentCompactingStarted

    case agentCompactingFinished

    case toolStarted(tool: String)

    case toolFinished(tool: String, toolUseId: String?)

    /// The user sent a prompt, typed or spoken.
    case userPromptSubmitted

    /// A prompt of the user's will never reach the agent: the engine refused it, or the
    /// device's outbox gave it up («No enviado»). No turn comes for it, so the wait ends.
    case promptNotSent

    // MARK: - System Events

    /// The agent's session started.
    case sessionReady

    /// The user moved to another session.
    case sessionSuspended

    /// The user came back to this session.
    case sessionResumed

    /// The agent's session ended. A new one may follow at once (`/clear`).
    case sessionEnded

    // MARK: - Properties

    public var category: EventCategory {
        switch self {
        case .userActivatedVoice, .userDeactivatedVoice, .userToggledMute,
             .userToggledSpeakerMute, .userSkippedTTS, .userRespondedPermission, .permissionAnswerSent, .userCancelled:
            return .user
        case .servicesReady, .initializationFailed, .readyToneCompleted,
             .speechStarted, .speechEnded, .speechDiscarded, .transcriptionCompleted, .transcriptionFailed,
             .audioInterrupted, .audioRecovered, .audioRecoveryFailed,
             .ttsStartedSpeaking, .ttsFinishedSpeaking, .ttsCut, .ttsFailed:
            return .services
        case .agentProcessingStarted, .agentProcessingFinished, .permissionCleared, .questionPartChanged, .agentRequestedPermission,
             .agentResponseReceived, .agentCompactingStarted, .agentCompactingFinished,
             .toolStarted, .toolFinished, .backgroundTurnStarted, .promptNotSent:
            return .agent
        case .heldResponsesFlushDue:
            return .services
        case .userPromptSubmitted:
            return .user
        case .sessionReady, .sessionSuspended, .sessionResumed, .sessionEnded:
            return .system
        }
    }

    /// Short name for logging.
    public var shortName: String {
        switch self {
        case .userActivatedVoice: return "user.activate"
        case .userDeactivatedVoice: return "user.deactivate"
        case .userToggledMute: return "user.toggleMute"
        case .userToggledSpeakerMute(let muted): return "user.speakerMute(\(muted))"
        case .userSkippedTTS: return "user.skipTTS"
        case .userRespondedPermission(let granted, let always, _):
            return "user.permission(\(granted ? (always ? "always" : "yes") : "no"))"
        case .permissionAnswerSent(let granted, _): return "user.permissionSent(\(granted ? "yes" : "no"))"
        case .userCancelled: return "user.cancel"

        case .servicesReady: return "svc.ready"
        case .initializationFailed: return "svc.initFailed"
        case .readyToneCompleted: return "svc.readyTone"
        case .speechStarted: return "svc.speechStart"
        case .speechEnded: return "svc.speechEnd"
        case .speechDiscarded: return "svc.speechDiscarded"
        case .transcriptionCompleted: return "svc.transcribed"
        case .transcriptionFailed: return "svc.transcribeFailed"
        case .audioInterrupted: return "svc.audioInterrupted"
        case .audioRecovered: return "svc.audioRecovered"
        case .audioRecoveryFailed: return "svc.audioRecoveryFailed"
        case .ttsStartedSpeaking: return "svc.ttsStart"
        case .ttsFinishedSpeaking: return "svc.ttsEnd"
        case .ttsCut: return "svc.ttsCut"
        case .ttsFailed: return "svc.ttsFailed"

        case .agentProcessingStarted: return "agent.procStart"
        case .backgroundTurnStarted: return "agent.backgroundTurn"
        case .heldResponsesFlushDue: return "svc.flushHeld"
        case .permissionCleared: return "agent.permissionCleared"
        case .questionPartChanged(let part): return "agent.questionPart(\(part))"
        case .agentProcessingFinished: return "agent.procEnd"
        case .agentRequestedPermission: return "agent.permission"
        case .agentResponseReceived: return "agent.response"
        case .agentCompactingStarted: return "agent.compactStart"
        case .agentCompactingFinished: return "agent.compactEnd"
        case .toolStarted(let tool): return "agent.tool(\(tool))"
        case .toolFinished(let tool, _): return "agent.toolEnd(\(tool))"
        case .userPromptSubmitted: return "user.promptSent"
        case .promptNotSent: return "agent.promptNotSent"

        case .sessionReady: return "sys.sessionReady"
        case .sessionSuspended: return "sys.sessionSuspend"
        case .sessionResumed: return "sys.sessionResume"
        case .sessionEnded: return "sys.sessionEnd"
        }
    }
}

// MARK: - Event Category

public enum EventCategory: String, Sendable {
    case user = "USER"
    case services = "SVC"
    case agent = "AGENT"
    case system = "SYS"
}

// MARK: - Equatable Conformance

extension VoiceConversationEvent {
    public static func == (lhs: VoiceConversationEvent, rhs: VoiceConversationEvent) -> Bool {
        switch (lhs, rhs) {
        case (.userActivatedVoice, .userActivatedVoice),
             (.userDeactivatedVoice, .userDeactivatedVoice),
             (.userToggledMute, .userToggledMute),
             (.userSkippedTTS, .userSkippedTTS),
             (.userCancelled, .userCancelled),
             (.servicesReady, .servicesReady),
             (.audioInterrupted, .audioInterrupted),
             (.audioRecovered, .audioRecovered),
             (.readyToneCompleted, .readyToneCompleted),
             (.speechStarted, .speechStarted),
             (.speechDiscarded, .speechDiscarded),
             (.ttsStartedSpeaking, .ttsStartedSpeaking),
             (.ttsFinishedSpeaking, .ttsFinishedSpeaking),
             (.ttsCut, .ttsCut),
             (.agentProcessingStarted, .agentProcessingStarted),
             (.backgroundTurnStarted, .backgroundTurnStarted),
             (.heldResponsesFlushDue, .heldResponsesFlushDue),
             (.permissionCleared, .permissionCleared),
             (.agentProcessingFinished, .agentProcessingFinished),
             (.agentCompactingStarted, .agentCompactingStarted),
             (.agentCompactingFinished, .agentCompactingFinished),
             (.toolFinished, .toolFinished),  // tool name and toolUseId ignored for Equatable matching
             (.userPromptSubmitted, .userPromptSubmitted),
             (.sessionReady, .sessionReady),
             (.sessionSuspended, .sessionSuspended),
             (.sessionResumed, .sessionResumed),
             (.sessionEnded, .sessionEnded):
            return true

        case (.userRespondedPermission(let g1, let a1, let r1), .userRespondedPermission(let g2, let a2, let r2)):
            return g1 == g2 && a1 == a2 && r1 == r2

        case (.permissionAnswerSent(let g1, let r1), .permissionAnswerSent(let g2, let r2)):
            return g1 == g2 && r1 == r2

        case (.questionPartChanged(let p1), .questionPartChanged(let p2)):
            return p1 == p2

        case (.userToggledSpeakerMute(let m1), .userToggledSpeakerMute(let m2)):
            return m1 == m2

        case (.initializationFailed(let e1), .initializationFailed(let e2)):
            return e1 == e2

        case (.audioRecoveryFailed(let r1), .audioRecoveryFailed(let r2)):
            return r1 == r2

        case (.speechEnded(let s1), .speechEnded(let s2)):
            return s1 == s2

        case (.transcriptionCompleted(let t1), .transcriptionCompleted(let t2)):
            return t1 == t2

        case (.transcriptionFailed(let e1), .transcriptionFailed(let e2)):
            return e1 == e2

        case (.ttsFailed(let e1), .ttsFailed(let e2)):
            return e1 == e2

        case (.agentRequestedPermission(let t1, let m1, let a1), .agentRequestedPermission(let t2, let m2, let a2)):
            return t1 == t2 && m1 == m2 && a1 == a2

        case (.agentResponseReceived(let t1), .agentResponseReceived(let t2)):
            return t1 == t2

        case (.toolStarted(let t1), .toolStarted(let t2)):
            return t1 == t2

        default:
            return false
        }
    }
}

// MARK: - Debugging

extension VoiceConversationEvent: CustomStringConvertible {
    public var description: String {
        shortName
    }
}

extension VoiceConversationEvent: CustomDebugStringConvertible {
    public var debugDescription: String {
        "[\(category.rawValue)] \(shortName)"
    }
}
