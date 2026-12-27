// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.voice.debug.HeardUtterance
import ai.koecode.android.voice.debug.WavPipelineRun
import ai.koecode.voice.adapter.RecognitionTarget
import ai.koecode.voice.audio.PlaybackEnd
import ai.koecode.voice.audio.VadPreset
import ai.koecode.voice.audio.WavFileSource
import ai.koecode.voice.recognition.RecognitionRequest
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.SpeechToText
import ai.koecode.voice.recognition.availabilityOrUnsupported
import ai.koecode.voice.recognition.ofKind
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.speech.TtsQueue
import ai.koecode.voice.tone.Tone
import ai.koecode.voice.tone.ToneSettings
import android.os.Build
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.text.Normalizer
import java.util.Collections
import java.util.Locale
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The voice pipeline on a device with WAVs of the voice battery, in `androidTest/assets/voice`: Piper with
 * its free davefx voice, 16 kHz mono (scripts/voice/generate_audio.py), p02, p13 and p02 + p05 + p13 joined
 * with 2.5 s of silence. The WAVs go through the same [WavPipelineRun] as the debug `listen`
 * command: Silero VAD → segmenter → the recognizer, streaming.
 *
 * The recognizers' tests are skipped (assume) when the device cannot run them: the system's needs API 33 and
 * the es-ES language pack; Parakeet needs its model pushed with adb.
 */
