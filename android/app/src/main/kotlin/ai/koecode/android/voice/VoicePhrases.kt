// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.R
import ai.koecode.android.text.engineText
import ai.koecode.koewire.Text
import ai.koecode.voice.adapter.VoiceAudioFailure
import ai.koecode.voice.answer.SpokenAnswers
import ai.koecode.voice.route.AudioRouteFailureMessage
import ai.koecode.voice.spoken.SpokenText
import android.content.Context
import android.content.res.Configuration
import android.content.res.Resources
import androidx.annotation.StringRes
import java.util.Locale

/**
 * The phrases voice mode says and the texts of its failures (Swift's `VoiceLocalization` and the `L10n` keys
 * the adapter uses).
 *
 * The spoken phrases come from the common catalog's area `spoken` ([SpokenText], over the spoken.json the build
 * generates), in the voice's language, [voiceLocale], not the interface's: a phone in English speaks Spanish when
 * the user chose es-ES for voice, and French when the voice speaks French. A language the voice does not have says
 * what the catalog's rule gives it (assets/texts/README.md, «The voice: `spoken`»). The engine's texts follow the
 * voice's language too (a configuration context with that `Locale`, one per language, cached). The failures
 * ([describe]) are shown, not spoken, so they follow the interface, as on the iPhone.
 *
 * Thread-safe: the voice thread speaks, the interface shows the failures.
 */
class VoicePhrases(
    context: Context,
    private val voiceLocale: () -> Locale,
) : SpokenPhrases {
    private val appContext = context.applicationContext
    private val spoken = SpokenText()
    private val byLocale = HashMap<Locale, Resources>()

    private fun voiceResources(): Resources {
        val locale = voiceLocale()
        return synchronized(byLocale) {
            byLocale.getOrPut(locale) {
                val configuration = Configuration(appContext.resources.configuration).apply { setLocale(locale) }
                appContext.createConfigurationContext(configuration).resources
            }
        }
    }

    /** The voice's language as the catalog names it: «es» for es-ES, «he» for a Hebrew Locale built as «iw». */
    private fun language(): String = SpokenAnswers.languageCode(voiceLocale().toLanguageTag())

    /**
     * The permission prompt of [tool] with the answers on offer (Swift's `permissionMessage` with no detail,
     * as the adapter calls it): the tool's phrase, then the answers on offer.
     */
    override fun permissionPrompt(tool: String, allowAlways: Boolean): String = permissionMessage(tool, null, allowAlways)

    /** The permission request of [tool], naming [detail] (a file, a command) when there is one. */
    fun permissionMessage(tool: String, detail: String?, allowAlways: Boolean): String =
        spoken.permissionMessage(tool, detail, language(), allowAlways)

    /** The answers on offer: with «always», or without it when it is not on offer. */
    fun permissionOptions(allowAlways: Boolean): String = spoken.permissionOptions(language(), allowAlways)

    /** That the answer was not understood, and the options again. */
    override fun permissionNotUnderstood(allowAlways: Boolean): String = spoken.permissionNotUnderstood(language(), allowAlways)

    /** The question with its options numbered (Swift's `speakCurrentQuestion`). */
    override fun question(question: String, labels: List<String>): String = SpokenAnswers.questionPrompt(question, labels)

    /** A text of the engine (a permission's message) in the voice's language, as the screen shows it in its own. */
    fun engineText(text: Text): String = voiceResources().engineText(text)

    /** That the agent compacts its conversation. */
    override fun compacting(): String = spoken.compactingSession(language())

    /** The voice test: the call to speak, what it heard read back, and the phrase that tries a voice. */
    fun speakNow(): String = spoken.speakNow(language())

    fun testResponse(heard: String): String = spoken.testResponse(heard, language())

    fun testPhrase(): String = spoken.testPhrase(language())

    /** The text of a failure of the voice services, in the interface's language (`VoiceAudioAdapter`'s `describe`). */
    override fun describe(failure: VoiceAudioFailure): String = when (failure) {
        is VoiceAudioFailure.NoRecognizer -> appContext.getString(R.string.voice_no_recognizer_language_pack)
        is VoiceAudioFailure.RecognizerFailed, is VoiceAudioFailure.VadFailed -> appContext.getString(R.string.voice_init_failed)
        VoiceAudioFailure.TranscriptionTimeout -> appContext.getString(R.string.voice_transcription_timeout)
        is VoiceAudioFailure.TranscriptionFailed -> appContext.getString(R.string.could_not_transcribe)
        is VoiceAudioFailure.Route -> describe(failure.message)
    }

    /** The text of a failure of the audio route (Swift's `notifyRecoveryFailed` handler). */
    fun describe(message: AudioRouteFailureMessage): String = appContext.getString(routeFailureText(message))

    companion object {
        @StringRes
        fun routeFailureText(message: AudioRouteFailureMessage): Int = when (message) {
            AudioRouteFailureMessage.MicInUseByOtherApp -> R.string.mic_in_use_by_other_app
            AudioRouteFailureMessage.AudioRecoveryFailed -> R.string.voice_audio_recovery_failed
            AudioRouteFailureMessage.MicPermissionRevoked -> R.string.no_mic_permission
        }
    }
}

/**
 * What voice mode says and shows (the phrases of [VoicePhrases]), so the voice coordinator needs no Android
 * resources and its tests can give fixed texts.
 */
interface SpokenPhrases {
    /** The permission prompt of [tool] with the answers on offer. */
    fun permissionPrompt(tool: String, allowAlways: Boolean): String

    /** That the answer was not understood, and the options again. */
    fun permissionNotUnderstood(allowAlways: Boolean): String

    /** A question with its options numbered. */
    fun question(question: String, labels: List<String>): String

    /** That the agent compacts its conversation. */
    fun compacting(): String

    /** The text of a failure of the voice services, shown to the user. */
    fun describe(failure: VoiceAudioFailure): String
}
