// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.R
import ai.koecode.state.SessionRef
import ai.koecode.voice.fsm.VoiceState
import android.view.KeyEvent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** The voice notification's content and the headset buttons. */
class VoiceNotificationTest {
    private val ref = SessionRef("e1", "s1")

    private fun content(state: VoiceState, micMuted: Boolean = false, claiming: Boolean = false) =
        VoiceNotificationContent.of(VoiceUiState(session = ref, state = state, running = true, micMuted = micMuted, claiming = claiming), "api")

    @Test
    fun `it shows the session and the state, and opens that session`() {
        val listening = content(VoiceState.ListeningReady)
        assertEquals("api", listening.sessionName)
        assertEquals(ref, listening.session)
        assertEquals(R.string.voice_phase_listening, listening.stateText)
        assertEquals(R.string.voice_phase_thinking, content(VoiceState.WaitingForAgent).stateText)
        assertEquals(R.string.voice_phase_speaking, content(VoiceState.Speaking).stateText)
        // Asked for, waiting for the other devices: starting.
        assertEquals(R.string.voice_phase_starting, content(VoiceState.Inactive, claiming = true).stateText)
    }

    @Test
    fun `muted, it says the mute and apart the session's real state, never paused`() {
        val muted = { state: VoiceState, phase: Int? ->
            VoiceNotificationContent.of(VoiceUiState(session = ref, state = state, running = true, micMuted = true), "api", phase)
        }
        // Listening with the mic muted is the session's own phase: Koe at work says it is working.
        assertEquals(R.string.processing, muted(VoiceState.ListeningReady, R.string.processing).stateText)
        assertEquals(R.string.ready, muted(VoiceState.ListeningReady, null).stateText)
        // The voice's other states keep their word.
        assertEquals(R.string.voice_phase_speaking, muted(VoiceState.Speaking, R.string.processing).stateText)

        val words = mapOf(R.string.voice_mic_muted_state to "Micrófono silenciado · %s", R.string.processing to "Procesando…")
        assertEquals("Micrófono silenciado · Procesando…", muted(VoiceState.ListeningReady, R.string.processing).text { words.getValue(it) })
        val unmuted = content(VoiceState.WaitingForAgent)
        assertEquals("Pensando", unmuted.text { if (it == R.string.voice_phase_thinking) "Pensando" else error("no mute") })
    }

    @Test
    fun `mute or unmute, skip only while speaking, and finish always`() {
        assertEquals(listOf(VoiceNotificationAction.Mute, VoiceNotificationAction.Finish), content(VoiceState.ListeningReady).actions)
        assertEquals(listOf(VoiceNotificationAction.Unmute, VoiceNotificationAction.Finish), content(VoiceState.WaitingForAgent, micMuted = true).actions)
        assertEquals(
            listOf(VoiceNotificationAction.Mute, VoiceNotificationAction.Skip, VoiceNotificationAction.Finish),
            content(VoiceState.Speaking).actions,
        )
        // In error the mic is gone: only finish.
        assertEquals(listOf(VoiceNotificationAction.Finish), content(VoiceState.Error).actions)
    }

    @Test
    fun `no button asks to unlock the phone`() {
        // Muting, skipping and finishing work on the lock screen; only approving something asks to unlock.
        assertEquals(emptyList<VoiceNotificationAction>(), VoiceNotificationAction.entries.filter { it.needsUnlock })
    }

    @Test
    fun `the session's name comes from the state, or none`() {
        assertNull(VoiceNotificationContent.of(VoiceUiState(session = ref, running = true), "  ").sessionName)
    }

    @Test
    fun `play-pause mutes or unmutes, next skips, only on the press`() {
        val down = KeyEvent.ACTION_DOWN
        assertEquals(HeadsetAction.ToggleMute, headsetAction(KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, down, 0, micMuted = false))
        assertEquals(HeadsetAction.ToggleMute, headsetAction(KeyEvent.KEYCODE_HEADSETHOOK, down, 0, micMuted = true))
        assertEquals(HeadsetAction.Skip, headsetAction(KeyEvent.KEYCODE_MEDIA_NEXT, down, 0, micMuted = false))
        // Play only unmutes, pause only mutes.
        assertEquals(HeadsetAction.ToggleMute, headsetAction(KeyEvent.KEYCODE_MEDIA_PLAY, down, 0, micMuted = true))
        assertNull(headsetAction(KeyEvent.KEYCODE_MEDIA_PLAY, down, 0, micMuted = false))
        assertEquals(HeadsetAction.ToggleMute, headsetAction(KeyEvent.KEYCODE_MEDIA_PAUSE, down, 0, micMuted = false))
        assertNull(headsetAction(KeyEvent.KEYCODE_MEDIA_PAUSE, down, 0, micMuted = true))
        // The release, a long press's repeats and other keys do nothing.
        assertNull(headsetAction(KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, KeyEvent.ACTION_UP, 0, micMuted = false))
        assertNull(headsetAction(KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, down, 1, micMuted = false))
        assertNull(headsetAction(KeyEvent.KEYCODE_VOLUME_UP, down, 0, micMuted = false))
    }
}
