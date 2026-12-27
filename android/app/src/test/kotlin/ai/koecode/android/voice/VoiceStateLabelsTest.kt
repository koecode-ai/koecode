// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.R
import ai.koecode.voice.fsm.VoiceState
import org.junit.Assert.assertEquals
import org.junit.Test

/** The names of the voice's states in the bar and the notification. */
class VoiceStateLabelsTest {
    @Test
    fun `each state has its name, and the mute is said apart`() {
        assertEquals(R.string.voice_phase_listening, VoiceState.ListeningReady.labelRes())
        assertEquals(R.string.voice_phase_listening, VoiceState.Capturing.labelRes())
        assertEquals(R.string.voice_phase_thinking, VoiceState.WaitingForAgent.labelRes())
        assertEquals(R.string.voice_phase_speaking, VoiceState.Speaking.labelRes())
        assertEquals(R.string.voice_phase_permission, VoiceState.AwaitingPermission.labelRes())
        // Only listening is shared, by ready and capturing.
        assertEquals(VoiceState.entries.size - 1, VoiceState.entries.map { it.labelRes() }.distinct().size)
    }
}
