// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Transition table of the audio route FSM. The scenarios in AudioRouteFSMTests are the reference: if
// one of them fails, the bug is in the table.
//
// DESIGN (same pattern as VoiceTransitionTable):
// - Deterministic transition: (state, event, context) → single result
// - nil = event ignored in that state
// - newState nil = remain in the current state (stay)
// - Side effects in order; the controller owns the timers and cancels them
//   on state change

import Foundation

/// Result of a transition of the audio route FSM.
public struct AudioRouteTransition: Sendable {
    /// nil keeps the current state.
    public let newState: AudioRouteState?
    /// Run in order.
    public let effects: [AudioRouteEffect]
    public let contextUpdate: (@Sendable (AudioRouteContext) -> AudioRouteContext)?

    public init(
        _ newState: AudioRouteState?,
        effects: [AudioRouteEffect] = [],
        contextUpdate: (@Sendable (AudioRouteContext) -> AudioRouteContext)? = nil
    ) {
        self.newState = newState
        self.effects = effects
        self.contextUpdate = contextUpdate
    }

    /// A transition that keeps the current state.
    public static func stay(
        effects: [AudioRouteEffect] = [],
        contextUpdate: (@Sendable (AudioRouteContext) -> AudioRouteContext)? = nil
    ) -> AudioRouteTransition {
        AudioRouteTransition(nil, effects: effects, contextUpdate: contextUpdate)
    }
}

/// Transition table of the audio route FSM.
public struct AudioRouteTransitionTable {

    public static let maxStartRetries = 3

    public static let reclaimCooldownDuration: TimeInterval = 30

    // MARK: - Transition

