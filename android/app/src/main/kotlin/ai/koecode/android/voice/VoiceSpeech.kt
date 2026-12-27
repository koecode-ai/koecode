// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.speech.TtsVoice
import android.content.Context
import java.util.Locale
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * The TTS as Settings › Conversation uses it: the voices to choose from, and «Probar voz» with
 * the test phrase of the language.
 */
interface VoiceSpeech {
    /** The engine's installed voices, of every language (unordered: [TtsVoice.ordered] sorts them). */
    suspend fun voices(): List<TtsVoice>

    /** Speaks [text] with [settings] until it ends; cancelling the caller stops it. */
    suspend fun say(text: String, settings: SpeechSettings)

    /** The test phrase, in [locale]'s language. */
    fun testPhrase(locale: Locale): String

    companion object {
        /** Over voice's TTS engine ([VoiceAudioGraph.ttsEngine]) and its [VoiceAudioGraph.speaker]. */
        fun of(context: Context, voice: () -> VoiceAudioGraph): VoiceSpeech = object : VoiceSpeech {
            private val appContext = context.applicationContext

            // The engine binds and lists its voices blocking: never on the main thread.
            override suspend fun voices(): List<TtsVoice> = withContext(Dispatchers.IO) { voice().ttsEngine.voices() }

            override suspend fun say(text: String, settings: SpeechSettings) {
                voice().speaker.say(text, settings)
            }

            override fun testPhrase(locale: Locale): String = VoicePhrases(appContext) { locale }.testPhrase()
        }
    }
}
