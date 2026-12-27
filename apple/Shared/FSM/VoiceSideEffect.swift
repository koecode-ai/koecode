// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Side effects (actions) run as a result of FSM transitions.
// The FSM controller generates these effects and the adapter runs them.
//
// CATEGORIES:
// ===========
// - Services: start/stop services
// - VAD: Voice Activity Detection control
// - TTS: Text-to-Speech control
// - Feedback: tones and sounds
// - Agent: communication with Claude

import Foundation

/// Side effects produced by the FSM's transitions.
public enum VoiceSideEffect: Equatable, Sendable {

    // MARK: - Service Control

    case initializeServices

    /// Stops every service and frees its models.
    case stopAllServices

    /// Stops the services but keeps their models loaded.
    case pauseAllServices

    // MARK: - VAD Control

    /// Starts the capture with its VAD paused; `resumeVAD` opens it.
    case startVAD

    /// Stops processing the audio, which is still captured.
    case pauseVAD

    case resumeVAD

    /// Tunes the VAD for short answers.
    case configureVADForPermission

    case configureVADNormal

    // MARK: - ASR Control

    case transcribeAudio(samples: [Float])

    // MARK: - TTS Control

    case speakResponse(text: String)

    case speakPermissionPrompt(tool: String, allowAlways: Bool)

    case stopTTS

    // MARK: - Sound Feedback

    /// The tone that tells the user to speak.
    case playReadyTone

    case playSentTone

    case playToolTone

    case playErrorTone

    /// The reminder that the agent is still working.
    case playProcessingTone

    /// Watches for silence, to play the processing tone.
    case startProcessingFeedback

    case stopProcessingFeedback

    /// Restarts the count of silence.
    case markProcessingStarted

    /// A prompt went out. The adapter does nothing with it.
    case markMessageSent

    // MARK: - Status Messages

    case speakCompactingMessage
    case speakUnsentNotice

    // MARK: - Agent Communication

    case sendToAgent(text: String)

    /// Leaves the transcription in the session's text field: a request of the agent waits, and
    /// it cannot go now. An agent whose prompts are typed in its terminal has the
    /// permission's dialog there, which would take the text and its Enter for the answer.
    case keepDictation(text: String)

    /// Answers the permission `requestId`, the one the user heard.
    case sendPermissionResponse(granted: Bool, always: Bool, requestId: String?)

    /// Reads the transcription as an answer to the permission. The adapter interprets it and
    /// sends the FSM the matching event.
    case processPermissionTranscription(text: String)

    case cancelAgentOperation

    // MARK: - UI and Status

    case notifyLiveActivity(state: String, message: String?)

    /// Reports an error. The adapter only logs it.
    case showError(message: String)

    // MARK: - Properties

    public var category: SideEffectCategory {
        switch self {
        case .initializeServices, .stopAllServices, .pauseAllServices:
            return .services
        case .startVAD, .pauseVAD, .resumeVAD, .configureVADForPermission, .configureVADNormal:
            return .vad
        case .transcribeAudio:
            return .asr
        case .speakResponse, .speakPermissionPrompt, .stopTTS:
            return .tts
        case .playReadyTone, .playSentTone, .playToolTone, .playErrorTone,
             .playProcessingTone, .startProcessingFeedback, .stopProcessingFeedback,
             .markProcessingStarted, .markMessageSent:
            return .feedback
        case .speakCompactingMessage, .speakUnsentNotice:
            return .tts
        case .sendToAgent, .keepDictation, .sendPermissionResponse, .processPermissionTranscription, .cancelAgentOperation:
            return .agent
        case .notifyLiveActivity, .showError:
            return .ui
        }
    }

    /// Whether the effect may take a while.
    public var isAsync: Bool {
        switch self {
        case .initializeServices, .transcribeAudio, .speakResponse,
             .speakPermissionPrompt, .playReadyTone:
            return true
        default:
            return false
        }
    }

