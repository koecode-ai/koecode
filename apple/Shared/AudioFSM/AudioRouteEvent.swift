// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Events of the audio route FSM. SharedAudioCapture's notification handlers stay as translators:
// they parse the system notification and send ONE event; all decisions live in the table.

import Foundation

public enum AudioStartOrigin: String, Equatable, Sendable {
    /// Explicit activation by the user. It cancels the Bluetooth reclaim cooldown (asking for voice
    /// here makes claiming the headphones legitimate again) and arms the handoff check.
    case user
    /// Internal restart (route change, watchdog). It respects the cooldown and does not arm the
    /// handoff check, which would take the headphones back from the other device in a loop.
    case internalRestart
}

public enum AudioInterruptionCause: String, Equatable, Sendable {
    /// A call, Siri or another app. The system may never send its `.ended`; `appBecameActive`
    /// rescues that case.
    case call
    /// iOS 17+: the route was taken away (automatic switching). It sends no `.ended`.
    case routeDisconnected
}

/// What the settling window finds after losing the Bluetooth route. Computed when the timer
/// fires, not when it is armed: `availableInputs` is reliable only by then.
public struct BluetoothSettleOutcome: Equatable, Sendable {
    /// Some Bluetooth input remains in `availableInputs`.
    public let remainingBluetooth: Bool
    /// A Bluetooth input other than the ones that left remains: a real takeover, such as the car's
    /// when the AirPods are put away inside it.
    public let hasTakeover: Bool
    /// The `stopVoiceOnHeadphonesLoss` setting is on and someone listens for it: with no takeover,
    /// voice turns off instead of moving to the speaker.
    public let stopVoicePreferred: Bool

    public init(remainingBluetooth: Bool, hasTakeover: Bool, stopVoicePreferred: Bool) {
        self.remainingBluetooth = remainingBluetooth
        self.hasTakeover = hasTakeover
        self.stopVoicePreferred = stopVoicePreferred
    }
}

/// Events of the audio route FSM.
public enum AudioRouteEvent: Equatable, Sendable {

    // MARK: - User

    case startRequested(origin: AudioStartOrigin)
    case stopRequested

    // MARK: - System (iOS)

    /// `.newDeviceAvailable` route change. `justArrivedUID` is the Bluetooth input missing from the
    /// previous snapshot (the last one wins); `snapshotUIDs` is the current set, which updates the
    /// context even when the event is absorbed.
    case routeNewDeviceAvailable(justArrivedUID: String?, snapshotUIDs: Set<String>)

    /// `.oldDeviceUnavailable` or `.override` route change. `bluetoothLeaverUIDs` are the Bluetooth
    /// ports of the lost route (empty without Bluetooth). `snapshotUIDs` are the Bluetooth inputs
    /// available now: without updating the context here, a device that left would still be known and
    /// would not count as just arrived when it comes back.
    case routeDeviceLost(bluetoothLeaverUIDs: Set<String>, snapshotUIDs: Set<String>)

    case interruptionBegan(cause: AudioInterruptionCause)
    case interruptionEnded(shouldResume: Bool, appActive: Bool)
    case appBecameActive
    case mediaServicesReset
    case engineConfigChanged(engineRunning: Bool)

    // MARK: - System (macOS)

    /// The default input device changed (HAL listener).
    case inputDeviceChanged
    /// `DeviceIsAlive` reported a dead device.
    case inputDeviceDied
    /// The nominal sample rate changed under the engine.
    case sampleRateChanged
    case systemWillSleep
    case systemDidWake

    // MARK: - Internal (executor and timers)

    case startSucceeded(routeHasBluetooth: Bool)
    case startFailed(micHeld: Bool)
    case teardownCompleted
    case coalesceTimerFired
    case settleTimerFired(outcome: BluetoothSettleOutcome)
    case retryTimerFired
    case btHandoffCheckFired(idleBluetoothAvailable: Bool)
    case watchdogTapStale
    /// The microphone permission was revoked during the capture. The system sends no notification:
    /// the watchdog finds out from absolute silence. Silence with the permission in place sends no
    /// event, since it cannot be told from a legitimate one (muted, lid closed).
    case micPermissionRevoked

    // MARK: - Debugging

    public var shortName: String {
        switch self {
        case .startRequested(let origin): return "startRequested(\(origin.rawValue))"
        case .stopRequested: return "stopRequested"
        case .routeNewDeviceAvailable(let uid, _): return "routeNewDevice(\(uid ?? "none"))"
        case .routeDeviceLost(let leavers, _): return "routeDeviceLost(bt:\(leavers.count))"
        case .interruptionBegan(let cause): return "interruptionBegan(\(cause.rawValue))"
        case .interruptionEnded(let resume, let active): return "interruptionEnded(resume:\(resume),active:\(active))"
        case .appBecameActive: return "appBecameActive"
        case .mediaServicesReset: return "mediaServicesReset"
        case .engineConfigChanged(let running): return "engineConfigChanged(running:\(running))"
        case .inputDeviceChanged: return "inputDeviceChanged"
        case .inputDeviceDied: return "inputDeviceDied"
        case .sampleRateChanged: return "sampleRateChanged"
        case .systemWillSleep: return "systemWillSleep"
        case .systemDidWake: return "systemDidWake"
        case .startSucceeded(let bt): return "startSucceeded(bt:\(bt))"
        case .startFailed(let held): return "startFailed(micHeld:\(held))"
        case .teardownCompleted: return "teardownCompleted"
        case .coalesceTimerFired: return "coalesceTimerFired"
        case .settleTimerFired: return "settleTimerFired"
        case .retryTimerFired: return "retryTimerFired"
        case .btHandoffCheckFired(let idle): return "btHandoffCheckFired(idle:\(idle))"
        case .watchdogTapStale: return "watchdogTapStale"
        case .micPermissionRevoked: return "micPermissionRevoked"
        }
    }
}