@RunWith(AndroidJUnit4::class)
class VoicePipelineDeviceTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val graph = VoiceAudioGraph(context, MutableStateFlow(true), LogcatVoiceLogger)

    @After
    fun closeGraph() = graph.close()

    @Test
    fun theVadGivesOneUtterancePerPhrase() {
        assertEquals(1, heard(SINGLE_PHRASE, target = null).size)

        val three = heard(THREE_PHRASES, target = null)
        assertEquals(three.toString(), 3, three.size)
        three.zipWithNext().forEach { (a, b) -> assertTrue("$a then $b", a.speechEndMs < b.speechStartMs) }
        three.forEach { assertTrue("$it", it.voicedMs in 300..5_000) }
    }

    @Test
    fun theSystemRecognizerTranscribesSpanish() {
        assumeTrue("the system recognizer fed with our audio needs API 33", Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU)
        val stt = recognizer(RecognizerChoice.System)
        val availability = runBlocking { stt.availabilityOrUnsupported(SPANISH) }
        assumeTrue(
            "the system recognizer cannot transcribe es-ES here ($availability). Install the language: Settings → System → " +
                "Languages → On-device recognition → Spanish (Spain), or `adb shell am broadcast -n " +
                "ai.koecode.android/.voice.debug.VoiceDebugReceiver --es cmd recognizer --es install true` and accept the dialog",
            availability == RecognizerAvailability.Ready,
        )
        assertTranscribes(stt, SINGLE_PHRASE, "cambios")
    }

    @Test
    fun parakeetTranscribesSpanish() {
        val stt = recognizer(RecognizerChoice.Parakeet)
        val availability = runBlocking { stt.availabilityOrUnsupported(SPANISH) }
        val models = "/sdcard/Android/data/${context.packageName}/files/models"
        assumeTrue(
            "Parakeet's model is not on the device ($availability). Push it from the models cache " +
                "(scripts/voice/fetch_models.sh): adb shell mkdir -p $models && adb push " +
                "~/.cache/koecode/voice-models/${graph.parakeetModels.archive.dirName} $models/ && " +
                "adb shell chmod -R a+rwX $models (the app cannot enter a folder adb made). " +
                "connectedDebugAndroidTest uninstalls the app at the end, and the copy with it.",
            availability == RecognizerAvailability.Ready,
        )
        assertTranscribes(stt, OTHER_PHRASE, "proyecto")
    }

    @Test
    fun theTtsRendersASentenceToPcmAndTheEndOfItsMessageComesOnce() {
        val locale = ttsLocale()
        val settings = SpeechSettings(locale)
        val clip = graph.ttsEngine.synthesize(SENTENCE, settings)
        assertTrue("$clip", clip.durationMs in 300..10_000)
        assertTrue("$clip is silent", clip.samples.any { it.toInt() != 0 })

        val started = Collections.synchronizedList(mutableListOf<Boolean>())
        val finished = Collections.synchronizedList(mutableListOf<TtsQueue.Outcome>())
        val done = CountDownLatch(1)
        val queue = graph.output.tts.client(
            settings = settings,
            listener = object : TtsQueue.Listener {
                override fun onStarted(message: TtsQueue.Message) {
                    // The VAD is deaf while our own voice sounds.
                    started += graph.gate.isPaused()
                }

                override fun onFinished(message: TtsQueue.Message, outcome: TtsQueue.Outcome, idle: Boolean) {
                    finished += outcome
                    done.countDown()
                }
            },
        )
        queue.speak(MESSAGE)
        assertTrue("the message did not end", done.await(TTS_TIMEOUT_S, TimeUnit.SECONDS))
        Thread.sleep(SETTLE_MS)
        assertEquals(listOf(true), started.toList())
        assertEquals(listOf<TtsQueue.Outcome>(TtsQueue.Outcome.Completed), finished.toList())
        assertFalse("the VAD still deaf after the end, margin included", graph.gate.isPaused())
    }

    @Test
    fun aToneSoundsAndSaysWhenItEnds() {
        val ends = Collections.synchronizedList(mutableListOf<PlaybackEnd?>())
        val done = CountDownLatch(1)
        val pausedWhilePlaying = AtomicBoolean(false)
        val asked = graph.clock.nowMs()
        graph.output.playTone(Tone.Ready, ToneSettings(), speakerMuted = false) { end ->
            ends += end
            done.countDown()
        }
        pausedWhilePlaying.set(graph.gate.isPaused())
        assertTrue("the tone did not end", done.await(TONE_TIMEOUT_S, TimeUnit.SECONDS))
        Thread.sleep(SETTLE_MS)

        assertEquals(1, ends.size)
        val end = ends.single()
        assertNotNull("the tone was silenced", end)
        assertTrue("$end", end!!.completed)
        val toneMs = (Tone.Ready.noteSec * Tone.Ready.frequencies.size * 1000).toLong()
        assertTrue("ended ${end.endedAtMs - asked} ms after it was asked, the tone lasts $toneMs ms", end.endedAtMs - asked >= toneMs * 8 / 10)
        assertTrue(pausedWhilePlaying.get())
    }

    private fun assertTranscribes(stt: SpeechToText, wav: String, word: String) {
        runBlocking { stt.prepare(SPANISH) }
        try {
            val heard = heard(wav, RecognitionTarget(stt, RecognitionRequest(SPANISH)))
            assertEquals(heard.toString(), 1, heard.size)
            val result = heard.single().result
            assertTrue("$result", result is RecognitionResult.Transcribed)
            val text = (result as RecognitionResult.Transcribed).text
            assertTrue("«$text» lacks «$word»", word in normalized(text))
        } finally {
            stt.release()
        }
    }

    private fun heard(asset: String, target: RecognitionTarget?): List<HeardUtterance> =
        graph.loadDetector().use { detector ->
            WavPipelineRun(detector, graph.clock, graph.logger).run(
                source = WavFileSource(copied(asset)),
                config = VadPreset.Default.config,
                target = target,
            )
        }

    private fun recognizer(choice: RecognizerChoice): SpeechToText = graph.recognizers.ofKind(choice)

    /** Spanish when the engine has a Spanish voice installed, else the device's language. */
    private fun ttsLocale(): Locale =
        if (graph.ttsEngine.voices().any { it.locale.language == SPANISH.language }) SPANISH else Locale.getDefault()

    /** The test APK's asset as a file of the app, where [WavFileSource] reads it. */
    private fun copied(asset: String): File {
        val file = File(context.cacheDir, "voice-test/$asset")
        file.parentFile!!.mkdirs()
        instrumentation.context.assets.open("$ASSETS/$asset").use { input -> file.outputStream().use(input::copyTo) }
        return file
    }

    private fun normalized(text: String): String =
        Normalizer.normalize(text.lowercase(SPANISH), Normalizer.Form.NFD).replace(Regex("\\p{M}"), "")

    private companion object {
        val SPANISH: Locale = Locale.forLanguageTag("es-ES")
        const val ASSETS = "voice"

        /** «haz commit de los cambios». */
        const val SINGLE_PHRASE = "p02_davefx.wav"

        /** «compila el proyecto y dime si hay errores». */
        const val OTHER_PHRASE = "p13_davefx.wav"

        /** p02, «siempre» (p05) and p13, 2.5 s of silence between them (the default grace is 1.5 s). */
        const val THREE_PHRASES = "p02_p05_p13_davefx.wav"

        const val SENTENCE = "Hola, esto es una prueba."
        const val MESSAGE = "Primera frase del mensaje. Y la segunda frase."
        const val TTS_TIMEOUT_S = 30L
        const val TONE_TIMEOUT_S = 10L

        /** Time for a second, wrong end to show up, and for the gate's margin to pass. */
        const val SETTLE_MS = 1_500L
    }
}
