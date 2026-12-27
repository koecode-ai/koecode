// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

import ai.koecode.voice.fsm.VoiceEffect.InitializeServices
import ai.koecode.voice.fsm.VoiceEffect.StopAllServices
import ai.koecode.voice.fsm.VoiceEvent.AudioRecoveryFailed
import ai.koecode.voice.fsm.VoiceFsmRig.Companion.permission
import ai.koecode.voice.fsm.VoiceEvent.ReadyToneCompleted
import ai.koecode.voice.fsm.VoiceEvent.ServicesReady
import ai.koecode.voice.fsm.VoiceEvent.SessionSuspended
import ai.koecode.voice.fsm.VoiceEvent.UserActivatedVoice
import ai.koecode.voice.fsm.VoiceEvent.UserDeactivatedVoice
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/**
 * Turning voice on and off around errors and suspends, beyond the iPhone's tests ([VoiceFsmTest]): two
 * gaps the iPhone's table also has, closed here.
 */
class VoiceFsmLifecycleTest {
    private val rig = VoiceFsmRig()

    @Test
    fun `turning voice off from an audio error frees the services the error only paused`() {
        rig.goToListeningReady()
        rig.send(AudioRecoveryFailed("Sin micrófono"))
        assertEquals(VoiceState.Error, rig.state)
        rig.clearEffects()

        rig.send(UserDeactivatedVoice)

        assertEquals(VoiceState.Inactive, rig.state)
        assertTrue(StopAllServices in rig.effects)
    }

    @Test
    fun `a suspend while initializing does not leave the next activation suspended`() {
        rig.send(UserActivatedVoice)
        rig.send(SessionSuspended)
        assertEquals(VoiceState.Inactive, rig.state)

        rig.send(UserActivatedVoice)
        assertTrue(InitializeServices in rig.effects)
        assertFalse(rig.context.isSuspended)

        // Listening again, a permission is read aloud, not held as if the user were elsewhere.
        rig.send(ServicesReady)
        rig.send(ReadyToneCompleted)
        rig.clearEffects()
        rig.send(permission("Bash"))
        assertEquals(VoiceState.Speaking, rig.state)
    }
}
