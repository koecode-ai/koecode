// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.speech

import ai.koecode.voice.audio.PcmClip
import java.util.Locale

/**
 * A speech synthesizer that renders text to PCM and never plays it: [TtsQueue] plays the result on our
 * [ai.koecode.voice.audio.AudioOutput], so the app knows when speech really ends (iPhone: `TTSProvider`,
 * `AppleTTSProvider.synthesize`). In `:app`, `SystemTextToSpeech` (`synthesizeToFile`).
 */
interface TextToSpeechEngine {
    /** The voices installed or offered, in any order: [TtsVoice.ordered] sorts them for the settings. */
    fun voices(): List<TtsVoice>

    /**
     * Renders one sentence. Blocking, on a worker thread, one at a time. Throws when the engine fails or
     * [cancel] interrupts it.
     */
    fun synthesize(text: String, settings: SpeechSettings): PcmClip

    /** Interrupts the synthesis in progress, if any («skip»). */
    fun cancel()
}

/** One voice of the engine. */
data class TtsVoice(
    val id: String,
    val name: String,
    val locale: Locale,
    /** The engine's quality: higher is better (Android's `Voice.QUALITY_*`, 100–500). */
    val quality: Int,
    val requiresNetwork: Boolean,
) {
    /**
     * The voice itself, whatever its delivery: Google's engine offers most voices twice, «es-es-x-eea-local» and
     * «es-es-x-eea-network», the same voice. Another engine's id is its own.
     */
    val code: String get() = id.removeSuffix(LOCAL_SUFFIX).removeSuffix(NETWORK_SUFFIX)

    companion object {
        private const val LOCAL_SUFFIX = "-local"
        private const val NETWORK_SUFFIX = "-network"

        /**
         * The settings' order, as on the iPhone (`AppleTTSProvider`, by quality) plus our rule of no cloud:
         * offline voices first, then the best quality, then by name.
         */
        val ORDER: Comparator<TtsVoice> = compareBy<TtsVoice> { it.requiresNetwork }
            .thenByDescending { it.quality }
            .thenBy { it.name }

        /**
         * The voices for [language], ordered: those of its country, or, when its country has none (es-MX, de-AT),
         * those of its language in any country.
         */
        fun of(voices: Collection<TtsVoice>, language: Locale): List<TtsVoice> =
            ordered(voices, language).ifEmpty { ordered(voices, Locale.forLanguageTag(language.language)) }

        /** [voices] of [language] (all when null; a language without region matches every region), ordered. */
        fun ordered(voices: Collection<TtsVoice>, language: Locale? = null): List<TtsVoice> = voices
            .filter { language == null || matches(it.locale, language) }
            .sortedWith(ORDER)

        /**
         * The voice that speaks in [language]. The one chosen ([chosenId]) when it is
         * installed and, if it needs the network, the device is [online]. Otherwise a local one: the chosen voice's
         * own local delivery, the engine's default for the language ([engineDefaultId]) when it is local, or the
         * best local one; all among [of] the language. Null when there is no local voice: the engine's default speaks.
         */
        fun speaking(
            voices: Collection<TtsVoice>,
            language: Locale,
            chosenId: String?,
            engineDefaultId: String?,
            online: Boolean,
        ): TtsVoice? {
            val candidates = of(voices, language)
            val chosen = candidates.firstOrNull { it.id == chosenId }
            if (chosen != null && (!chosen.requiresNetwork || online)) return chosen
            val local = candidates.filterNot { it.requiresNetwork }
            return local.firstOrNull { chosen != null && it.code == chosen.code }
                ?: local.firstOrNull { it.id == engineDefaultId }
                ?: local.firstOrNull()
        }

        /**
         * [voices] of one language told apart by a letter, in the order of their [code]: A, B, C…, and numbers
         * past Z. The local and the network delivery of a voice share it. None when there is only one voice.
         */
        fun letters(voices: Collection<TtsVoice>): Map<String, String> {
            val codes = voices.map { it.code }.distinct().sorted()
            if (codes.size < 2) return emptyMap()
            return codes.withIndex().associate { (index, code) -> code to if (index < 26) "${'A' + index}" else "${index + 1}" }
        }

        private fun matches(voice: Locale, language: Locale): Boolean =
            voice.language == language.language && (language.country.isEmpty() || voice.country == language.country)
    }
}

/** How to speak: the language shared with the recognizer, the chosen voice and the speed. */
class SpeechSettings(
    val locale: Locale,
    /** The [TtsVoice.id] chosen, or null for the engine's default voice of [locale]. */
    val voiceId: String? = null,
    speed: Float = DEFAULT_SPEED,
) {
    /** 1.0 is the engine's normal speed; always within [MIN_SPEED]–[MAX_SPEED], as on the iPhone. */
    val speed: Float = if (speed.isNaN()) DEFAULT_SPEED else speed.coerceIn(MIN_SPEED, MAX_SPEED)

    fun copy(locale: Locale = this.locale, voiceId: String? = this.voiceId, speed: Float = this.speed) =
        SpeechSettings(locale, voiceId, speed)

    override fun equals(other: Any?): Boolean =
        other is SpeechSettings && locale == other.locale && voiceId == other.voiceId && speed == other.speed

    override fun hashCode(): Int = (locale.hashCode() * 31 + voiceId.hashCode()) * 31 + speed.hashCode()

    override fun toString(): String = "SpeechSettings(${locale.toLanguageTag()}, voice=$voiceId, speed=$speed)"

    companion object {
        const val MIN_SPEED = 0.5f
        const val MAX_SPEED = 2.0f
        const val DEFAULT_SPEED = 1.0f
    }
}
