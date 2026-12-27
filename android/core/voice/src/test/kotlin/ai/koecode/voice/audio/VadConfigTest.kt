// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

import kotlin.test.Test
import kotlin.test.assertEquals

/** The presets are the iPhone's `VoiceDetectionConfig`, value by value, and the user's silence is clamped like its slider. */
class VadConfigTest {
    private fun assertPreset(preset: VadPreset, silence: Double, minSpeech: Double, pre: Double, post: Double) {
        val c = preset.config
        assertEquals(silence, c.postSpeechSilenceSec, "$preset postSpeechSilenceDuration")
        assertEquals(minSpeech, c.minSpeechSec, "$preset minSpeechDuration")
        assertEquals(pre, c.preSpeechPaddingSec, "$preset preSpeechPadding")
        assertEquals(post, c.postSpeechPaddingSec, "$preset postSpeechPadding")
        assertEquals(180.0, c.maxUtteranceSec, "$preset maxUtteranceSec")
    }

    @Test
    fun presetsAreTheIphoneOnes() {
        assertPreset(VadPreset.Default, 1.5, 0.3, 0.4, 0.3)
        assertPreset(VadPreset.Fast, 0.8, 0.2, 0.3, 0.2)
        assertPreset(VadPreset.Dictation, 1.8, 0.5, 0.6, 0.5)
        assertPreset(VadPreset.Relaxed, 2.5, 0.4, 0.4, 0.5)
        assertPreset(VadPreset.Permission, 0.5, 0.1, 0.1, 0.1)
        assertEquals(VadPreset.Default.config, VadConfig())
    }

    @Test
    fun aDictationEndsAfterThreeSecondsOrTheUsersLongerSilence() {
        assertEquals(10.0, VadConfig().longSpeechSec)
        assertEquals(3.0, VadConfig().dictationSilenceSec)
        assertEquals(3.0, VadConfig.normal(0.5).dictationSilenceSec)
        assertEquals(3.0, VadConfig.normal(3.0).dictationSilenceSec)
        assertEquals(3.5, VadConfig(postSpeechSilenceSec = 3.5).dictationSilenceSec)
    }

    @Test
    fun userSilenceIsClampedToTheSliderRange() {
        assertEquals(VadConfig(), VadConfig.normal())
        assertEquals(2.2, VadConfig.normal(2.2).postSpeechSilenceSec)
        assertEquals(0.5, VadConfig.normal(0.1).postSpeechSilenceSec)
        assertEquals(3.0, VadConfig.normal(9.0).postSpeechSilenceSec)
        // Only the grace period changes.
        assertEquals(VadPreset.Default.config.copy(postSpeechSilenceSec = 2.0), VadConfig.normal(2.0))
        assertEquals(1.0, VadPreset.Fast.config.withUserSilence(1.0).postSpeechSilenceSec)
    }
}
