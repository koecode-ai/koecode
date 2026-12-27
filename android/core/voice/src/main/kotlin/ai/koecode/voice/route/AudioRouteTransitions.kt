// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.route

import ai.koecode.voice.route.AudioRouteEffect.ArmTimer
import ai.koecode.voice.route.AudioRouteEffect.DeactivateSession
import ai.koecode.voice.route.AudioRouteEffect.NotifyHeadphonesLost
import ai.koecode.voice.route.AudioRouteEffect.NotifyInterrupted
import ai.koecode.voice.route.AudioRouteEffect.NotifyRecovered
import ai.koecode.voice.route.AudioRouteEffect.NotifyRecoveryFailed
import ai.koecode.voice.route.AudioRouteEffect.PlayReadyTone
import ai.koecode.voice.route.AudioRouteEffect.ReleaseCaptureResources
import ai.koecode.voice.route.AudioRouteEffect.SetPreferredInput
import ai.koecode.voice.route.AudioRouteEffect.SnapshotBluetoothInputs
import ai.koecode.voice.route.AudioRouteEffect.StartCapture
import ai.koecode.voice.route.AudioRouteEffect.TeardownEngine
import ai.koecode.voice.route.AudioRouteEvent.AppBecameActive
import ai.koecode.voice.route.AudioRouteEvent.BtHandoffCheckFired
import ai.koecode.voice.route.AudioRouteEvent.CoalesceTimerFired
import ai.koecode.voice.route.AudioRouteEvent.InputDeviceDied
import ai.koecode.voice.route.AudioRouteEvent.InterruptionBegan
import ai.koecode.voice.route.AudioRouteEvent.InterruptionEnded
import ai.koecode.voice.route.AudioRouteEvent.MediaServicesReset
import ai.koecode.voice.route.AudioRouteEvent.MicPermissionRevoked
import ai.koecode.voice.route.AudioRouteEvent.RetryTimerFired
import ai.koecode.voice.route.AudioRouteEvent.RouteDeviceLost
import ai.koecode.voice.route.AudioRouteEvent.RouteNewDeviceAvailable
import ai.koecode.voice.route.AudioRouteEvent.SettleTimerFired
import ai.koecode.voice.route.AudioRouteEvent.StartFailed
import ai.koecode.voice.route.AudioRouteEvent.StartRequested
import ai.koecode.voice.route.AudioRouteEvent.StartSucceeded
import ai.koecode.voice.route.AudioRouteEvent.StopRequested
import ai.koecode.voice.route.AudioRouteEvent.TeardownCompleted
import ai.koecode.voice.route.AudioRouteEvent.WatchdogTapStale
import ai.koecode.voice.route.AudioRouteState.Capturing
import ai.koecode.voice.route.AudioRouteState.Failed
import ai.koecode.voice.route.AudioRouteState.Idle
import ai.koecode.voice.route.AudioRouteState.Restarting
import ai.koecode.voice.route.AudioRouteState.SettlingRouteLoss
import ai.koecode.voice.route.AudioRouteState.Starting
import ai.koecode.voice.route.AudioRouteState.Suspended

/** A context change of a transition. */
typealias AudioRouteContextUpdate = (AudioRouteContext) -> AudioRouteContext

/**
 * The outcome of a transition (Swift's `AudioRouteTransition`): the new state (null = stay in the current
 * one), the effects to run in order and the context change, if any. Equal by state and effects, like
 * `VoiceTransition`: the context change is a function and does not take part.
 */
class AudioRouteTransition(
    val newState: AudioRouteState?,
    val effects: List<AudioRouteEffect> = emptyList(),
    val contextUpdate: AudioRouteContextUpdate? = null,
) {
    override fun equals(other: Any?): Boolean =
        other is AudioRouteTransition && newState == other.newState && effects == other.effects

    override fun hashCode(): Int = 31 * newState.hashCode() + effects.hashCode()

    override fun toString(): String = "AudioRouteTransition(${newState ?: "stay"}, ${effects.map { it.shortName }})"

    companion object {
        /** A transition that keeps the current state (Swift's `.stay`). */
        fun stay(effects: List<AudioRouteEffect> = emptyList(), contextUpdate: AudioRouteContextUpdate? = null) =
            AudioRouteTransition(null, effects, contextUpdate)
    }
}

