// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.route

/**
 * What conditions the audio route transitions without being a state. Immutable: the transitions return a
 * changed copy.
 */
data class AudioRouteContext(
    /** Start retries used (at most [AudioRouteTransitions.MAX_START_RETRIES]). */
    val retryCount: Int = 0,
    /** The interruption ended with the app in the background: the restart waits for `AppBecameActive`. */
    val resumeOnForeground: Boolean = false,
    /** The Bluetooth inputs already known: the base of the "last one wins" diff. */
    val knownBluetoothInputIds: Set<String> = emptySet(),
    /** The Bluetooth inputs of the route that died (while settling): a real handover is a different one. */
    val bluetoothLeaverIds: Set<String> = emptySet(),
    /** Play the ready tone on the next successful start (a Bluetooth handoff restart). */
    val pendingReadyTone: Boolean = false,
    /** Where the start in progress comes from: decides `NotifyRecovered` and the handoff safety net. */
    val startOrigin: AudioStartOrigin = AudioStartOrigin.User,
    /** Capture (or a restart) was running when the suspension came: decides whether its end restarts. */
    val wasRecordingAtSuspension: Boolean = false,
    /** Voice was told `NotifyInterrupted` and the route is still to tell it `NotifyRecovered`. */
    val isInterrupted: Boolean = false,
) {
    companion object {
        val Initial = AudioRouteContext()
    }
}
