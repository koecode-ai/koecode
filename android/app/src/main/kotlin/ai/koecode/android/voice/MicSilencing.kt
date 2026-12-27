// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.route.AudioInterruptionCause
import ai.koecode.voice.route.AudioRouteEvent

/**
 * Another app with priority silencing our recorder (an assistant, a voice recorder), as route events for the
 * `AudioRouteController`: [silenced] → `InterruptionBegan(Call)`, and [unsilenced], once that app lets go of
 * the mic → `InterruptionEnded`, so the route restarts on its own.
 *
 * The end says `appActive = true` even with the app in the background: while voice mode is on, `VoiceService`
 * (a foreground service of type microphone) keeps the mic ours, so a capture starts in the background as any
 * other restart does (a lost headset, say). The iPhone's rule, wait for the foreground, is for its sessions,
 * which cannot start there.
 *
 * A call has its own events (the audio mode, in `AndroidAudioRoutes`): silenced during one sends nothing, and
 * a call that begins after the silencing takes it over ([callBegan]), so its end restarts once, not twice.
 *
 * Voice thread only (the recorder's callbacks and the mode listener run there).
 */
internal class MicSilencing(private val events: (AudioRouteEvent) -> Unit) {
    /** We sent `InterruptionBegan` for a silencing, and no end yet. */
    private var interrupted = false

    /** The recorder now gets only zeros; [inCall] when a call already interrupted the route. */
    fun silenced(inCall: Boolean) {
        if (inCall) return
        interrupted = true
        events(AudioRouteEvent.InterruptionBegan(AudioInterruptionCause.Call))
    }

    /** The recorder hears again: the app that held the mic let go. */
    fun unsilenced() {
        if (!interrupted) return
        interrupted = false
        events(AudioRouteEvent.InterruptionEnded(shouldResume = true, appActive = true))
    }

    /** A call began: its end restarts the route. */
    fun callBegan() {
        interrupted = false
    }
}
