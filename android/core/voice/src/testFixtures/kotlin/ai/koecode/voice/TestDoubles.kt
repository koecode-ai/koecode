// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice

import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.recognition.RecognitionCallback
import ai.koecode.voice.recognition.RecognitionRequest
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.recognition.RecognitionSession
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.SpeechToText
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.speech.TextToSpeechEngine
import ai.koecode.voice.speech.TtsVoice
import kotlinx.coroutines.CompletableDeferred
import java.util.Collections
import java.util.Locale
import java.util.concurrent.Executor
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit

// The test doubles the module's tests share.

/** An [Executor] that queues; the test runs the queue on its own thread. Thread-safe for posting. */
class ManualExecutor : Executor {
    private val tasks = LinkedBlockingQueue<Runnable>()

    override fun execute(command: Runnable) {
        tasks.put(command)
    }

    val pending: Int get() = tasks.size

    /** Runs the oldest task; fails when nothing is queued. */
    fun runNext() = checkNotNull(tasks.poll()) { "nothing queued" }.run()

    /** Runs the queue, and what it queues meanwhile, until nothing is left. */
    fun drain() {
        while (true) (tasks.poll() ?: return).run()
    }

    /** Waits up to [ms] for something to be posted, and runs it. */
    fun awaitWork(ms: Long) {
        tasks.poll(ms, TimeUnit.MILLISECONDS)?.run()
    }
}

/**
 * Records what it is asked to synthesize. By default a sentence is one sample per character, so a clip
 * tells which sentence it was; [render] changes that.
 */
class FakeTtsEngine(
    private val render: (String) -> PcmClip = { text -> PcmClip(ShortArray(text.length) { text[it].code.toShort() }, 16_000) },
) : TextToSpeechEngine {
    val synthesized: MutableList<String> = Collections.synchronizedList(mutableListOf())
    val settings: MutableList<SpeechSettings> = Collections.synchronizedList(mutableListOf())

    /** The sentence whose synthesis fails, with «boom: <sentence>». */
    @Volatile
    var failOn: String? = null

    @Volatile
    var cancels = 0

    override fun voices(): List<TtsVoice> = emptyList()

    override fun synthesize(text: String, settings: SpeechSettings): PcmClip {
        synthesized += text
        this.settings += settings
        if (text == failOn) error("boom: $text")
        return render(text)
    }

    override fun cancel() {
        cancels++
    }
}

/** A recognizer with the availability [answer] gives; it records questions, sessions and their audio. */
class FakeRecognizer(
    override val kind: RecognizerChoice,
    private val answer: () -> RecognizerAvailability,
) : SpeechToText {
    val asked = Collections.synchronizedList(mutableListOf<Locale>())
    val prepared = mutableListOf<Locale>()
    var releases = 0
    val sessions = Collections.synchronizedList(mutableListOf<Session>())

    /** When set, [prepare] waits for it: a model that takes long to load. */
    @Volatile
    var prepareGate: CompletableDeferred<Unit>? = null

    /** When set, every session answers it as soon as it is finished, on the thread that finished it. */
    @Volatile
    var answerOnFinish: String? = null

    inner class Session(val request: RecognitionRequest, val callback: RecognitionCallback) : RecognitionSession {
        private val chunks = Collections.synchronizedList(mutableListOf<ShortArray>())

        @Volatile
        var finished = false

        @Volatile
        var cancelled = false

        val samples: Int get() = synchronized(chunks) { chunks.sumOf { it.size } }

        fun written(): ShortArray = synchronized(chunks) { chunks.fold(ShortArray(0)) { all, chunk -> all + chunk } }

        override fun write(samples: ShortArray) {
            chunks += samples.copyOf()
        }

        override fun finish() {
            finished = true
            answerOnFinish?.let(::answer)
        }

        override fun cancel() {
            cancelled = true
        }

        /** The recognizer answers (from the test's thread, as from the recognizer's). */
        fun answer(text: String) = callback.onResult(RecognitionResult.of(text))
    }

    override suspend fun availability(locale: Locale): RecognizerAvailability {
        asked += locale
        return answer()
    }

    override suspend fun prepare(locale: Locale) {
        prepareGate?.await()
        prepared += locale
    }

    override fun open(request: RecognitionRequest, callback: RecognitionCallback): RecognitionSession =
        Session(request, callback).also { sessions += it }

    override fun release() {
        releases++
    }
}
