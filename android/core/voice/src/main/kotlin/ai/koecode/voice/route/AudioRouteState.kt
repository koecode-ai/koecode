// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.route

/**
 * Why capture is suspended (Swift's `AudioSuspensionCause`, apple/Shared/AudioFSM).
 *
 * Swift's `systemSleep` (macOS sleep and fast user switching) is not ported: Android has no such event,
 * so nothing would produce it.
 */
enum class AudioSuspensionCause(
    /** Swift's `rawValue`, used by the debug log. */
    val rawValue: String,
) {
    /** Another app took the audio (a call, the assistant, an app with priority). */
    Interruption("interruption"),
    ;

    override fun toString(): String = rawValue
}

/** Why capture failed; only a new activation by the user gets out of it (Swift's `AudioFailureReason`). */
enum class AudioFailureReason(
    /** Swift's `rawValue`, used by the debug log. */
    val rawValue: String,
) {
    /** Another app holds the microphone. */
    MicHeldByOtherApp("micHeldByOtherApp"),

    /** The 3 start retries ran out. */
    RetriesExhausted("retriesExhausted"),

    /** The microphone permission was revoked with voice on. */
    PermissionRevoked("permissionRevoked"),
    ;

    override fun toString(): String = rawValue
}

/**
 * The states of the audio route machine: the life cycle of the capture (session, recorder, restarts,
 * Bluetooth). Swift's `AudioRouteState`.
 * [toString] is Swift's `description` (`idle`, `suspended(interruption)`…).
 */
sealed interface AudioRouteState {
    /** Voice off, audio session inactive. */
    data object Idle : AudioRouteState {
        override fun toString(): String = "idle"
    }

    /**
     * A start in flight (configure the session and start the recorder, asynchronous). It absorbs the route
     * events that arrive halfway through the start.
     */
    data object Starting : AudioRouteState {
        override fun toString(): String = "starting"
    }

    /** The recorder runs and delivers audio. */
    data object Capturing : AudioRouteState {
        override fun toString(): String = "capturing"
    }

    /** Teardown and restart retries in progress. */
    data object Restarting : AudioRouteState {
        override fun toString(): String = "restarting"
    }

    /** Frozen by an interruption (a call): every route, recorder and watchdog event is dropped. */
    data class Suspended(val cause: AudioSuspensionCause) : AudioRouteState {
        override fun toString(): String = "suspended($cause)"
    }

    /**
     * The 2.5 s window after losing the Bluetooth route: restarts are frozen until the disconnection
     * cascade settles and it can be told whether another device stole it or the user handed
     * over or took the headphones off.
     */
    data object SettlingRouteLoss : AudioRouteState {
        override fun toString(): String = "settlingRouteLoss"
    }

    /** A terminal failure; only a new activation by the user recovers from it. */
    data class Failed(val reason: AudioFailureReason) : AudioRouteState {
        override fun toString(): String = "failed($reason)"
    }

    /** Whether capture is alive or trying to be. */
    val isActive: Boolean
        get() = this !is Idle && this !is Failed

    /** Whether route and recorder events are ignored (restarts frozen). */
    val isFrozen: Boolean
        get() = this is Suspended || this is SettlingRouteLoss
}
