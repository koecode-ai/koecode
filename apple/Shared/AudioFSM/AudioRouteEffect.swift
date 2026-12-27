// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Side effects of the audio route FSM. SharedAudioCapture (the executor) runs them, except the
// internal timer/cooldown ones, which the controller resolves itself.

import Foundation

/// Which input to prefer when moving the route.
public enum AudioInputSelection: Equatable, Sendable {
    /// The port that just arrived. The last one wins: on getting into the car, the car captures the
    /// voice even with the AirPods still on.
    case port(uid: String)
    case firstAvailableBluetooth
    /// Clear the preference: iOS decides the route.
    case none
}

/// Timers owned by the controller. Every armed timer is cancelled on leaving the state that armed
/// it, so none can fire late.
public enum AudioRouteTimer: Equatable, Sendable {
    /// Groups a cascade of route changes into one restart: each restart is a cycle of the HFP link.
    case coalesce
    /// Lets the loss of a Bluetooth route settle before deciding between another device taking it
    /// and a takeover.
    case settle
    /// Retries the start. Attempt 0 is the start that follows the teardown.
    case retry(attempt: Int)
    /// Covers the race of the handoff: the capture may start on the speaker before the other device
    /// releases the headphones.
    case btHandoffCheck

    public var delay: TimeInterval {
        switch self {
        case .coalesce: return 1.0
        case .settle: return 2.5
        case .retry(let attempt): return attempt == 0 ? 0.5 : TimeInterval(attempt)
        case .btHandoffCheck: return 3.0
        }
    }

    /// Key for replacing and cancelling: arming `.retry(2)` replaces `.retry(1)`.
    public var kindKey: String {
        switch self {
        case .coalesce: return "coalesce"
        case .settle: return "settle"
        case .retry: return "retry"
        case .btHandoffCheck: return "btHandoffCheck"
        }
    }
}

/// Failure message for the user. The FSM does not touch L10n: the executor maps each case to its
/// localized string when it calls `onAudioRecoveryFailed`.
public enum AudioRouteFailureMessage: String, Equatable, Sendable {
    case micInUseByOtherApp
    case audioRecoveryFailed
    case micPermissionRevoked
}

/// Side effects of the audio route FSM.
public enum AudioRouteEffect: Equatable, Sendable {

    // MARK: - Session and Engine

    /// Configure and activate the session and bring the engine up. With `allowBluetooth: false`
    /// (reclaim cooldown) the category leaves HFP out: every `setActive(true)` that allows HFP counts
    /// as a high-priority claim and would take the headphones back. Completes with `startSucceeded`
    /// or `startFailed`.
    case startCapture(allowBluetooth: Bool)

    /// Stop and take down the engine on the serial queue. Completes with `teardownCompleted`.
    case teardownEngine

    /// `setActive(false)` on the session. Does nothing on macOS.
    case deactivateSession

    /// Free the capture's resources other than the engine: watchdog, pending transcription (it would
    /// become a phantom message) and macOS listeners. Only on terminal failures: a restart keeps the
    /// watchdog.
    case releaseCaptureResources

    case setPreferredInput(AudioInputSelection)

    /// Set `knownBluetoothInputUIDs` from `availableInputs`: what is already present does not count
    /// as just arrived.
    case snapshotBluetoothInputs

    // MARK: - Timers and Cooldown (resolved by the controller)

    case armTimer(AudioRouteTimer)
    case armReclaimCooldown
    case clearReclaimCooldown

    // MARK: - Outward (SharedAudioCapture's public callbacks)

    case notifyInterrupted
    case notifyRecovered
    case notifyRecoveryFailed(AudioRouteFailureMessage)
    case notifyHeadphonesLost
    case playReadyTone

    // MARK: - Debugging

    public var shortName: String {
        switch self {
        case .startCapture(let bt): return "startCapture(bt:\(bt))"
        case .teardownEngine: return "teardownEngine"
        case .deactivateSession: return "deactivateSession"
        case .releaseCaptureResources: return "releaseCaptureResources"
        case .setPreferredInput(let sel): return "setPreferredInput(\(sel))"
        case .snapshotBluetoothInputs: return "snapshotBluetoothInputs"
        case .armTimer(let timer): return "armTimer(\(timer.kindKey))"
        case .armReclaimCooldown: return "armReclaimCooldown"
        case .clearReclaimCooldown: return "clearReclaimCooldown"
        case .notifyInterrupted: return "notifyInterrupted"
        case .notifyRecovered: return "notifyRecovered"
        case .notifyRecoveryFailed(let msg): return "notifyRecoveryFailed(\(msg.rawValue))"
        case .notifyHeadphonesLost: return "notifyHeadphonesLost"
        case .playReadyTone: return "playReadyTone"
        }
    }
}
