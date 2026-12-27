// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// States of the audio route FSM: the capture lifecycle inside SharedAudioCapture (session, engine,
// restarts, Bluetooth).

import Foundation

public enum AudioSuspensionCause: String, Equatable, Sendable {
    /// AVAudioSession interruption (a call, Siri, another app with priority).
    case interruption
    /// macOS: system sleep or fast user switching.
    case systemSleep
}

/// Why the capture failed. Only the user can activate it again.
public enum AudioFailureReason: String, Equatable, Sendable {
    /// Another app holds the microphone exclusively (FaceTime, hog mode).
    case micHeldByOtherApp
    /// The start failed: a user's start at once, a restart after its retries.
    case retriesExhausted
    /// The microphone permission was revoked with voice on.
    case permissionRevoked
}

/// States of the audio route FSM.
public enum AudioRouteState: Equatable, Sendable {

    /// Voice off, session inactive.
    case idle

    /// Start in flight (configure the session and bring the engine up, asynchronously). Absorbs the
    /// route events that arrive meanwhile.
    case starting

    /// Engine running, tap alive.
    case capturing

    /// Teardown and retries in progress.
    case restarting

    /// Frozen by an interruption or by system sleep. Events from the engine and the watchdog are
    /// dropped.
    case suspended(cause: AudioSuspensionCause)

    /// Window after losing the Bluetooth route (`AudioRouteTimer.settle`). It freezes the restarts
    /// until the cascade of disconnections settles and it is clear whether another device took the
    /// headphones (cooldown), another Bluetooth device took over or the user took them off.
    case settlingRouteLoss

    /// Terminal failure: only the user can activate it again.
    case failed(reason: AudioFailureReason)

    // MARK: - Computed Properties

    /// Whether the capture is alive or trying to be.
    public var isActive: Bool {
        switch self {
        case .idle, .failed:
            return false
        case .starting, .capturing, .restarting, .suspended, .settlingRouteLoss:
            return true
        }
    }

    /// Whether restarts are frozen.
    public var isFrozen: Bool {
        switch self {
        case .suspended, .settlingRouteLoss:
            return true
        default:
            return false
        }
    }
}

// MARK: - Debugging

extension AudioRouteState: CustomStringConvertible {
    public var description: String {
        switch self {
        case .idle: return "idle"
        case .starting: return "starting"
        case .capturing: return "capturing"
        case .restarting: return "restarting"
        case .suspended(let cause): return "suspended(\(cause.rawValue))"
        case .settlingRouteLoss: return "settlingRouteLoss"
        case .failed(let reason): return "failed(\(reason.rawValue))"
        }
    }
}