    /// The transition for an event in a state. `now` is a parameter (for the cooldown) so that the
    /// function stays pure.
    public static func transition(
        from state: AudioRouteState,
        on event: AudioRouteEvent,
        context: AudioRouteContext,
        now: Date
    ) -> AudioRouteTransition? {

        // Stopping is the same from every active state, and leaving the state cancels every timer, so no
        // restart can fire afterwards.
        if case .stopRequested = event {
            guard state != .idle else { return .stay() }
            return AudioRouteTransition(
                .idle,
                effects: [.teardownEngine, .deactivateSession],
                contextUpdate: { ctx in
                    var c = ctx
                    c.retryCount = 0
                    c.resumeOnForeground = false
                    c.bluetoothLeaverUIDs = []
                    c.pendingReadyTone = false
                    c.wasRecordingAtSuspension = false
                    return c
                }
            )
        }

        switch (state, event) {

        // ============================================================
        // MARK: - IDLE
        // ============================================================

        case (.idle, .startRequested(let origin)):
            return startTransition(origin: origin, context: context, now: now)

        case (.idle, _):
            return nil

        // ============================================================
        // MARK: - STARTING
        // ============================================================

        case (.starting, .startSucceeded(let routeHasBluetooth)):
            var effects: [AudioRouteEffect] = [.snapshotBluetoothInputs]
            if context.pendingReadyTone {
                effects.append(.playReadyTone)
            }
            if context.startOrigin == .internalRestart {
                effects.append(.notifyRecovered)
            }
            // Only for a user's activation that started without Bluetooth and outside the cooldown:
            // after an internal restart it would take the headphones from the device that has them.
            if !routeHasBluetooth && context.startOrigin == .user
                && !context.isInReclaimCooldown(now: now) {
                effects.append(.armTimer(.btHandoffCheck))
            }
            return AudioRouteTransition(
                .capturing,
                effects: effects,
                contextUpdate: { ctx in
                    var c = ctx
                    c.retryCount = 0
                    c.pendingReadyTone = false
                    c.isUserStartPending = false
                    return c
                }
            )

        case (.settlingRouteLoss, .startFailed) where !context.isUserStartPending:
            return nil // A restart's: the settling decides the next one.

        case (.starting, .startFailed(let micHeld)),
             (.restarting, .startFailed(let micHeld)),
             (.settlingRouteLoss, .startFailed(let micHeld)):
            if micHeld {
                // Retrying does not help until the other app releases the microphone. A user's start
                // only notifies the interruption; a restart gives up with recoveryFailed.
                let effects: [AudioRouteEffect] = context.isUserStartPending
                    ? [.notifyInterrupted]
                    : [.notifyRecoveryFailed(.micInUseByOtherApp)]
                return AudioRouteTransition(.failed(reason: .micHeldByOtherApp), effects: effects)
            }
            // A failed start by the user is not retried: a retry in the background would open the
            // microphone after the error was shown, with voice already off.
            guard !context.isUserStartPending else {
                return AudioRouteTransition(.failed(reason: .retriesExhausted))
            }
            if context.retryCount < maxStartRetries {
                let nextAttempt = context.retryCount + 1
                return .stay(
                    effects: [.armTimer(.retry(attempt: nextAttempt))],
                    contextUpdate: { ctx in
                        var c = ctx
                        c.retryCount = nextAttempt
                        return c
                    }
                )
            }
            return AudioRouteTransition(
                .failed(reason: .retriesExhausted),
                effects: [.notifyRecoveryFailed(.audioRecoveryFailed)]
            )

        case (.starting, .retryTimerFired),
             (.restarting, .retryTimerFired):
            return .stay(effects: [
                .startCapture(allowBluetooth: !context.isInReclaimCooldown(now: now))
            ])

        case (.starting, .interruptionBegan(let cause)):
            // `.starting` is always a user's start (internal restarts live in `.restarting`): nothing
            // was being captured, so nothing starts again after the interruption. It would leave voice
            // off and the microphone open.
            return interruptionBeganTransition(cause: cause, notify: false, wasLive: false, context: context)

        case (.starting, .routeNewDeviceAvailable(_, let snapshot)):
            // The start in flight picks the route up, but the snapshot must stay current for the next
            // diff.
            return .stay(contextUpdate: { ctx in
                var c = ctx
                c.knownBluetoothInputUIDs = snapshot
                return c
            })

        case (.starting, .routeDeviceLost(let leavers, let snapshot)):
            guard !leavers.isEmpty else {
                return .stay(contextUpdate: { snapshotUpdate($0, snapshot) })
            }
            // Freeze even with a start in flight, before the engine's configuration change triggers
            // its own restart.
            return settleTransition(leavers: leavers, snapshot: snapshot, effects: [.armTimer(.settle)])

        case (.starting, .engineConfigChanged):
            return .stay() // The start in flight will read the final configuration.

        case (.starting, .mediaServicesReset):
            return AudioRouteTransition(.restarting, effects: [.teardownEngine],
                                        contextUpdate: { internalRestartContext($0) })

        case (.starting, .systemWillSleep):
            return AudioRouteTransition(
                .suspended(cause: .systemSleep),
                effects: [.teardownEngine],
                contextUpdate: { ctx in
                    var c = ctx
                    c.wasRecordingAtSuspension = true
                    return c
                }
            )

        case (.starting, _):
            return nil

        // ============================================================
        // MARK: - CAPTURING
        // ============================================================

        case (.capturing, .routeNewDeviceAvailable(let justArrivedUID, let snapshot)):
            var effects: [AudioRouteEffect] = []
            if context.isInReclaimCooldown(now: now) {
                // Another device just took the Bluetooth route: do not take it back.
            } else if let uid = justArrivedUID {
                // The last one wins: the Bluetooth device that just connected takes the voice even with
                // the AirPods still on, as in a phone call.
                effects.append(.setPreferredInput(.port(uid: uid)))
            } else {
                effects.append(.setPreferredInput(.firstAvailableBluetooth))
            }
            // Notify before the restart, which drops the utterance in progress.
            effects.append(.notifyInterrupted)
            // Coalesce the cascade (configuration change, HFP settling) into one restart: each restart
            // is a cycle of the HFP link, and a car announces every one as a new connection.
            effects.append(.armTimer(.coalesce))
            return .stay(effects: effects, contextUpdate: { ctx in
                var c = ctx
                c.knownBluetoothInputUIDs = snapshot
                return c
            })

        case (.capturing, .routeDeviceLost(let leavers, let snapshot)):
            if leavers.isEmpty {
                // No Bluetooth involved (jack, override): an ordinary coalesced restart.
                return .stay(
                    effects: [.setPreferredInput(.none), .notifyInterrupted, .armTimer(.coalesce)],
                    contextUpdate: { snapshotUpdate($0, snapshot) }
                )
            }
            // The Bluetooth device left: freeze the restarts until the cascade settles, then decide with
            // `availableInputs`.
            return settleTransition(
                leavers: leavers,
                snapshot: snapshot,
                effects: [.setPreferredInput(.none), .notifyInterrupted, .armTimer(.settle)]
            )

        case (.capturing, .engineConfigChanged(let engineRunning)):
            return engineRunning ? nil : .stay(effects: [.armTimer(.coalesce)])

        case (.capturing, .coalesceTimerFired):
            return AudioRouteTransition(.restarting, effects: [.teardownEngine],
                                        contextUpdate: { internalRestartContext($0) })

        case (.capturing, .interruptionBegan(let cause)):
            return interruptionBeganTransition(cause: cause, notify: true, wasLive: true, context: context)

        case (.capturing, .interruptionEnded):
            // iOS can deliver `.ended` without its `.began` if the app was suspended in the middle of
            // the interruption. The engine may be dead, and the watchdog would take seconds to notice.
            return AudioRouteTransition(
                .restarting,
                effects: [.notifyInterrupted, .teardownEngine],
                contextUpdate: { internalRestartContext($0) })

        // Only a dead tap restarts the capture. Silence with a live tap does not: it cannot be told
        // from a legitimate one (muted, lid closed), and restarting would only loop the tones.
        case (.capturing, .watchdogTapStale):
            return AudioRouteTransition(
                .restarting,
                effects: [.notifyInterrupted, .teardownEngine],
                contextUpdate: { internalRestartContext($0) }
            )

        case (.capturing, .micPermissionRevoked):
            // Restarting does not help without the permission: stop everything, not only the engine.
            return AudioRouteTransition(
                .failed(reason: .permissionRevoked),
                effects: [.notifyInterrupted, .teardownEngine, .releaseCaptureResources,
                          .deactivateSession, .notifyRecoveryFailed(.micPermissionRevoked)]
            )

        case (.capturing, .mediaServicesReset):
            return AudioRouteTransition(
                .restarting,
                effects: [.notifyInterrupted, .teardownEngine],
                contextUpdate: { internalRestartContext($0) }
            )

        case (.capturing, .btHandoffCheckFired(let idleBluetoothAvailable)):
            guard idleBluetoothAvailable else { return nil }
            // The capture started on the speaker before the other device released the headphones. Restart
            // over Bluetooth, with the ready tone so that the user hears that voice moved.
            return AudioRouteTransition(
                .restarting,
                effects: [.setPreferredInput(.firstAvailableBluetooth), .teardownEngine],
                contextUpdate: { ctx in
                    var c = ctx
                    c.startOrigin = .internalRestart
                    c.retryCount = 0
                    c.pendingReadyTone = true
                    return c
                }
            )

        case (.capturing, .inputDeviceChanged),
             (.capturing, .inputDeviceDied),
             (.capturing, .sampleRateChanged):
            // macOS: disconnecting Bluetooth sends a chain of HAL notifications over 1-3 s.
            return .stay(effects: [.notifyInterrupted, .armTimer(.coalesce)])

        case (.capturing, .systemWillSleep):
            return AudioRouteTransition(
                .suspended(cause: .systemSleep),
                effects: [.teardownEngine],
                contextUpdate: { ctx in
                    var c = ctx
                    c.wasRecordingAtSuspension = true
                    return c
                }
            )

        case (.capturing, _):
            return nil

        // ============================================================
        // MARK: - RESTARTING
        // ============================================================

        case (.restarting, .teardownCompleted):
            // Attempt 0: the start that follows the teardown.
            return .stay(effects: [.armTimer(.retry(attempt: 0))])

        case (.restarting, .startSucceeded):
            var effects: [AudioRouteEffect] = [.snapshotBluetoothInputs]
            if context.pendingReadyTone {
                effects.append(.playReadyTone)
            }
            effects.append(.notifyRecovered)
            return AudioRouteTransition(
                .capturing,
                effects: effects,
                contextUpdate: { ctx in
                    var c = ctx
                    c.retryCount = 0
                    c.pendingReadyTone = false
                    c.isUserStartPending = false
                    return c
                }
            )

        // (.restarting, .startFailed) and (.restarting, .retryTimerFired) are handled above, with
        // .starting.

        case (.restarting, .routeDeviceLost(let leavers, let snapshot)):
            guard !leavers.isEmpty else {
                return .stay(contextUpdate: { snapshotUpdate($0, snapshot) })
            }
            // Leaving `.restarting` also cancels the pending retry.
            return settleTransition(leavers: leavers, snapshot: snapshot, effects: [.armTimer(.settle)])

        case (.restarting, .routeNewDeviceAvailable(_, let snapshot)):
            // The start about to run will pick up the new route.
            return .stay(contextUpdate: { ctx in
                var c = ctx
                c.knownBluetoothInputUIDs = snapshot
                return c
            })

        case (.restarting, .interruptionBegan(let cause)):
            // A restart implies an earlier capture, so it counts as live.
            return interruptionBeganTransition(cause: cause, notify: false, wasLive: true, context: context)

        case (.restarting, .mediaServicesReset):
            return .stay(effects: [.teardownEngine])

        case (.restarting, .systemWillSleep):
            return AudioRouteTransition(
                .suspended(cause: .systemSleep),
                effects: [.teardownEngine],
                contextUpdate: { ctx in
                    var c = ctx
                    c.wasRecordingAtSuspension = true
                    return c
                }
            )

        case (.restarting, _):
            return nil

        // ============================================================
        // MARK: - SUSPENDED
        // ============================================================

        case (.suspended, .interruptionEnded(_, let appActive)):
            guard context.wasRecordingAtSuspension else {
                return AudioRouteTransition(.idle)
            }
            // `shouldResume` is only logged: the capture restarts whenever there was one.
            guard appActive else {
                // Starting in the background fails: wait for `appBecameActive`.
                return .stay(contextUpdate: { ctx in
                    var c = ctx
                    c.resumeOnForeground = true
                    return c
                })
            }
            return AudioRouteTransition(.restarting, effects: [.teardownEngine],
                                        contextUpdate: { internalRestartContext($0) })

        case (.suspended, .appBecameActive):
            // Covers both `resumeOnForeground` and an interruption whose `.ended` never arrived.
            guard context.wasRecordingAtSuspension else { return nil }
            return AudioRouteTransition(.restarting, effects: [.teardownEngine],
                                        contextUpdate: { internalRestartContext($0) })

        case (.suspended(cause: .systemSleep), .systemDidWake):
            // Waking does not restart the audio: voice was turned off when the system went to sleep.
            return AudioRouteTransition(.idle)

        case (.suspended, .startFailed) where context.isUserStartPending:
            // Nothing was captured, so the end of the interruption has nothing to resume.
            return .stay(contextUpdate: { ctx in
                var c = ctx
                c.isUserStartPending = false
                c.wasRecordingAtSuspension = false
                c.resumeOnForeground = false
                return c
            })

        case (.suspended, .interruptionBegan):
            return .stay(contextUpdate: { ctx in
                var c = ctx
                c.wasRecordingAtSuspension = true
                return c
            })

        case (.suspended, .routeNewDeviceAvailable(_, let snapshot)),
             (.suspended, .routeDeviceLost(_, let snapshot)):
            // Frozen, but the snapshot stays current.
            return .stay(contextUpdate: { snapshotUpdate($0, snapshot) })

        case (.suspended, .mediaServicesReset):
            // The reset voids the interruption: rebuild if there was a capture.
            guard context.wasRecordingAtSuspension else {
                return AudioRouteTransition(.idle)
            }
            return AudioRouteTransition(.restarting,
                                        effects: [.notifyInterrupted, .teardownEngine],
                                        contextUpdate: { internalRestartContext($0) })

        case (.suspended, _):
            return nil

        // ============================================================
        // MARK: - SETTLING ROUTE LOSS
        // ============================================================

        case (.settlingRouteLoss, .startSucceeded):
            // The capture is live: if the restart after the settling fails, it is retried.
            return .stay(contextUpdate: { ctx in
                var c = ctx
                c.isUserStartPending = false
                return c
            })

        case (.settlingRouteLoss, .settleTimerFired(let outcome)):
            if !outcome.hasTakeover && outcome.stopVoicePreferred {
                // With the setting on and no takeover, taking the headphones off means "pause": turn
                // voice off instead of moving it to the speaker.
                return AudioRouteTransition(
                    .idle,
                    effects: [.notifyHeadphonesLost, .teardownEngine, .deactivateSession],
                    contextUpdate: { ctx in
                        var c = ctx
                        c.bluetoothLeaverUIDs = []
                        return c
                    }
                )
            }
            var effects: [AudioRouteEffect] = [.setPreferredInput(.none)]
            if !outcome.remainingBluetooth {
                // The Bluetooth device is gone from `availableInputs`: another device took it. During
                // the cooldown, starts leave HFP out so as not to take it back.
                effects.append(.armReclaimCooldown)
            }
            // If a Bluetooth input remains (the car's after putting the AirPods away, or the same
            // headphones, just taken off), an ordinary restart selects it: the voice must not fall back
            // to the iPhone's speaker.
            effects.append(.teardownEngine)
            return AudioRouteTransition(
                .restarting,
                effects: effects,
                contextUpdate: { ctx in
                    var c = ctx
                    c.startOrigin = .internalRestart
                    c.retryCount = 0
                    c.bluetoothLeaverUIDs = []
                    return c
                }
            )

        case (.settlingRouteLoss, .interruptionEnded(_, let appActive)):
            // A real `.ended` arrived while settling: the interruption wins, and leaving the state
            // cancels the settling timer.
            guard appActive else {
                return AudioRouteTransition(
                    .suspended(cause: .interruption),
                    contextUpdate: { ctx in
                        var c = ctx
                        c.resumeOnForeground = true
                        c.wasRecordingAtSuspension = true
                        return c
                    }
                )
            }
            return AudioRouteTransition(.restarting, effects: [.teardownEngine],
                                        contextUpdate: { internalRestartContext($0) })

        case (.settlingRouteLoss, .interruptionBegan(cause: .call)):
            return AudioRouteTransition(
                .suspended(cause: .interruption),
                contextUpdate: { ctx in
                    var c = ctx
                    c.wasRecordingAtSuspension = true
                    return c
                }
            )

        case (.settlingRouteLoss, .interruptionBegan(cause: .routeDisconnected)):
            return .stay() // That same loss is already settling.

        case (.settlingRouteLoss, .mediaServicesReset):
            // The whole audio stack died: there is nothing left to settle.
            return AudioRouteTransition(.restarting,
                                        effects: [.notifyInterrupted, .teardownEngine],
                                        contextUpdate: { internalRestartContext($0) })

        case (.settlingRouteLoss, .routeDeviceLost(_, let snapshot)):
            // The pending check already decides; only update the snapshot.
            return .stay(contextUpdate: { snapshotUpdate($0, snapshot) })

        case (.settlingRouteLoss, .routeNewDeviceAvailable(_, let snapshot)):
            return .stay(contextUpdate: { ctx in
                var c = ctx
                c.knownBluetoothInputUIDs = snapshot
                return c
            })

        case (.settlingRouteLoss, .systemWillSleep):
            return AudioRouteTransition(
                .suspended(cause: .systemSleep),
                effects: [.teardownEngine],
                contextUpdate: { ctx in
                    var c = ctx
                    c.wasRecordingAtSuspension = true
                    return c
                }
            )

        case (.settlingRouteLoss, _):
            return nil

        // ============================================================
        // MARK: - FAILED
        // ============================================================

        case (.failed, .startRequested(let origin)):
            return startTransition(origin: origin, context: context, now: now)

        case (.failed, _):
            return nil
        }
    }

