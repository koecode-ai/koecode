// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Context of the audio route FSM: what is not a lifecycle state but conditions transitions.

import Foundation

/// Mutable context of the audio route FSM.
public struct AudioRouteContext: Equatable, Sendable {

    /// Start retries already used (`AudioRouteTransitionTable.maxStartRetries` at most).
    public var retryCount: Int = 0

    /// The interruption ended with the app in the background, where starting the audio fails: the
    /// restart waits for `appBecameActive`.
    public var resumeOnForeground: Bool = false

    /// Until when Bluetooth must not be claimed again. Set when the Bluetooth route disappears from
    /// `availableInputs` (another device took it). Meanwhile, starts leave HFP out of the category
    /// and no preferred input is set. An explicit activation by the user clears it.
    public var reclaimCooldownUntil: Date?

    /// Bluetooth inputs already seen: what is not here has just arrived, and the last one wins.
    public var knownBluetoothInputUIDs: Set<String> = []

    /// Bluetooth ports of the route that was lost, during `settlingRouteLoss`: only a different
    /// port is a real takeover.
    public var bluetoothLeaverUIDs: Set<String> = []

    /// Play the ready tone on the next successful start: after a restart over Bluetooth, the user
    /// must hear that voice is back.
    public var pendingReadyTone: Bool = false

    /// Who asked for the start in progress: decides whether to notify the recovery and whether to
    /// arm the handoff check.
    public var startOrigin: AudioStartOrigin = .user

    /// The user's start has not captured anything yet. Whatever its route went through meanwhile, if it fails
    /// nothing starts again on its own: the error is on screen and voice is off.
    public var isUserStartPending: Bool = false

    /// Whether there was a capture (or a restart) when the suspension arrived: only then does the
    /// end of the interruption start it again.
    public var wasRecordingAtSuspension: Bool = false

    public init() {}

    public func isInReclaimCooldown(now: Date) -> Bool {
        guard let until = reclaimCooldownUntil else { return false }
        return now < until
    }
}
