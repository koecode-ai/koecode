// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.FakeTtsEngine
import ai.koecode.voice.adapter.FakeOutput
import ai.koecode.voice.adapter.VoiceOutput
import ai.koecode.voice.audio.PlaybackGate
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.speech.TtsQueue
import ai.koecode.voice.time.FakeClock
import ai.koecode.voice.tone.ToneSynth
import java.util.Locale
import java.util.concurrent.Executor
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class VoiceSpeakerTest {
    private val clock = FakeClock(1_000)
    private val engine = FakeTtsEngine()
    private val ttsOutput = FakeOutput(clock)

    /** Voice's one output, as `VoiceAudioGraph` builds it: voice mode and the speaker share its queue. */
    private val output = VoiceOutput(engine, ttsOutput, FakeOutput(clock), ToneSynth(16_000), PlaybackGate(clock), Executor { it.run() })
    private val speaker = VoiceSpeaker(output.tts)
    private val settings = SpeechSettings(Locale.forLanguageTag("es-ES"))

    private val voiceModeEnds = mutableListOf<TtsQueue.Outcome>()
    private val voiceMode = output.tts.client(settings, object : TtsQueue.Listener {
        override fun onFinished(message: TtsQueue.Message, outcome: TtsQueue.Outcome, idle: Boolean) {
            voiceModeEnds += outcome
        }
    })

    /** Starts [say] here and now, up to its wait for the end. */
    private fun <T> CoroutineScope.saying(say: suspend () -> T) = async(start = CoroutineStart.UNDISPATCHED) { say() }

    @Test
    fun `trying the voice with voice mode on does not cut the voice reply`() = runBlocking {
        // Voice mode's reply, already sounding.
        voiceMode.speak("Una respuesta del agente.")
        ttsOutput.start(0)

        // «Probar voz», twice: the second try stops the first, which only waited its turn.
        val first = saying { speaker.say("Hola.", settings) }
        val second = saying { speaker.say("Hola otra vez.", settings) }
        assertEquals(TtsQueue.Outcome.Stopped, first.await())

        assertEquals(0, ttsOutput.stops)
        assertEquals(0, engine.cancels)
        assertFalse(ttsOutput.plays[0].ended)
        assertEquals(1, ttsOutput.plays.size)

        // The reply ends whole, then the try sounds.
        ttsOutput.end(0)
        assertEquals(listOf<TtsQueue.Outcome>(TtsQueue.Outcome.Completed), voiceModeEnds)
        assertEquals(2, ttsOutput.plays.size)
        ttsOutput.endAll()
        assertEquals(TtsQueue.Outcome.Completed, second.await())
    }

    @Test
    fun `trying the voice again cuts only its own previous try`() = runBlocking {
        val first = saying { speaker.say("Uno.", settings) }
        voiceMode.speak("Una respuesta.")
        val second = saying { speaker.say("Dos.", settings) }

        assertEquals(TtsQueue.Outcome.Stopped, first.await())
        assertEquals(1, ttsOutput.stops)
        // Voice mode's reply kept its turn, before the second try.
        ttsOutput.endAll()
        assertEquals(listOf<TtsQueue.Outcome>(TtsQueue.Outcome.Completed), voiceModeEnds)
        assertTrue(voiceMode.isBusy.not())
        ttsOutput.endAll()
        assertEquals(TtsQueue.Outcome.Completed, second.await())
    }

    @Test
    fun `stopping the speaker with nothing of its own touches nothing`() {
        voiceMode.speak("Una respuesta.")
        speaker.stop()
        assertEquals(0, ttsOutput.stops)
        assertEquals(0, engine.cancels)
        assertTrue(voiceMode.isBusy)
    }
}