    // MARK: - Helpers

    /// Start from idle or failed.
    private static func startTransition(
        origin: AudioStartOrigin,
        context: AudioRouteContext,
        now: Date
    ) -> AudioRouteTransition {
        var effects: [AudioRouteEffect] = []
        let allowBluetooth: Bool
        if origin == .user {
            // An explicit activation makes claiming Bluetooth legitimate again.
            effects.append(.clearReclaimCooldown)
            allowBluetooth = true
        } else {
            allowBluetooth = !context.isInReclaimCooldown(now: now)
        }
        effects.append(.startCapture(allowBluetooth: allowBluetooth))
        return AudioRouteTransition(
            .starting,
            effects: effects,
            contextUpdate: { ctx in
                var c = ctx
                c.retryCount = 0
                c.startOrigin = origin
                c.isUserStartPending = origin == .user
                c.resumeOnForeground = false
                c.wasRecordingAtSuspension = false
                return c
            }
        )
    }

    /// Entry into a system interruption. `routeDisconnected` is not a call: the route was taken away,
    /// so it settles like any other loss.
    /// `wasLive`: there was a capture, or an internal restart. Without it (a user's start still in
    /// flight) nothing starts again when the interruption ends: that start already failed, and opening
    /// the microphone would capture with voice shown as off.
    private static func interruptionBeganTransition(
        cause: AudioInterruptionCause,
        notify: Bool,
        wasLive: Bool,
        context: AudioRouteContext
    ) -> AudioRouteTransition {
        let effects: [AudioRouteEffect] = notify ? [.notifyInterrupted] : []
        switch cause {
        case .call:
            return AudioRouteTransition(
                .suspended(cause: .interruption),
                effects: effects,
                contextUpdate: { ctx in
                    var c = ctx
                    c.wasRecordingAtSuspension = wasLive
                    c.resumeOnForeground = false
                    return c
                }
            )
        case .routeDisconnected:
            // The same path as a loss detected by a route change.
            return AudioRouteTransition(
                .settlingRouteLoss,
                effects: effects + [.setPreferredInput(.none), .armTimer(.settle)],
                contextUpdate: { ctx in
                    var c = ctx
                    c.bluetoothLeaverUIDs = []
                    return c
                }
            )
        }
    }

    /// Entry into the settling of a lost Bluetooth route.
    private static func settleTransition(
        leavers: Set<String>,
        snapshot: Set<String>,
        effects: [AudioRouteEffect]
    ) -> AudioRouteTransition {
        AudioRouteTransition(
            .settlingRouteLoss,
            effects: effects,
            contextUpdate: { ctx in
                var c = ctx
                c.bluetoothLeaverUIDs = leavers
                c.knownBluetoothInputUIDs = snapshot
                return c
            }
        )
    }

    private static func snapshotUpdate(_ ctx: AudioRouteContext, _ snapshot: Set<String>) -> AudioRouteContext {
        var c = ctx
        c.knownBluetoothInputUIDs = snapshot
        return c
    }

    /// Context for entering an internal restart.
    private static func internalRestartContext(_ ctx: AudioRouteContext) -> AudioRouteContext {
        var c = ctx
        c.startOrigin = .internalRestart
        c.retryCount = 0
        c.resumeOnForeground = false
        c.wasRecordingAtSuspension = false
        return c
    }
}
