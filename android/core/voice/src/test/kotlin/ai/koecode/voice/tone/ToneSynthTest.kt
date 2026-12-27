// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.tone

import kotlin.math.abs
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** [ToneSynth]: every tone, its volume and the switches. */
class ToneSynthTest {
    private val rate = 48_000
    private val synth = ToneSynth(rate)
    private val full = ToneSettings(feedbackVolume = 1f, toolVolume = 1f, processingVolume = 1f)

    /** Frequency of a stretch of samples from its zero crossings. */
    private fun frequency(samples: ShortArray, from: Int, to: Int): Double {
        var crossings = 0
        for (i in from + 1 until to) if ((samples[i - 1] < 0) != (samples[i] < 0)) crossings++
        return crossings / 2.0 / ((to - from).toDouble() / rate)
    }

    @Test
    fun theTonesAreTheIphones() {
        assertEquals(listOf(440.0, 880.0), Tone.Ready.frequencies)
        assertEquals(listOf(880.0, 440.0), Tone.Sent.frequencies)
        assertEquals(listOf(1200.0), Tone.Tool.frequencies)
        assertEquals(listOf(220.0, 200.0, 220.0, 200.0), Tone.Processing.frequencies)
        assertEquals(listOf(440.0, 330.0), Tone.Reconnect.frequencies)
        assertEquals(listOf(880.0, 1175.0), Tone.SessionDone.frequencies)
        assertEquals(listOf(659.0, 494.0, 330.0), Tone.ListeningClosed.frequencies)
        assertEquals(
            mapOf(
                Tone.Ready to 0.8f, Tone.Sent to 0.8f, Tone.Tool to 0.8f, Tone.Processing to 0.4f,
                Tone.Reconnect to 0.5f, Tone.SessionDone to 0.5f, Tone.ListeningClosed to 0.5f,
            ),
            Tone.entries.associateWith { it.level },
        )
        assertEquals("tone.sessiondone", Tone.SessionDone.kind)
        assertEquals("tone.listeningclosed", Tone.ListeningClosed.kind)
    }

    @Test
    fun lengthsFollowTheNotes() {
        val expectedMs = mapOf(
            Tone.Ready to 240, Tone.Sent to 240, Tone.Tool to 50, Tone.Processing to 320,
            Tone.Reconnect to 200, Tone.SessionDone to 200, Tone.ListeningClosed to 360,
        )
        for (tone in Tone.entries) {
            val clip = assertNotNull(synth.render(tone, full))
            assertEquals(rate, clip.sampleRate)
            assertEquals(synth.samplesPerNote(tone) * tone.frequencies.size, clip.samples.size, "$tone")
            assertEquals(expectedMs.getValue(tone).toLong(), clip.durationMs, "$tone")
        }
        assertEquals(1_920, ToneSynth(16_000).samplesPerNote(Tone.Ready))
    }

    @Test
    fun everyNoteHasItsFrequency() {
        for (tone in Tone.entries) {
            val clip = assertNotNull(synth.render(tone, full)).samples
            val perNote = synth.samplesPerNote(tone)
            tone.frequencies.forEachIndexed { n, expected ->
                // The middle half of the note: the envelope is near zero at the edges.
                val from = n * perNote + perNote / 4
                val to = n * perNote + 3 * perNote / 4
                // Counting crossings resolves to about one per window: 25 Hz on a 40 ms window.
                val tolerance = maxOf(expected * 0.03, rate.toDouble() / (to - from))
                assertEquals(expected, frequency(clip, from, to), tolerance, "$tone note $n")
            }
        }
    }

    @Test
    fun envelopeStartsAndEndsSilentAndPeaksAtLevelTimesVolume() {
        for (tone in Tone.entries) {
            for (volume in listOf(1f, 0.5f)) {
                val settings = ToneSettings(feedbackVolume = volume, toolVolume = volume, processingVolume = volume)
                val clip = assertNotNull(synth.render(tone, settings)).samples
                val perNote = synth.samplesPerNote(tone)
                for (n in tone.frequencies.indices) {
                    assertEquals(0, clip[n * perNote].toInt(), "$tone note $n starts silent")
                    assertTrue(abs(clip[(n + 1) * perNote - 1].toInt()) < 400, "$tone note $n ends silent")
                }
                val peak = clip.maxOf { abs(it.toInt()) }
                val expected = tone.level * volume * Short.MAX_VALUE
                assertTrue(peak <= expected + 1, "$tone at $volume: peak $peak > $expected")
                assertTrue(peak > expected * 0.95, "$tone at $volume: peak $peak < $expected")
            }
        }
    }

    @Test
    fun eachToneFollowsItsVolume() {
        val settings = ToneSettings(feedbackVolume = 0.8f, toolVolume = 0.4f, processingVolume = 0.2f)
        fun peak(tone: Tone) = assertNotNull(synth.render(tone, settings)).samples.maxOf { abs(it.toInt()) }
        fun fullPeak(tone: Tone) = assertNotNull(synth.render(tone, full)).samples.maxOf { abs(it.toInt()) }
        for (tone in listOf(Tone.Ready, Tone.Sent, Tone.Reconnect, Tone.SessionDone)) {
            assertEquals(fullPeak(tone) * 0.8, peak(tone).toDouble(), 2.0, "$tone")
        }
        assertEquals(fullPeak(Tone.Tool) * 0.4, peak(Tone.Tool).toDouble(), 2.0)
        assertEquals(fullPeak(Tone.Processing) * 0.2, peak(Tone.Processing).toDouble(), 2.0)
    }

    @Test
    fun theDefaultsAreTheIphones() {
        val defaults = ToneSettings()
        assertTrue(defaults.enabled)
        assertEquals(0.8f, defaults.volumeOf(Tone.Ready))
        assertEquals(0.7f, defaults.volumeOf(Tone.Tool))
        assertEquals(0.7f, defaults.volumeOf(Tone.Processing))
        assertEquals(1f, ToneSettings(feedbackVolume = 4f).feedbackVolume)
        assertEquals(0f, ToneSettings(toolVolume = -1f).toolVolume)
        assertEquals(0f, ToneSettings(processingVolume = Float.NaN).processingVolume)
    }

    @Test
    fun theSwitchSilencesEverything() {
        val off = ToneSettings(enabled = false)
        for (tone in Tone.entries) assertNull(synth.render(tone, off), "$tone")
    }

    @Test
    fun aZeroVolumeSilencesItsTones() {
        val noTools = ToneSettings(toolVolume = 0f)
        assertNull(synth.render(Tone.Tool, noTools))
        assertNotNull(synth.render(Tone.Ready, noTools))
    }

    @Test
    fun aMutedSpeakerOnlyKeepsReadyAndSent() {
        val audible = Tone.entries.filter { synth.render(it, full, speakerMuted = true) != null }
        assertEquals(listOf(Tone.Ready, Tone.Sent), audible)
    }

    @Test
    fun renderingIsRepeatable() {
        assertEquals(synth.render(Tone.Ready, full), synth.render(Tone.Ready, full))
    }
}
