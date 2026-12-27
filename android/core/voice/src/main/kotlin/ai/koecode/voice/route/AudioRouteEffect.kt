// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.route

/** Which input to prefer when moving the route (Swift's `AudioInputSelection`). */
sealed interface AudioInputSelection {
    /** The input that just arrived ("the last one wins": get in the car and the car takes the voice). */
    data class Port(val id: String) : AudioInputSelection {
        override fun toString(): String = "port($id)"
    }

    /** The first Bluetooth input available. */
    data object FirstAvailableBluetooth : AudioInputSelection {
        override fun toString(): String = "firstAvailableBluetooth"
    }

    /** Clear the preference: the system picks the route. */
    data object None : AudioInputSelection {
        override fun toString(): String = "none"
    }
}

/**
 * The timers the controller owns (Swift's `AudioRouteTimer`). Every timer armed is cancelled when the
 * state it was armed in is left.
 */
sealed interface AudioRouteTimer {
    /** Groups the cascade of route changes into one restart. */
    data object Coalesce : AudioRouteTimer

    /** The settle window after losing the Bluetooth route, before telling theft from handover. */
    data object Settle : AudioRouteTimer

    /** A start retry; [attempt] 0 is the start chained to the teardown. */
    data class Retry(val attempt: Int) : AudioRouteTimer

    /** The safety net of the handoff race: we started on the speaker before the other device let go. */
    data object BtHandoffCheck : AudioRouteTimer

    /** Swift's delays, copied literally: 1 s, 2.5 s, 0.5/1/2/3 s and 3 s. */
    val delayMs: Long
        get() = when (this) {
            Coalesce -> 1_000
            Settle -> 2_500
            is Retry -> if (attempt == 0) 500 else attempt * 1_000L
            BtHandoffCheck -> 3_000
        }

    /** The replacement and cancellation key: arming `Retry(2)` replaces `Retry(1)`. */
    val kindKey: String
        get() = when (this) {
            Coalesce -> "coalesce"
            Settle -> "settle"
            is Retry -> "retry"
            BtHandoffCheck -> "btHandoffCheck"
        }
}

/**
 * The failure shown to the user (Swift's `AudioRouteFailureMessage`). The machine knows no strings: the
 * handler maps each one to a string resource.
 */
enum class AudioRouteFailureMessage(
    /** Swift's `rawValue`, used by the debug log. */
    val rawValue: String,
) {
    MicInUseByOtherApp("micInUseByOtherApp"),
    AudioRecoveryFailed("audioRecoveryFailed"),
    MicPermissionRevoked("micPermissionRevoked"),
    ;

    override fun toString(): String = rawValue
}

/**
 * What the audio route machine asks for. [ArmTimer] and [SnapshotBluetoothInputs] are handled by
 * [AudioRouteController] itself; the rest go to its [AudioRouteEffectHandler], in the order the table
 * emitted them.
 */
sealed interface AudioRouteEffect {
    /** Short name for the debug log. */
    val shortName: String

    // Session and recorder (their completions come back as events)

    /** Configure and activate the audio session and start the recorder. Completes with `StartSucceeded` or `StartFailed`. */
    data object StartCapture : AudioRouteEffect {
        override val shortName get() = "startCapture"
    }

    /** Stop and release the recorder. Completes with `TeardownCompleted`. */
    data object TeardownEngine : AudioRouteEffect {
        override val shortName get() = "teardownEngine"
    }

    /** Deactivate the audio session. */
    data object DeactivateSession : AudioRouteEffect {
        override val shortName get() = "deactivateSession"
    }

    /** Release the capture resources other than the recorder (watchdog, pending transcription). Terminal failures only. */
    data object ReleaseCaptureResources : AudioRouteEffect {
        override val shortName get() = "releaseCaptureResources"
    }

    data class SetPreferredInput(val selection: AudioInputSelection) : AudioRouteEffect {
        override val shortName get() = "setPreferredInput($selection)"
    }

    /** Rebase the known Bluetooth inputs of the context on the ones available now (controller). */
    data object SnapshotBluetoothInputs : AudioRouteEffect {
        override val shortName get() = "snapshotBluetoothInputs"
    }

    // Timers (controller)

    data class ArmTimer(val timer: AudioRouteTimer) : AudioRouteEffect {
        override val shortName get() = "armTimer(${timer.kindKey})"
    }

    // Outward

    data object NotifyInterrupted : AudioRouteEffect {
        override val shortName get() = "notifyInterrupted"
    }

    data object NotifyRecovered : AudioRouteEffect {
        override val shortName get() = "notifyRecovered"
    }

    data class NotifyRecoveryFailed(val message: AudioRouteFailureMessage) : AudioRouteEffect {
        override val shortName get() = "notifyRecoveryFailed($message)"
    }

    data object NotifyHeadphonesLost : AudioRouteEffect {
        override val shortName get() = "notifyHeadphonesLost"
    }

    data object PlayReadyTone : AudioRouteEffect {
        override val shortName get() = "playReadyTone"
    }
}
