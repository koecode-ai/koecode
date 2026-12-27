// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.speech

import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.audio.PlaybackEnd
import java.util.Locale
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals

class TextToSpeechEngineTest {
    private fun voice(name: String, locale: String, quality: Int, network: Boolean = false) =
        TtsVoice(id = name, name = name, locale = Locale.forLanguageTag(locale), quality = quality, requiresNetwork = network)

    @Test
    fun voicesAreOrderedOfflineFirstThenByQualityThenByName() {
        val voices = listOf(
            voice("es-cloud-best", "es-ES", 500, network = true),
            voice("es-b", "es-ES", 300),
            voice("es-a", "es-ES", 300),
            voice("es-best", "es-ES", 400),
            voice("es-cloud", "es-ES", 300, network = true),
        )
        assertEquals(
            listOf("es-best", "es-a", "es-b", "es-cloud-best", "es-cloud"),
            TtsVoice.ordered(voices).map { it.name },
        )
    }

    private val es = Locale.forLanguageTag("es-ES")

    /** Google's es-ES: two voices, each local and over the network; the engine's default is a network one. */
    private val google = listOf(
        voice("es-es-x-eea-local", "es-ES", 400),
        voice("es-es-x-eea-network", "es-ES", 400, network = true),
        voice("es-es-x-eed-local", "es-ES", 300),
        voice("es-es-x-eed-network", "es-ES", 500, network = true),
        voice("es-us-x-sfb-local", "es-US", 400),
    )

    @Test
    fun theVoiceThatSpeaksIsLocalUnlessANetworkOneWasChosenAndThereIsInternet() {
        fun speaking(chosen: String?, engineDefault: String?, online: Boolean) =
            TtsVoice.speaking(google, es, chosen, engineDefault, online)?.id
        // Nothing chosen: the engine's default when it is local, else the best local one of the language.
        assertEquals("es-es-x-eed-local", speaking(null, "es-es-x-eed-local", online = true))
        assertEquals("es-es-x-eea-local", speaking(null, "es-es-x-eed-network", online = true))
        assertEquals("es-es-x-eea-local", speaking(null, null, online = true))
        // A chosen local voice, always; a chosen network one with internet, and its local delivery without.
        assertEquals("es-es-x-eed-local", speaking("es-es-x-eed-local", null, online = false))
        assertEquals("es-es-x-eed-network", speaking("es-es-x-eed-network", null, online = true))
        assertEquals("es-es-x-eed-local", speaking("es-es-x-eed-network", null, online = false))
        // A chosen voice no longer installed, or of another language: as if none were chosen.
        assertEquals("es-es-x-eea-local", speaking("gone", null, online = true))
        assertEquals("es-es-x-eea-local", speaking("es-us-x-sfb-local", null, online = true))
        // A country without voices of its own (es-MX): those of its language, the engine's default first.
        val mx = Locale.forLanguageTag("es-MX")
        assertEquals("es-us-x-sfb-local", TtsVoice.speaking(google, mx, null, "es-us-x-sfb-local", online = true)?.id)
        assertEquals("es-es-x-eea-local", TtsVoice.speaking(google, mx, null, "es-es-x-eed-network", online = true)?.id)
        // A chosen network voice without a local delivery, offline: the best local one.
        val onlyNetwork = google + voice("es-es-x-eef-network", "es-ES", 500, network = true)
        assertEquals("es-es-x-eea-local", TtsVoice.speaking(onlyNetwork, es, "es-es-x-eef-network", null, online = false)?.id)
        // No local voice of the language: the engine's default speaks.
        assertEquals(null, TtsVoice.speaking(google.filter { it.requiresNetwork }, es, null, null, online = false))
    }

    @Test
    fun voicesOfALanguageGetALetterSharedByTheirLocalAndNetworkDelivery() {
        val voices = TtsVoice.ordered(google, es)
        assertEquals(mapOf("es-es-x-eea" to "A", "es-es-x-eed" to "B"), TtsVoice.letters(voices))
        assertEquals("es-es-x-eea", voices.first().code)
        assertEquals(emptyMap(), TtsVoice.letters(voices.filter { it.code == "es-es-x-eea" }))
        val many = (1..28).map { voice("v%02d".format(it), "es-ES", 300) }
        assertEquals("Z", TtsVoice.letters(many)["v26"])
        assertEquals("27", TtsVoice.letters(many)["v27"])
    }

    @Test
    fun voicesCanBeFilteredByLanguageWithOrWithoutRegion() {
        val voices = listOf(
            voice("es-es", "es-ES", 300),
            voice("es-mx", "es-MX", 400),
            voice("en-us", "en-US", 500),
        )
        assertEquals(listOf("es-mx", "es-es"), TtsVoice.ordered(voices, Locale.forLanguageTag("es")).map { it.name })
        assertEquals(listOf("es-es"), TtsVoice.ordered(voices, Locale.forLanguageTag("es-ES")).map { it.name })
    }

    @Test
    fun speedStaysWithinTheIphoneRange() {
        assertEquals(1.0f, SpeechSettings(es).speed)
        assertEquals(0.5f, SpeechSettings(es, speed = 0.1f).speed)
        assertEquals(2.0f, SpeechSettings(es, speed = 3f).speed)
        assertEquals(1.25f, SpeechSettings(es, speed = 1.25f).speed)
        assertEquals(1.0f, SpeechSettings(es, speed = Float.NaN).speed)
        assertEquals(2.0f, SpeechSettings(es).copy(speed = 9f).speed)
        assertEquals(SpeechSettings(es, "v", 3f), SpeechSettings(es, "v", 2f))
        assertNotEquals(SpeechSettings(es, "v"), SpeechSettings(es, "w"))
    }

    @Test
    fun clipsCompareByContentAndKnowTheirDuration() {
        assertEquals(PcmClip(shortArrayOf(1, 2), 16_000), PcmClip(shortArrayOf(1, 2), 16_000))
        assertNotEquals(PcmClip(shortArrayOf(1, 2), 16_000), PcmClip(shortArrayOf(1, 2), 24_000))
        assertEquals(500, PcmClip(ShortArray(12_000), 24_000).durationMs)
        assertEquals(1_080, PlaybackEnd(completed = true, endedAtMs = 1_000, outputLatencyMs = 80).audibleEndMs)
    }
}
