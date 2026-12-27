// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.adapter.VoiceAudioFailure
import ai.koecode.voice.route.AudioRouteFailureMessage
import ai.koecode.voice.spoken.SpokenText
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The spoken phrases follow the voice's language, whatever the interface's: the same [VoicePhrases] speaks Spanish,
 * English or French as the voice setting changes, from the spoken.json the app packages (the catalog's area `spoken`).
 */
@RunWith(AndroidJUnit4::class)
class VoicePhrasesTest {
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private var locale: Locale = Locale.forLanguageTag("es-ES")
    private val phrases = VoicePhrases(context) { locale }

    @Test
    fun permissionPromptsSpeakTheVoicesLanguage() {
        assertEquals("Necesito permiso para editar. Di: permitir, cancelar, o siempre.", phrases.permissionPrompt("Edit", allowAlways = true))
        assertEquals("Necesito permiso para mcp__x. Di: permitir o cancelar.", phrases.permissionPrompt("mcp__x", allowAlways = false))
        assertEquals("No entendí. Di: permitir o cancelar.", phrases.permissionNotUnderstood(allowAlways = false))
        assertEquals("Compactando sesión.", phrases.compacting())

        locale = Locale.US
        assertEquals("I need permission to run. Say: allow, cancel, or always.", phrases.permissionPrompt("Bash", allowAlways = true))
        assertEquals("I didn't understand. Say: allow, cancel, or always.", phrases.permissionNotUnderstood(allowAlways = true))
        assertEquals("You said: hola", phrases.testResponse("hola"))
        assertEquals("I need permission to read a.txt. Say: allow or cancel.", phrases.permissionMessage("Read", "a.txt", allowAlways = false))
    }

    @Test
    fun everyLanguageOfTheVoiceSpeaksItsOwn() {
        locale = Locale.FRANCE
        assertEquals("Compactage de la session.", phrases.compacting())
        assertEquals("Bonjour, ceci est un test de voix en français.", phrases.testPhrase())
        // A Hebrew Locale built with the old code «iw» is the catalog's «he».
        locale = Locale.forLanguageTag("iw")
        assertEquals(SpokenText().testPhrase("he"), phrases.testPhrase())
    }

    @Test
    fun aLanguageTheVoiceDoesNotHaveSaysTheCatalogsFallback() {
        locale = Locale.forLanguageTag("xx")
        assertEquals("Compacting session.", phrases.compacting())
        assertEquals("1, 2, 3, 4, 5, 6, 7, 8, 9, 10.", phrases.testPhrase())
    }

    @Test
    fun theQuestionIsReadWithItsOptionsNumbered() {
        assertEquals("¿Cuál?\n\n1. A.\n\n2. B.", phrases.question("¿Cuál?", listOf("A", "B")))
    }

    @Test
    fun failuresAreShownInTheInterfacesLanguage() {
        assertEquals(
            context.getString(ai.koecode.android.R.string.voice_transcription_timeout),
            phrases.describe(VoiceAudioFailure.TranscriptionTimeout),
        )
        // The recognizer's own words never show: «empty transcription» becomes the localized text.
        assertEquals(
            context.getString(ai.koecode.android.R.string.could_not_transcribe),
            phrases.describe(VoiceAudioFailure.TranscriptionFailed("empty transcription")),
        )
        assertEquals(
            context.getString(ai.koecode.android.R.string.mic_in_use_by_other_app),
            phrases.describe(VoiceAudioFailure.Route(AudioRouteFailureMessage.MicInUseByOtherApp)),
        )
    }
}