    /// Short name for logging.
    public var shortName: String {
        switch self {
        case .initializeServices: return "initServices"
        case .stopAllServices: return "stopAll"
        case .pauseAllServices: return "pauseAll"
        case .startVAD: return "startVAD"
        case .pauseVAD: return "pauseVAD"
        case .resumeVAD: return "resumeVAD"
        case .configureVADForPermission: return "vadPermission"
        case .configureVADNormal: return "vadNormal"
        case .transcribeAudio: return "transcribe"
        case .speakResponse: return "speak"
        case .speakPermissionPrompt: return "speakPermission"
        case .stopTTS: return "stopTTS"
        case .playReadyTone: return "readyTone"
        case .playSentTone: return "sentTone"
        case .playToolTone: return "toolTone"
        case .playErrorTone: return "errorTone"
        case .playProcessingTone: return "processingTone"
        case .startProcessingFeedback: return "startProcFeedback"
        case .stopProcessingFeedback: return "stopProcFeedback"
        case .markProcessingStarted: return "markProcessing"
        case .markMessageSent: return "markSent"
        case .speakUnsentNotice: return "speakUnsent"
        case .speakCompactingMessage: return "speakCompacting"
        case .sendToAgent: return "sendAgent"
        case .keepDictation: return "keepDictation"
        case .sendPermissionResponse: return "permissionResp"
        case .processPermissionTranscription: return "processPermTrans"
        case .cancelAgentOperation: return "cancelAgent"
        case .notifyLiveActivity: return "liveActivity"
        case .showError: return "showError"
        }
    }
}

// MARK: - Side Effect Category

public enum SideEffectCategory: String, Sendable {
    case services = "SVC"
    case vad = "VAD"
    case asr = "ASR"
    case tts = "TTS"
    case feedback = "AUDIO"
    case agent = "AGENT"
    case ui = "UI"
}

// MARK: - Equatable Conformance

extension VoiceSideEffect {
    public static func == (lhs: VoiceSideEffect, rhs: VoiceSideEffect) -> Bool {
        switch (lhs, rhs) {
        case (.initializeServices, .initializeServices),
             (.stopAllServices, .stopAllServices),
             (.pauseAllServices, .pauseAllServices),
             (.startVAD, .startVAD),
             (.pauseVAD, .pauseVAD),
             (.resumeVAD, .resumeVAD),
             (.configureVADForPermission, .configureVADForPermission),
             (.configureVADNormal, .configureVADNormal),
             (.stopTTS, .stopTTS),
             (.playReadyTone, .playReadyTone),
             (.playSentTone, .playSentTone),
             (.playToolTone, .playToolTone),
             (.playErrorTone, .playErrorTone),
             (.playProcessingTone, .playProcessingTone),
             (.startProcessingFeedback, .startProcessingFeedback),
             (.stopProcessingFeedback, .stopProcessingFeedback),
             (.markProcessingStarted, .markProcessingStarted),
             (.markMessageSent, .markMessageSent),
             (.speakCompactingMessage, .speakCompactingMessage),
             (.speakUnsentNotice, .speakUnsentNotice),
             (.cancelAgentOperation, .cancelAgentOperation):
            return true

        case (.transcribeAudio(let s1), .transcribeAudio(let s2)):
            return s1 == s2

        case (.speakResponse(let t1), .speakResponse(let t2)):
            return t1 == t2

        case (.speakPermissionPrompt(let t1, let a1), .speakPermissionPrompt(let t2, let a2)):
            return t1 == t2 && a1 == a2

        case (.sendToAgent(let t1), .sendToAgent(let t2)):
            return t1 == t2

        case (.keepDictation(let t1), .keepDictation(let t2)):
            return t1 == t2

        case (.sendPermissionResponse(let g1, let a1, let r1), .sendPermissionResponse(let g2, let a2, let r2)):
            return g1 == g2 && a1 == a2 && r1 == r2

        case (.processPermissionTranscription(let t1), .processPermissionTranscription(let t2)):
            return t1 == t2

        case (.notifyLiveActivity(let s1, let m1), .notifyLiveActivity(let s2, let m2)):
            return s1 == s2 && m1 == m2

        case (.showError(let m1), .showError(let m2)):
            return m1 == m2

        default:
            return false
        }
    }
}

// MARK: - Debugging

extension VoiceSideEffect: CustomStringConvertible {
    public var description: String {
        shortName
    }
}

extension VoiceSideEffect: CustomDebugStringConvertible {
    public var debugDescription: String {
        "[\(category.rawValue)] \(shortName)"
    }
}