/**
 * The transition table of the audio route machine, translated case by case from Swift's
 * `AudioRouteTransitionTable` (apple/Shared/AudioFSM), which defines the shared scenarios.
 *
 * Deterministic and pure: (state, event, context) gives one outcome, and null means the event is ignored
 * in that state.
 *
 * Differences from Swift: the macOS rows (`systemWillSleep`, `systemDidWake`,
 * `inputDeviceChanged`) are gone, and so are the rows Android has no event for (`engineConfigChanged`,
 * `sampleRateChanged`) and the Bluetooth reclaim cooldown (against Apple's automatic switching of
 * headphones between a user's devices).
 */
object AudioRouteTransitions {
    /** Start retries before giving up. */
    const val MAX_START_RETRIES = 3

    /** The transition for [event] in [state], or null if the event is ignored there. */
    fun transition(state: AudioRouteState, event: AudioRouteEvent, context: AudioRouteContext): AudioRouteTransition? {
        val result = baseTransition(state, event, context) ?: return null
        val isInterrupted = interruptedAfter(result.newState ?: state, result.effects, context)
        if (isInterrupted == context.isInterrupted) return result
        return AudioRouteTransition(result.newState, result.effects) {
            (result.contextUpdate?.invoke(it) ?: it).copy(isInterrupted = isInterrupted)
        }
    }

    /** Stopped or failed, the route has no recovery to tell. */
    private fun interruptedAfter(state: AudioRouteState, effects: List<AudioRouteEffect>, context: AudioRouteContext): Boolean =
        state != Idle && state !is Failed && NotifyRecovered !in effects && (context.isInterrupted || NotifyInterrupted in effects)

    private fun baseTransition(state: AudioRouteState, event: AudioRouteEvent, context: AudioRouteContext): AudioRouteTransition? {
        // Stop: the same from every active state. Changing state cancels every timer, so no zombie restart
        // can fire afterwards.
        if (event == StopRequested) {
            if (state == Idle) return AudioRouteTransition.stay()
            return AudioRouteTransition(Idle, listOf(TeardownEngine, DeactivateSession)) {
                it.copy(
                    retryCount = 0,
                    resumeOnForeground = false,
                    bluetoothLeaverIds = emptySet(),
                    pendingReadyTone = false,
                    wasRecordingAtSuspension = false,
                )
            }
        }

        return when (state) {
            Idle -> when (event) {
                is StartRequested -> startTransition(event.origin)
                else -> null
            }
            Starting -> starting(event, context)
            Capturing -> capturing(event, context)
            Restarting -> restarting(event, context)
            is Suspended -> suspended(event, context)
            SettlingRouteLoss -> settlingRouteLoss(event)
            is Failed -> when (event) {
                is StartRequested -> startTransition(event.origin)
                else -> null
            }
        }
    }

    private fun starting(event: AudioRouteEvent, context: AudioRouteContext): AudioRouteTransition? =
        when (event) {
            is StartSucceeded -> {
                val effects = mutableListOf<AudioRouteEffect>(SnapshotBluetoothInputs)
                if (context.pendingReadyTone) effects += PlayReadyTone
                if (context.startOrigin == AudioStartOrigin.InternalRestart) effects += NotifyRecovered
                // The handoff safety net: only on starts by the user that came up WITHOUT Bluetooth
                // (re-arming it on internal restarts stole the headphones from whoever took them).
                if (!event.routeHasBluetooth && context.startOrigin == AudioStartOrigin.User) {
                    effects += ArmTimer(AudioRouteTimer.BtHandoffCheck)
                }
                AudioRouteTransition(Capturing, effects) { it.copy(retryCount = 0, pendingReadyTone = false) }
            }

            is StartFailed -> startFailed(event, context)

            RetryTimerFired -> AudioRouteTransition.stay(listOf(StartCapture))

            // .starting is always a start by the USER (internal restarts live in .restarting): it was not
            // capturing yet, so the end of the interruption does not restart.
            is InterruptionBegan -> interruptionBeganTransition(event.cause, notify = false, wasLive = false)

            // Absorbed by the state, but the snapshot must stay current for the next diff.
            is RouteNewDeviceAvailable -> AudioRouteTransition.stay { snapshotUpdate(it, event.snapshotIds) }

            // Bluetooth loss is detected even with a start in flight: freeze BEFORE the config change
            // fires its own restart.
            is RouteDeviceLost ->
                if (event.bluetoothLeaverIds.isEmpty()) {
                    AudioRouteTransition.stay { snapshotUpdate(it, event.snapshotIds) }
                } else {
                    settleTransition(event, listOf(ArmTimer(AudioRouteTimer.Settle)))
                }

            MediaServicesReset -> internalRestart(TeardownEngine)

            else -> null
        }

