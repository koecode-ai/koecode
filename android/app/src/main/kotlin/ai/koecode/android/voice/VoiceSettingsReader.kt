// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.settings.VoicePreferences
import ai.koecode.voice.adapter.VoiceAudioSettings
import ai.koecode.voice.answer.SpokenAnswers
import java.util.Locale
import kotlinx.coroutines.flow.StateFlow

/**
 * The user's voice settings as the voice machines read them: [current] turns the latest [preferences] into
 * [VoiceAudioSettings] at each use, from any thread, so a change in Settings › Voice applies from the next
 * utterance, sentence or tone without restarting voice (iPhone: `applyVoiceSettings` on each change).
 *
 * @param defaultLocale the language when the user chose none: the device's, read again each time.
 * @param vocabulary the permission words of a language, for the recognizer's bias.
 */
class VoiceSettingsReader(
    private val preferences: StateFlow<VoicePreferences>,
    private val defaultLocale: () -> Locale = Locale::getDefault,
    private val vocabulary: (Locale) -> List<String> = { SpokenAnswers.vocabulary(it.language) },
) {
    private class Cached(val preferences: VoicePreferences, val locale: Locale, val settings: VoiceAudioSettings)

    @Volatile private var cached: Cached? = null

    /** The language of the recognizer, the TTS and the spoken phrases now. */
    fun locale(): Locale = preferences.value.locale(defaultLocale())

    fun current(): VoiceAudioSettings {
        val prefs = preferences.value
        val locale = prefs.locale(defaultLocale())
        cached?.takeIf { it.preferences == prefs && it.locale == locale }?.let { return it.settings }
        val settings = VoiceAudioSettings(
            locale = locale,
            recognizer = prefs.recognizer,
            userSilenceSec = prefs.silenceSec,
            speech = prefs.speech(locale),
            tones = prefs.tones,
            stopVoiceOnHeadphonesLost = prefs.stopOnHeadphonesLost,
            permissionPhrases = vocabulary(locale),
        )
        cached = Cached(prefs, locale, settings)
        return settings
    }

    /** [current], speaking with Koe's voice: Koe's session's (the general one while Koe has none of its own). */
    fun koe(): VoiceAudioSettings {
        val general = current()
        val prefs = preferences.value
        if (prefs.koeVoiceId == null || prefs.koeVoiceId == prefs.voiceId) return general
        return general.copy(speech = prefs.koeSpeech(general.locale))
    }

    /** The behaviours switched in Settings › Conversation now. */
    fun behaviour(): VoiceBehaviour = VoiceBehaviour.of(preferences.value)
}
