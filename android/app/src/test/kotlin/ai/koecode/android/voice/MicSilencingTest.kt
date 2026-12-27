// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.route.AudioInterruptionCause
import ai.koecode.voice.route.AudioRouteController
import ai.koecode.voice.route.AudioRouteEffect
import ai.koecode.voice.route.AudioRouteEvent
import ai.koecode.voice.route.AudioRouteState
import ai.koecode.voice.route.AudioStartOrigin
import ai.koecode.voice.route.AudioSuspensionCause
import ai.koecode.voice.route.RecordingAudioRouteEffects
import ai.koecode.voice.time.FakeTimerScheduler
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Another app silencing our recorder: its events go to the real route machine, with the app
 * in the background all along (no `AppBecameActive`), as when an assistant or a voice recorder takes the mic
 * with the screen locked.
 */
class MicSilencingTest {
    private val effects = RecordingAudioRouteEffects()
    private val route = AudioRouteController(FakeTimerScheduler(), effects)
    private val silencing = MicSilencing(route::send)

    private val state get() = route.state.value
    private val suspended = AudioRouteState.Suspended(AudioSuspensionCause.Interruption)

    private fun capturing() {
        route.send(AudioRouteEvent.StartRequested(AudioStartOrigin.User))
        route.send(AudioRouteEvent.StartSucceeded(routeHasBluetooth = false))
        assertEquals(AudioRouteState.Capturing, state)
        effects.reset()
    }

    /** The restart the route asked for, done: teardown, the retry timer, and a recorder that starts. */
    private fun restartCompletes() {
        route.send(AudioRouteEvent.TeardownCompleted)
        route.send(AudioRouteEvent.RetryTimerFired)
        route.send(AudioRouteEvent.StartSucceeded(routeHasBluetooth = false))
    }

    @Test
    fun `a mic silenced by another app comes back when it lets go, without the app in the foreground`() {
        capturing()
        silencing.silenced(inCall = false)
        assertEquals(suspended, state)
        assertTrue(AudioRouteEffect.NotifyInterrupted in effects.executedEffects)

        silencing.unsilenced()
        // Nothing came here before, and the route stayed suspended until the app came back to the foreground.
        assertEquals(AudioRouteState.Restarting, state)
        assertTrue(AudioRouteEffect.TeardownEngine in effects.executedEffects)
        restartCompletes()
        assertEquals(AudioRouteState.Capturing, state)
        assertTrue(AudioRouteEffect.NotifyRecovered in effects.executedEffects)
    }

    @Test
    fun `silenced during a call sends nothing, the call's own events interrupt and resume`() {
        capturing()
        route.send(AudioRouteEvent.InterruptionBegan(AudioInterruptionCause.Call))
        silencing.callBegan()
        effects.reset()

        silencing.silenced(inCall = true)
        silencing.unsilenced()
        assertEquals(suspended, state)
        assertTrue(effects.executedEffects.isEmpty())
    }

    @Test
    fun `a call that begins after the silencing takes it over and its end restarts only once`() {
        capturing()
        silencing.silenced(inCall = false)
        route.send(AudioRouteEvent.InterruptionBegan(AudioInterruptionCause.Call))
        silencing.callBegan()

        route.send(AudioRouteEvent.InterruptionEnded(shouldResume = true, appActive = true))
        restartCompletes()
        assertEquals(AudioRouteState.Capturing, state)
        effects.reset()

        // The old recorder's late «hearing again» does not restart the new capture.
        silencing.unsilenced()
        assertEquals(AudioRouteState.Capturing, state)
        assertEquals(0, effects.count(AudioRouteEffect.TeardownEngine))
    }

    @Test
    fun `hearing again with no silencing before sends nothing`() {
        capturing()
        silencing.unsilenced()
        assertEquals(AudioRouteState.Capturing, state)
        assertTrue(effects.executedEffects.isEmpty())
    }
}