    private fun capturing(event: AudioRouteEvent, context: AudioRouteContext): AudioRouteTransition? =
        when (event) {
            is RouteNewDeviceAvailable -> {
                val effects = mutableListOf<AudioRouteEffect>()
                val arrived = event.justArrivedId
                if (arrived != null) {
                    // The last one wins: the Bluetooth just connected takes the voice even with the
                    // headphones still on, like a real call.
                    effects += SetPreferredInput(AudioInputSelection.Port(arrived))
                } else {
                    effects += SetPreferredInput(AudioInputSelection.FirstAvailableBluetooth)
                }
                // Warn before the restart: it cuts the speech in progress.
                effects += NotifyInterrupted
                // Coalesce the cascade into ONE restart: one per event cycled the Bluetooth link 2-3 times.
                effects += ArmTimer(AudioRouteTimer.Coalesce)
                AudioRouteTransition.stay(effects) { snapshotUpdate(it, event.snapshotIds) }
            }

            is RouteDeviceLost ->
                if (event.bluetoothLeaverIds.isEmpty()) {
                    // No Bluetooth involved (a wired headset): clear the preference and coalesce a restart.
                    AudioRouteTransition.stay(
                        listOf(SetPreferredInput(AudioInputSelection.None), NotifyInterrupted, ArmTimer(AudioRouteTimer.Coalesce)),
                    ) { snapshotUpdate(it, event.snapshotIds) }
                } else {
                    // Bluetooth LEFT us: freeze restarts until the cascade settles and decide then (theft
                    // or handover/taking them off).
                    settleTransition(
                        event,
                        listOf(SetPreferredInput(AudioInputSelection.None), NotifyInterrupted, ArmTimer(AudioRouteTimer.Settle)),
                    )
                }

            CoalesceTimerFired -> internalRestart(TeardownEngine)

            is InterruptionBegan -> interruptionBeganTransition(event.cause, notify = true, wasLive = true)

            // An end with no begin processed: the recorder may be dead. Restart now rather than wait for
            // the watchdog.
            is InterruptionEnded -> internalRestart(NotifyInterrupted, TeardownEngine)

            // Only a really dead recorder restarts; silence with the permission granted sends no event.
            WatchdogTapStale -> internalRestart(NotifyInterrupted, TeardownEngine)

            // Restarting does not help without the permission: full stop and terminal failure.
            MicPermissionRevoked -> AudioRouteTransition(
                Failed(AudioFailureReason.PermissionRevoked),
                listOf(
                    NotifyInterrupted,
                    TeardownEngine,
                    ReleaseCaptureResources,
                    DeactivateSession,
                    NotifyRecoveryFailed(AudioRouteFailureMessage.MicPermissionRevoked),
                ),
            )

            MediaServicesReset -> internalRestart(NotifyInterrupted, TeardownEngine)

            is BtHandoffCheckFired ->
                if (!event.idleBluetoothAvailable) {
                    null
                } else {
                    // The handoff race: we started on the speaker before the other device let go of the
                    // headphones. Restart on Bluetooth with the ready tone so the user hears voice moved.
                    AudioRouteTransition(
                        Restarting,
                        listOf(SetPreferredInput(AudioInputSelection.FirstAvailableBluetooth), TeardownEngine),
                    ) { it.copy(startOrigin = AudioStartOrigin.InternalRestart, retryCount = 0, pendingReadyTone = true) }
                }

            // Chained device notifications: coalesce them instead of a restart storm. (Swift's row also
            // had macOS's inputDeviceChanged, not ported.)
            InputDeviceDied ->
                AudioRouteTransition.stay(listOf(NotifyInterrupted, ArmTimer(AudioRouteTimer.Coalesce)))

            else -> null
        }

