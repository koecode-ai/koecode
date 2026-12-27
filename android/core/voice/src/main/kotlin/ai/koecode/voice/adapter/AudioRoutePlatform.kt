// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.audio.AudioFrameSource
import ai.koecode.voice.route.AudioInputSelection

/**
 * What [VoiceAudioAdapter] needs from the platform's audio routes to run the effects of the
 * `AudioRouteController` (Swift: the iOS branches of `SharedAudioCapture`'s route delegate). In `:app`,
 * `AndroidAudioRoutes` (`setCommunicationDevice`, `AudioDeviceCallback`…); in the tests, a fake.
 *
 * The other direction, the system's route events (`RouteNewDeviceAvailable`, `InterruptionBegan`…), goes
 * through [VoiceAudioAdapter.postRouteEvent].
 */
interface AudioRoutePlatform {
    /**
     * Gets the route ready for a capture and returns its source (the microphone, or a WAV file in the debug
     * commands). Called on the capture thread, right before [AudioFrameSource.run]. A source that cannot
     * start throws from `run` before `onStarted`, a [CaptureException] when it knows why.
     */
    fun beginCapture(): AudioFrameSource

    /** `DeactivateSession`: give the route back (clear the communication device). Voice thread. */
    fun deactivateSession()

    /** `SetPreferredInput`: which input the next capture prefers ("the last one wins"). Voice thread. */
    fun setPreferredInput(selection: AudioInputSelection)

    /** The ids of the Bluetooth inputs available now (HFP/SCO and LE Audio). Voice thread. */
    fun bluetoothInputIds(): Set<String>

    /** Whether the capture in use goes through a Bluetooth input. Voice thread. */
    fun routeHasBluetooth(): Boolean

    /** Whether the app still holds `RECORD_AUDIO` (it can be revoked while capturing). Voice thread. */
    fun hasMicPermission(): Boolean
}

/** Why a capture could not start or stopped delivering audio, as the source knows it. */
class CaptureException(val kind: Kind, message: String, cause: Throwable? = null) : Exception(message, cause) {
    enum class Kind {
        /** Another app holds the microphone (a call, a recorder with priority): `StartFailed(micHeld)`. */
        MicHeld,

        /** The recorder's server died (`ERROR_DEAD_OBJECT`): `MediaServicesReset`. */
        DeadObject,

        /** Any other failure: `StartFailed` before the start, `InputDeviceDied` after it. */
        Failed,
    }
}
