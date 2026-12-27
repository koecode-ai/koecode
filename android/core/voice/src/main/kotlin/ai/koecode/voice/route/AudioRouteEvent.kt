// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.route

/** Where a start request comes from (Swift's `AudioStartOrigin`). */
enum class AudioStartOrigin(
    /** Swift's `rawValue`, used by the debug log. */
    val rawValue: String,
) {
    /**
     * An explicit activation by the user: it arms the handoff safety net, and a failed start is not retried.
     */
    User("user"),

    /** An internal restart (route change, watchdog): it arms no safety net, and a failed start is retried. */
    InternalRestart("internalRestart"),
    ;

    override fun toString(): String = rawValue
}

/** Why an interruption began (Swift's `AudioInterruptionCause`). */
enum class AudioInterruptionCause(
    /** Swift's `rawValue`, used by the debug log. */
    val rawValue: String,
) {
    /** A call or another app with priority: it may or may not end ([AudioRouteEvent.AppBecameActive] rescues). */
    Call("call"),

    /** The route was taken away from us (the communication device was lost). It never ends. */
    RouteDisconnected("routeDisconnected"),
    ;

    override fun toString(): String = rawValue
}

/**
 * What the settle window after losing the Bluetooth route found (Swift's `BluetoothSettleOutcome`). The
 * handler works it out when the settle timer fires, when the device list is reliable, not when it is armed.
 */
data class BluetoothSettleOutcome(
    /** Some Bluetooth input is still available. */
    val remainingBluetooth: Boolean,
    /** A Bluetooth input other than the ones that left is available: a real handover (the car). */
    val hasTakeover: Boolean,
    /** The "stop voice when the headphones are lost" setting is on: with no handover, voice stops. */
    val stopVoicePreferred: Boolean,
)

/**
 * The inputs of the audio route machine (Swift's `AudioRouteEvent`). The Android callback that produces
 * each one is in Swift's macOS-only events (`systemWillSleep`, `systemDidWake`,
 * `inputDeviceChanged`) are not ported: Android has nothing that would produce them.
 *
 * Bluetooth inputs are identified by an id (Swift's port UID; on Android, the `AudioDeviceInfo` id or
 * address the handler chooses), always the same for the same device.
 */
sealed interface AudioRouteEvent {
    /** Short name for the debug log. */
    val shortName: String

    // User

    data class StartRequested(val origin: AudioStartOrigin) : AudioRouteEvent {
        override val shortName get() = "startRequested($origin)"
    }

    data object StopRequested : AudioRouteEvent {
        override val shortName get() = "stopRequested"
    }

    // System

    /**
     * A new input device appeared. [justArrivedId] is the Bluetooth input that was not in the previous
     * snapshot ("the last one wins"); [snapshotIds] are the Bluetooth inputs available now, to rebase the
     * context even when the event is absorbed.
     */
    data class RouteNewDeviceAvailable(val justArrivedId: String?, val snapshotIds: Set<String>) : AudioRouteEvent {
        override val shortName get() = "routeNewDevice(${justArrivedId ?: "none"})"
    }

    /**
     * An input device of the route left. [bluetoothLeaverIds] are the Bluetooth inputs of the route that
     * died (empty if there was none); [snapshotIds] are the Bluetooth inputs available now: without
     * rebasing them here, the one that left would stay "known" and would not count as just arrived when
     * it comes back.
     */
    data class RouteDeviceLost(val bluetoothLeaverIds: Set<String>, val snapshotIds: Set<String>) : AudioRouteEvent {
        override val shortName get() = "routeDeviceLost(bt:${bluetoothLeaverIds.size})"
    }

    data class InterruptionBegan(val cause: AudioInterruptionCause) : AudioRouteEvent {
        override val shortName get() = "interruptionBegan($cause)"
    }

    data class InterruptionEnded(val shouldResume: Boolean, val appActive: Boolean) : AudioRouteEvent {
        override val shortName get() = "interruptionEnded(resume:$shouldResume,active:$appActive)"
    }

    data object AppBecameActive : AudioRouteEvent {
        override val shortName get() = "appBecameActive"
    }

    data object MediaServicesReset : AudioRouteEvent {
        override val shortName get() = "mediaServicesReset"
    }

    /** The input device died (on Android, a read error of the recorder). */
    data object InputDeviceDied : AudioRouteEvent {
        override val shortName get() = "inputDeviceDied"
    }

    // Internal (the handler and the timers)

    data class StartSucceeded(val routeHasBluetooth: Boolean) : AudioRouteEvent {
        override val shortName get() = "startSucceeded(bt:$routeHasBluetooth)"
    }

    data class StartFailed(val micHeld: Boolean) : AudioRouteEvent {
        override val shortName get() = "startFailed(micHeld:$micHeld)"
    }

    data object TeardownCompleted : AudioRouteEvent {
        override val shortName get() = "teardownCompleted"
    }

    data object CoalesceTimerFired : AudioRouteEvent {
        override val shortName get() = "coalesceTimerFired"
    }

    data class SettleTimerFired(val outcome: BluetoothSettleOutcome) : AudioRouteEvent {
        override val shortName get() = "settleTimerFired"
    }

    data object RetryTimerFired : AudioRouteEvent {
        override val shortName get() = "retryTimerFired"
    }

    data class BtHandoffCheckFired(val idleBluetoothAvailable: Boolean) : AudioRouteEvent {
        override val shortName get() = "btHandoffCheckFired(idle:$idleBluetoothAvailable)"
    }

    /** The watchdog saw no audio delivered for too long while capturing. */
    data object WatchdogTapStale : AudioRouteEvent {
        override val shortName get() = "watchdogTapStale"
    }

    /**
     * The microphone permission was revoked while capturing, found by the watchdog through absolute
     * silence. Silence with the permission granted produces no event.
     */
    data object MicPermissionRevoked : AudioRouteEvent {
        override val shortName get() = "micPermissionRevoked"
    }
}