    private fun restarting(event: AudioRouteEvent, context: AudioRouteContext): AudioRouteTransition? =
        when (event) {
            // The start chained to the end of the teardown (attempt 0 = 0.5 s).
            TeardownCompleted -> AudioRouteTransition.stay(listOf(ArmTimer(AudioRouteTimer.Retry(0))))

            is StartSucceeded -> {
                val effects = mutableListOf<AudioRouteEffect>(SnapshotBluetoothInputs)
                if (context.pendingReadyTone) effects += PlayReadyTone
                effects += NotifyRecovered
                AudioRouteTransition(Capturing, effects) { it.copy(retryCount = 0, pendingReadyTone = false) }
            }

            is StartFailed -> startFailed(event, context)

            RetryTimerFired -> AudioRouteTransition.stay(listOf(StartCapture))

            // A Bluetooth handover halfway through a restart: freeze. Leaving .restarting cancels the
            // pending retry.
            is RouteDeviceLost ->
                if (event.bluetoothLeaverIds.isEmpty()) {
                    AudioRouteTransition.stay { snapshotUpdate(it, event.snapshotIds) }
                } else {
                    settleTransition(event, listOf(ArmTimer(AudioRouteTimer.Settle)))
                }

            // The coming start will pick up the new route.
            is RouteNewDeviceAvailable -> AudioRouteTransition.stay { snapshotUpdate(it, event.snapshotIds) }

            // A restart implies previous capture: it counts as live.
            is InterruptionBegan -> interruptionBeganTransition(event.cause, notify = false, wasLive = true)

            MediaServicesReset -> AudioRouteTransition.stay(listOf(TeardownEngine))

            else -> null
        }

    private fun suspended(event: AudioRouteEvent, context: AudioRouteContext): AudioRouteTransition? =
        when (event) {
            is InterruptionEnded ->
                if (!context.wasRecordingAtSuspension) {
                    AudioRouteTransition(Idle)
                } else if (!event.appActive) {
                    // Starting in the background fails: wait for AppBecameActive. (shouldResume is only
                    // logged: capture restarts whenever there was one.)
                    AudioRouteTransition.stay { it.copy(resumeOnForeground = true) }
                } else {
                    internalRestart(TeardownEngine)
                }

            // Rescues both resumeOnForeground and a hung suspension (an interruption that never ended).
            AppBecameActive -> if (context.wasRecordingAtSuspension) internalRestart(TeardownEngine) else null

            is InterruptionBegan -> AudioRouteTransition.stay { it.copy(wasRecordingAtSuspension = true) }

            // Frozen, but the snapshot stays current.
            is RouteNewDeviceAvailable -> AudioRouteTransition.stay { snapshotUpdate(it, event.snapshotIds) }
            is RouteDeviceLost -> AudioRouteTransition.stay { snapshotUpdate(it, event.snapshotIds) }

            // The reset invalidates the half-done interruption: rebuild if there was capture.
            MediaServicesReset ->
                if (context.wasRecordingAtSuspension) internalRestart(NotifyInterrupted, TeardownEngine) else AudioRouteTransition(Idle)

            else -> null
        }

    private fun settlingRouteLoss(event: AudioRouteEvent): AudioRouteTransition? =
        when (event) {
            is SettleTimerFired -> {
                val outcome = event.outcome
                if (!outcome.hasTakeover && outcome.stopVoicePreferred) {
                    // No handover and the setting on: taking the headphones off means "I stop for a
                    // moment", so voice stops instead of moving to the speaker.
                    AudioRouteTransition(Idle, listOf(NotifyHeadphonesLost, TeardownEngine, DeactivateSession)) {
                        it.copy(bluetoothLeaverIds = emptySet())
                    }
                } else {
                    // With Bluetooth left (the car, or the leaver itself because the user took them off): a
                    // normal restart that picks it; voice must not fall to the phone's speaker.
                    AudioRouteTransition(Restarting, listOf(SetPreferredInput(AudioInputSelection.None), TeardownEngine)) {
                        it.copy(startOrigin = AudioStartOrigin.InternalRestart, retryCount = 0, bluetoothLeaverIds = emptySet())
                    }
                }
            }

            // A real end came while waiting on a routeDisconnected: the interruption rules (leaving cancels
            // the settle timer).
            is InterruptionEnded ->
                if (!event.appActive) {
                    AudioRouteTransition(Suspended(AudioSuspensionCause.Interruption)) {
                        it.copy(resumeOnForeground = true, wasRecordingAtSuspension = true)
                    }
                } else {
                    internalRestart(TeardownEngine)
                }

            is InterruptionBegan -> when (event.cause) {
                AudioInterruptionCause.Call ->
                    AudioRouteTransition(Suspended(AudioSuspensionCause.Interruption)) { it.copy(wasRecordingAtSuspension = true) }
                // Already settling that very loss.
                AudioInterruptionCause.RouteDisconnected -> AudioRouteTransition.stay()
            }

            // The whole stack died: the settle window no longer applies.
            MediaServicesReset -> internalRestart(NotifyInterrupted, TeardownEngine)

            // The pending check already decides; only rebase the snapshot.
            is RouteDeviceLost -> AudioRouteTransition.stay { snapshotUpdate(it, event.snapshotIds) }
            is RouteNewDeviceAvailable -> AudioRouteTransition.stay { snapshotUpdate(it, event.snapshotIds) }

            else -> null
        }

