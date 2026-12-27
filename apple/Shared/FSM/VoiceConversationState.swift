// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// States of the finite state machine (FSM) for voice control. Centralizes every possible state of
// the conversational voice system.
//
// STATES:
// =======
// - inactive: System off
// - initializing: Loading services (VAD, ASR, TTS)
// - listeningReady: VAD active, waiting for the user to speak
// - capturing: User speaking, capturing audio
// - transcribing: Converting audio to text
// - waitingForAgent: Claude processing the message
// - speaking: TTS playing the response
// - awaitingPermission: Waiting for a permission answer (yes/no/always)
// - error: Recoverable error
//
// NOTE: Microphone mute is a context flag (isMicMuted), not a state.

import Foundation

/// States of the voice conversation FSM.
public enum VoiceConversationState: String, Equatable, Sendable, CaseIterable {

    // MARK: - Base States

    /// VAD: off, TTS: off
    case inactive

    /// Loading the voice services, then playing the ready tone.
    /// VAD: loading or paused, TTS: idle
    case initializing

    /// Waiting for the user to speak.
    /// VAD: active, TTS: idle
    case listeningReady

    /// The user is speaking.
    /// VAD: detecting, TTS: idle
    case capturing

    /// Turning the audio into text (ASR).
    /// VAD: paused, TTS: idle
    case transcribing

    /// VAD: paused, TTS: idle
    case waitingForAgent

    /// The TTS is reading aloud.
    /// VAD: paused, TTS: speaking
    case speaking

    // MARK: - Special States

    /// Waiting for a spoken answer to a permission (yes/no/always).
    /// VAD: tuned for short answers, TTS: may speak
    case awaitingPermission

    /// Recoverable: activating voice again retries.
    /// VAD: off, TTS: may speak
    case error

    // MARK: - Computed Properties

    public var isVADActive: Bool {
        switch self {
        case .listeningReady, .capturing, .awaitingPermission:
            return true
        default:
            return false
        }
    }

    /// Whether the audio is captured but the VAD does not process it.
    public var isVADPaused: Bool {
        switch self {
        case .initializing, .transcribing, .waitingForAgent, .speaking:
            return true
        default:
            return false
        }
    }

    public var canTTSSpeak: Bool {
        switch self {
        case .speaking, .awaitingPermission, .error:
            return true
        default:
            return false
        }
    }

    /// Whether voice is on and working.
    public var isActive: Bool {
        switch self {
        case .inactive, .error:
            return false
        case .initializing, .listeningReady, .capturing, .transcribing,
             .waitingForAgent, .speaking, .awaitingPermission:
            return true
        }
    }

    public var canReceiveUserInput: Bool {
        switch self {
        case .listeningReady, .capturing, .awaitingPermission:
            return true
        default:
            return false
        }
    }

    /// Whether the system is busy and speech cannot interrupt it.
    public var isProcessing: Bool {
        switch self {
        case .initializing, .transcribing, .waitingForAgent:
            return true
        default:
            return false
        }
    }

    /// Name for the debug views.
    public var displayName: String {
        switch self {
        case .inactive: return "Inactivo"
        case .initializing: return "Inicializando"
        case .listeningReady: return "Escuchando"
        case .capturing: return "Capturando"
        case .transcribing: return "Transcribiendo"
        case .waitingForAgent: return "Esperando Claude"
        case .speaking: return "Hablando"
        case .awaitingPermission: return "Esperando Permiso"
        case .error: return "Error"
        }
    }

}

// MARK: - Debugging

extension VoiceConversationState: CustomStringConvertible {
    public var description: String {
        rawValue
    }
}

extension VoiceConversationState: CustomDebugStringConvertible {
    public var debugDescription: String {
        "VoiceConversationState.\(rawValue) [VAD: \(isVADActive ? "active" : (isVADPaused ? "paused" : "off")), TTS: \(canTTSSpeak ? "can speak" : "idle")]"
    }
}
