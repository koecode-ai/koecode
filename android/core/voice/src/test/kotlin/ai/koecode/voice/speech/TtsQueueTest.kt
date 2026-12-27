// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.speech

import ai.koecode.voice.FakeTtsEngine
import ai.koecode.voice.ManualExecutor
import ai.koecode.voice.audio.AudioOutput
import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.audio.PlaybackEnd
import ai.koecode.voice.audio.PlaybackListener
import ai.koecode.voice.speech.TtsQueue.Outcome
import java.util.Collections
import java.util.Locale
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executor
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class TtsQueueTest {
    private val engine = FakeTtsEngine()
    private val output = FakeOutput()
    private val worker = ManualExecutor()
    private val events = Collections.synchronizedList(mutableListOf<String>())
    private val shared = TtsQueue(engine, output, worker)
    private val queue = shared.client(SpeechSettings(ES), RecordingListener(events))

    @Test
    fun speaksSentenceBySentenceWithTheNextOneInSynthesis() {
        queue.speak("Uno. Dos. Tres.")
        assertTrue(queue.isBusy)
        assertEquals(1, worker.pending)
        worker.runNext() // «Uno.»
        assertEquals(listOf("Uno."), output.texts())
        // While «Uno.» plays, «Dos.» is already being synthesized.
        assertEquals(1, worker.pending)
        worker.runNext()
        assertEquals(listOf("Uno.", "Dos."), output.texts())
        // Only one sentence waits in the output: «Tres.» waits for room.
        assertEquals(0, worker.pending)

        output.start(0)
        assertEquals(listOf("start:1"), events)
        output.end(0)
        assertEquals(1, worker.pending)
        worker.runNext()
        assertEquals(listOf("Uno.", "Dos.", "Tres."), output.texts())
        output.start(1)
        output.end(1)
        output.start(2)
        assertEquals(listOf("start:1"), events)
        output.end(2)
        assertEquals(listOf("start:1", "end:1:Completed:idle"), events)
        assertFalse(queue.isBusy)
        assertEquals(listOf(TtsQueue.KIND), output.plays.map { it.kind }.distinct())
    }

    @Test
    fun messagesAreSpokenInOrder() {
        queue.speak("Hola.")
        queue.speak("Adiós.")
        worker.drain()
        assertEquals(listOf("Hola."), output.texts())
        output.start(0)
        output.end(0)
        assertEquals(listOf("start:1", "end:1:Completed:busy"), events)
        worker.drain()
        assertEquals(listOf("Hola.", "Adiós."), output.texts())
        output.start(1)
        output.end(1)
        assertEquals(listOf("start:1", "end:1:Completed:busy", "start:2", "end:2:Completed:idle"), events)
    }

    @Test
    fun stopIsImmediateAndEndsEveryMessageOnce() {
        queue.speak("Uno. Dos.")
        queue.speak("Otro.")
        worker.runNext()
        output.start(0)
        // «Dos.» is in synthesis when the user skips.
        queue.stop()
        assertEquals(1, engine.cancels)
        assertEquals(1, output.stops)
        assertEquals(listOf("start:1", "end:1:Stopped:busy", "end:2:Stopped:idle"), events)
        assertFalse(queue.isBusy)

        // What was in flight comes back late: nothing plays and nothing ends twice.
        worker.drain()
        output.end(0, completed = false)
        assertEquals(1, output.plays.size)
        assertEquals(3, events.size)

        // The queue works again.
        queue.speak("Nuevo.")
        worker.drain()
        output.start(1)
        output.end(1)
        assertEquals(listOf("end:2:Stopped:idle", "start:3", "end:3:Completed:idle"), events.takeLast(3))
    }

    @Test
    fun aRepeatedEndOfAClipCountsOnce() {
        queue.speak("Uno. Dos.")
        worker.drain()
        output.start(0)
        output.end(0)
        output.end(0)
        worker.drain()
        output.end(1)
        output.end(1)
        assertEquals(listOf("start:1", "end:1:Completed:idle"), events)
    }

    @Test
    fun anEndWithoutStartStillReportsTheStartFirst() {
        queue.speak("Uno.")
        worker.drain()
        output.end(0)
        assertEquals(listOf("start:1", "end:1:Completed:idle"), events)
    }

    @Test
    fun aSynthesisFailureEndsTheMessageAfterWhatAlreadySounds() {
        engine.failOn = "Dos."
        queue.speak("Uno. Dos. Tres.")
        queue.speak("Siguiente.")
        worker.runNext() // «Uno.»
        worker.runNext() // «Dos.» fails
        assertEquals(listOf("Uno."), output.texts())
        assertEquals(0, worker.pending)
        assertEquals(emptyList(), events.filter { it.startsWith("end") })
        output.start(0)
        output.end(0)
        assertEquals(listOf("start:1", "end:1:Failed(error=boom: Dos.):busy"), events)
        assertEquals(listOf("Uno.", "Dos."), engine.synthesized)
        worker.drain()
        assertEquals(listOf("Uno.", "Siguiente."), output.texts())
    }

    @Test
    fun aClipStoppedByTheOutputInterruptsItsMessage() {
        queue.speak("Uno. Dos. Tres.")
        worker.drain()
        output.start(0)
        output.end(0, completed = false)
        worker.drain()
        output.end(1)
        assertEquals(listOf("start:1", "end:1:Interrupted:idle"), events)
        assertEquals(listOf("Uno.", "Dos."), output.texts())
    }

    @Test
    fun aMessageWithNothingToSayEndsInItsTurn() {
        queue.speak("  ")
        assertEquals(listOf("end:1:Empty:idle"), events)

        queue.speak("Hola.")
        queue.speak("…")
        worker.drain()
        assertEquals(listOf("end:1:Empty:idle"), events)
        output.end(0)
        assertEquals(listOf("end:1:Empty:idle", "start:2", "end:2:Completed:busy", "end:3:Empty:idle"), events)
    }

    @Test
    fun settingsApplyFromTheNextSentence() {
        queue.speak("Uno. Dos.")
        worker.runNext()
        queue.settings = SpeechSettings(ES, voiceId = "es-x-eee", speed = 1.5f)
        worker.runNext()
        assertEquals(listOf(SpeechSettings.DEFAULT_SPEED, 1.5f), engine.settings.map { it.speed })
        assertEquals(listOf(null, "es-x-eee"), engine.settings.map { it.voiceId })
    }

    @Test
    fun everyMessageEndsExactlyOnceWithRealThreads() {
        val ends = Collections.synchronizedList(mutableListOf<Long>())
        val starts = Collections.synchronizedList(mutableListOf<Long>())
        val pool = Executors.newSingleThreadExecutor()
        val player = ThreadedOutput()
        val all = CountDownLatch(MESSAGES)
        val threaded = TtsQueue(FakeTtsEngine(), player, pool).client(SpeechSettings(ES), object : TtsQueue.Listener {
            override fun onStarted(message: TtsQueue.Message) {
                starts += message.id
            }

            override fun onFinished(message: TtsQueue.Message, outcome: Outcome, idle: Boolean) {
                ends += message.id
                all.countDown()
            }
        })
        try {
            repeat(MESSAGES) { i ->
                threaded.speak("Frase $i. Otra frase $i.")
                if (i % 7 == 6) threaded.stop()
                if (i % 5 == 0) Thread.sleep(2)
            }
            assertTrue(all.await(10, TimeUnit.SECONDS), "ends: ${ends.size}")
            assertEquals((1L..MESSAGES).toList(), ends.sorted())
            assertEquals(starts.distinct(), starts)
        } finally {
            pool.shutdownNow()
            player.shutdown()
        }
    }

    @Test
    fun clientsTakeTurnsInTheOneQueue() {
        val other = mutableListOf<String>()
        val trying = shared.client(SpeechSettings(ES, speed = 1.5f), RecordingListener(other))
        queue.speak("Respuesta.")
        trying.speak("Prueba.")
        worker.drain()
        // One output, one message at a time: the second client's waits for the first one's end.
        assertEquals(listOf("Respuesta."), output.texts())
        assertTrue(trying.isBusy)
        output.end(0)
        assertEquals(listOf("start:1", "end:1:Completed:idle"), events)
        worker.drain()
        assertEquals(listOf("Respuesta.", "Prueba."), output.texts())
        // Each message with its client's settings.
        assertEquals(listOf(SpeechSettings.DEFAULT_SPEED, 1.5f), engine.settings.map { it.speed })
        output.end(1)
        assertEquals(listOf("start:2", "end:2:Completed:idle"), other)
        assertFalse(trying.isBusy)
    }

    @Test
    fun aClientStopsOnlyItsOwnMessagesAndNeverCutsAnotherClientsSentence() {
        val other = mutableListOf<String>()
        val trying = shared.client(SpeechSettings(ES), RecordingListener(other))
        queue.speak("Respuesta larga. Sigue.")
        trying.speak("Prueba.")
        worker.runNext()
        output.start(0)

        // The other client's message only waits: stopping it touches neither the engine nor the output.
        trying.stop()
        assertEquals(0, engine.cancels)
        assertEquals(0, output.stops)
        assertEquals(listOf("end:2:Stopped:idle"), other)
        assertTrue(queue.isBusy)
        assertFalse(trying.isBusy)

        // Stopping a client with nothing queued does nothing either.
        trying.stop()
        assertEquals(0, output.stops)

        worker.drain()
        output.end(0)
        worker.drain()
        output.end(1)
        assertEquals(listOf("start:1", "end:1:Completed:idle"), events)
    }

    @Test
    fun stoppingTheClientThatSoundsLetsTheNextClientSpeak() {
        val other = mutableListOf<String>()
        val trying = shared.client(SpeechSettings(ES), RecordingListener(other))
        trying.speak("Prueba. Otra.")
        queue.speak("Respuesta.")
        worker.runNext()
        output.start(0)

        trying.stop()
        assertEquals(1, engine.cancels)
        assertEquals(1, output.stops)
        assertEquals(listOf("start:1", "end:1:Stopped:idle"), other)
        // The cut sentence comes back late and is ignored; the other client's message goes on.
        output.end(0, completed = false)
        worker.drain()
        assertEquals(listOf("Prueba.", "Respuesta."), output.texts())
        output.end(1)
        assertEquals(listOf("start:2", "end:2:Completed:idle"), events)
    }

    private class RecordingListener(private val events: MutableList<String>) : TtsQueue.Listener {
        override fun onStarted(message: TtsQueue.Message) {
            events += "start:${message.id}"
        }

        override fun onFinished(message: TtsQueue.Message, outcome: Outcome, idle: Boolean) {
            events += "end:${message.id}:$outcome:${if (idle) "idle" else "busy"}"
        }
    }

    @Test
    fun aSentenceHandedToTheOutputAsTheUserSkipsIsStoppedToo() {
        // The output takes a while to accept the first sentence; the skip comes meanwhile.
        val inPlay = CountDownLatch(1)
        val release = CountDownLatch(1)
        val calls = Collections.synchronizedList(mutableListOf<String>())
        val slow = object : AudioOutput {
            override fun play(clip: PcmClip, kind: String, listener: PlaybackListener) {
                inPlay.countDown()
                release.await(5, TimeUnit.SECONDS)
                calls += "play"
            }

            override fun stop() {
                calls += "stop"
            }
        }
        val synthesis = Executors.newSingleThreadExecutor()
        try {
            val skipped = TtsQueue(engine, slow, synthesis).client(SpeechSettings(ES), RecordingListener(events))
            skipped.speak("Uno.")
            assertTrue(inPlay.await(5, TimeUnit.SECONDS))
            val skip = Thread { skipped.stop() }.apply { start() }
            skip.join(200)
            release.countDown()
            skip.join(5_000)
            // The skip stops what the output got, however late it got it.
            assertEquals(listOf("play", "stop"), calls.toList())
        } finally {
            release.countDown()
            synthesis.shutdownNow()
        }
    }

    private class FakeOutput : AudioOutput {
        class Play(val clip: PcmClip, val kind: String, val listener: PlaybackListener)

        val plays = mutableListOf<Play>()
        var stops = 0

        fun texts() = plays.map { play -> String(CharArray(play.clip.samples.size) { play.clip.samples[it].toInt().toChar() }) }

        fun start(index: Int) = plays[index].listener.onStarted()

        fun end(index: Int, completed: Boolean = true) =
            plays[index].listener.onEnded(PlaybackEnd(completed, endedAtMs = 1_000L * index, outputLatencyMs = 40))

        override fun play(clip: PcmClip, kind: String, listener: PlaybackListener) {
            plays += Play(clip, kind, listener)
        }

        override fun stop() {
            stops++
        }
    }

    /** Plays each clip on its own thread for a moment; [stop] ends what is queued, as a real output does. */
    private class ThreadedOutput : AudioOutput {
        private val thread = Executors.newSingleThreadExecutor()

        @Volatile
        private var epoch = 0

        override fun play(clip: PcmClip, kind: String, listener: PlaybackListener) {
            val mine = epoch
            thread.execute {
                val completed = mine == epoch
                if (completed) {
                    listener.onStarted()
                    Thread.sleep(1)
                }
                listener.onEnded(PlaybackEnd(completed && mine == epoch, System.nanoTime() / 1_000_000, 0))
            }
        }

        override fun stop() {
            epoch++
        }

        fun shutdown() {
            thread.shutdownNow()
        }
    }

    private companion object {
        val ES: Locale = Locale.forLanguageTag("es-ES")
        const val MESSAGES = 60
    }
}