    // Rows shared by .starting and .restarting

    private fun startFailed(event: StartFailed, context: AudioRouteContext): AudioRouteTransition {
        if (event.micHeld) {
            // Retrying does not help until the other app lets go of the mic. A start by the user only
            // notifies the interruption; a restart gives up with recoveryFailed.
            val effects = if (context.startOrigin == AudioStartOrigin.User) {
                listOf(NotifyInterrupted)
            } else {
                listOf(NotifyRecoveryFailed(AudioRouteFailureMessage.MicInUseByOtherApp))
            }
            return AudioRouteTransition(Failed(AudioFailureReason.MicHeldByOtherApp), effects)
        }
        // A failed start by the USER does not retry: retrying in the background would open the mic after
        // the error was shown, with voice already off. Only internal restarts retry.
        if (context.startOrigin != AudioStartOrigin.InternalRestart) {
            return AudioRouteTransition(Failed(AudioFailureReason.RetriesExhausted))
        }
        if (context.retryCount < MAX_START_RETRIES) {
            val nextAttempt = context.retryCount + 1
            return AudioRouteTransition.stay(listOf(ArmTimer(AudioRouteTimer.Retry(nextAttempt)))) {
                it.copy(retryCount = nextAttempt)
            }
        }
        return AudioRouteTransition(
            Failed(AudioFailureReason.RetriesExhausted),
            listOf(NotifyRecoveryFailed(AudioRouteFailureMessage.AudioRecoveryFailed)),
        )
    }

    // Helpers

    /** A start from idle or failed. */
    private fun startTransition(origin: AudioStartOrigin): AudioRouteTransition =
        AudioRouteTransition(Starting, listOf(StartCapture)) {
            it.copy(retryCount = 0, startOrigin = origin, resumeOnForeground = false, wasRecordingAtSuspension = false)
        }

    /**
     * Entering a suspension for a system interruption. RouteDisconnected is not a call: the route was taken
     * away, so it settles. [wasLive] = there was real capture (or an internal restart) when it came; if not
     * (a start by the USER still in flight), the end of the interruption does not restart, because
     * reopening the mic would leave voice off for the user but capturing.
     */
    private fun interruptionBeganTransition(cause: AudioInterruptionCause, notify: Boolean, wasLive: Boolean): AudioRouteTransition {
        val effects = if (notify) listOf<AudioRouteEffect>(NotifyInterrupted) else emptyList()
        return when (cause) {
            AudioInterruptionCause.Call -> AudioRouteTransition(Suspended(AudioSuspensionCause.Interruption), effects) {
                it.copy(wasRecordingAtSuspension = wasLive, resumeOnForeground = false)
            }
            // A deliberate unification: the same path as a route loss seen by a route change.
            AudioInterruptionCause.RouteDisconnected -> AudioRouteTransition(
                SettlingRouteLoss,
                effects + listOf(SetPreferredInput(AudioInputSelection.None), ArmTimer(AudioRouteTimer.Settle)),
            ) { it.copy(bluetoothLeaverIds = emptySet()) }
        }
    }

    /** Entering the settle window after losing the Bluetooth route. */
    private fun settleTransition(event: RouteDeviceLost, effects: List<AudioRouteEffect>) =
        AudioRouteTransition(SettlingRouteLoss, effects) {
            it.copy(bluetoothLeaverIds = event.bluetoothLeaverIds, knownBluetoothInputIds = event.snapshotIds)
        }

    /** Rebase the known Bluetooth inputs. */
    private fun snapshotUpdate(context: AudioRouteContext, snapshot: Set<String>) =
        context.copy(knownBluetoothInputIds = snapshot)

    /** Into .restarting as an internal restart, with [effects] (Swift's `internalRestartContext`). */
    private fun internalRestart(vararg effects: AudioRouteEffect) =
        AudioRouteTransition(Restarting, effects.toList()) {
            it.copy(
                startOrigin = AudioStartOrigin.InternalRestart,
                retryCount = 0,
                resumeOnForeground = false,
                wasRecordingAtSuspension = false,
            )
        }
}
