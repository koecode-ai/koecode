// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.R

import ai.koecode.android.feature.voice.languageName
import ai.koecode.android.feature.voice.voiceDetail
import ai.koecode.android.feature.voice.voiceName
import ai.koecode.voice.speech.TtsVoice
import android.speech.tts.Voice
import androidx.compose.foundation.layout.Column
import androidx.compose.material3.Text
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The voices as the settings name them: never by the engine's id. */
@RunWith(AndroidJUnit4::class)
class VoiceNamesTest {
    @get:Rule
    val compose = createComposeRule()
    private val context = InstrumentationRegistry.getInstrumentation().targetContext

    private val es = Locale.forLanguageTag("es-ES")
    private val local = TtsVoice("es-es-x-eed-local", "es-es-x-eed-local", es, Voice.QUALITY_HIGH, requiresNetwork = false)
    private val network = TtsVoice("es-es-x-eed-network", "es-es-x-eed-network", es, Voice.QUALITY_VERY_HIGH, requiresNetwork = true)
    private val other = TtsVoice("es-es-x-eea-local", "es-es-x-eea-local", es, Voice.QUALITY_NORMAL, requiresNetwork = false)

    @Test
    fun aVoiceIsNamedByItsLanguageALetterAndHowItSpeaks() {
        val letters = TtsVoice.letters(listOf(local, network, other))
        compose.setContent {
            Column {
                Text(voiceName(local, letters))
                Text(voiceName(network, letters))
                Text(voiceName(local, emptyMap()))
                Text(voiceDetail(local))
                Text(voiceDetail(network))
            }
        }
        val language = es.languageName()
        // The language and the country, in the user's language: «Español (España)», «Spanish (Spain)».
        assertTrue(language, language.contains(es.getDisplayCountry(Locale.getDefault())))
        // Both deliveries of «eed» are the second voice: B.
        assertEquals(2, compose.onAllNodes(hasText(context.getString(R.string.voice_name, language, "B"))).fetchSemanticsNodes().size)
        compose.onNodeWithText(language).assertIsDisplayed()
        compose.onNodeWithText(detail(R.string.voice_offline, R.string.voice_quality_high)).assertIsDisplayed()
        compose.onNodeWithText(detail(R.string.voice_needs_internet, R.string.voice_quality_very_high)).assertIsDisplayed()
        compose.onNodeWithText("es-es-x-eed", substring = true).assertDoesNotExist()
    }

    private fun detail(delivery: Int, quality: Int) =
        context.getString(R.string.dot_joined, context.getString(delivery), context.getString(quality))

}
