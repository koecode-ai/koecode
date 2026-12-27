// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.speech

import ai.koecode.voice.audio.AudioOutput
import ai.koecode.voice.audio.PlaybackEnd
import ai.koecode.voice.audio.PlaybackListener
import java.util.concurrent.Executor

/**
 * The one FIFO of messages to speak (iPhone: `SharedTTSService.speechQueue`), on the one TTS engine and
 * output, spoken sentence by sentence: the first sentence plays while the next one is synthesized, and each
 * one goes to [output] as soon as it is ready, so they sound back to back. At most [LOOKAHEAD] sentences wait
 * in the output, so a «skip» throws little work away.
 *
 * Whoever speaks (voice mode, «Probar voz», the debug commands) does it through its own [Client]: the
 * messages of every client take turns in this one queue, and a client's [Client.stop] drops only its own
 * messages. The engine and the output are only interrupted when the message they hold is that client's, so
 * trying a voice in the settings never cuts a sentence of voice mode.
 *
 * Every message gets exactly one [Listener.onFinished]: when its last sentence really ended on the output,
 * when synthesis or playback failed, or when its client's [Client.stop] dropped it. [Listener.onStarted]
 * comes once, when its first sentence starts to sound. Late callbacks of what a stop dropped are ignored
 * (iPhone: the speech generation).
 *
 * Thread-safe. Synthesis runs on [synthesis] (one sentence at a time); the listeners are called from the
 * caller's, the worker's or the output's thread, never under the queue's lock, and the adapter posts what
 * it hears to the voice thread. [output]'s `play` is called under the lock, so it must only queue the clip.
 */
class TtsQueue(
    private val engine: TextToSpeechEngine,
    private val output: AudioOutput,
    private val synthesis: Executor,
    private val splitter: SentenceSplitter = SentenceSplitter(),
) {
    /** [id] grows with each message queued, from 1. */
    data class Message(val id: Long, val text: String)

    /** How a message ended. */
    sealed interface Outcome {
        /** All its sentences played to the end. */
        data object Completed : Outcome

        /** Nothing to say (empty or only symbols): skipped without sound (iPhone: `onSpeakSkipped`). */
        data object Empty : Outcome

        /** Its client's [Client.stop] dropped it. */
        data object Stopped : Outcome

        /** The output stopped one of its sentences without a [Client.stop] (the route went away). */
        data object Interrupted : Outcome

        /** The engine could not synthesize a sentence. */
        data class Failed(val error: String) : Outcome
    }

    interface Listener {
        /** [message]'s first sentence starts to sound. */
        fun onStarted(message: Message) {}

        /** [message] ended; [idle] when nothing else of the same client is queued or playing. */
        fun onFinished(message: Message, outcome: Outcome, idle: Boolean)
    }

    /** One speaker on the queue: its messages, its settings and its listener. */
    inner class Client internal constructor(settings: SpeechSettings, internal val listener: Listener) {
        /** Read for each sentence of its messages, so a change applies from the next one. */
        @Volatile
        var settings: SpeechSettings = settings

        /** Whether a message of this client is being spoken or waits to be (iPhone: `hasPendingTTS`). */
        val isBusy: Boolean get() = synchronized(lock) { current?.client === this || waiting.any { it.client === this } }

        /**
         * Queues [text] after the messages already queued, this client's and the others'. One with nothing to
         * say still waits its turn and then ends as [Outcome.Empty], so the ends keep the order of the messages.
         */
        fun speak(text: String): Message = enqueue(this, text)

        /**
         * Stops this client at once («skip»): its sentence that sounds, its synthesis and every message of its
         * own that waits. The other clients' messages keep their turn.
         */
        fun stop() = stopClient(this)
    }

    /** A new speaker on this queue, with its own [settings] and [listener]. */
    fun client(settings: SpeechSettings, listener: Listener): Client = Client(settings, listener)

    private class Pending(val client: Client, val message: Message, val sentences: List<String>)

    private inner class Active(val client: Client, val message: Message, val sentences: List<String>) {
        var nextToSynthesize = 0
        var synthesizing = false
        var inOutput = 0
        var started = false
        var failure: Outcome? = null
    }

    private val lock = Any()
    private val waiting = ArrayDeque<Pending>()
    private var current: Active? = null
    private var nextId = 1L

    /** Stops cutting the engine and the output: the next message waits for them to finish. */
    private var cutting = 0

    private fun enqueue(client: Client, text: String): Message {
        val sentences = splitter.split(text)
        val actions = mutableListOf<() -> Unit>()
        val message = synchronized(lock) {
            val message = Message(nextId++, text)
            waiting.addLast(Pending(client, message, sentences))
            if (current == null) startNext(actions)
            message
        }
        run(actions)
        return message
    }

    private fun stopClient(client: Client) {
        val (dropped, cuts) = synchronized(lock) {
            val active = current?.takeIf { it.client === client }
            val dropped = listOfNotNull(active?.message) + waiting.filter { it.client === client }.map { it.message }
            waiting.removeAll { it.client === client }
            if (active != null) {
                current = null
                cutting++
            }
            dropped to (active != null)
        }
        if (cuts) {
            // Only the sentence of this client is in the engine and the output: the next message starts after.
            engine.cancel()
            output.stop()
        }
        dropped.forEachIndexed { index, message ->
            client.listener.onFinished(message, Outcome.Stopped, idle = index == dropped.lastIndex)
        }
        if (cuts) {
            val actions = mutableListOf<() -> Unit>()
            synchronized(lock) {
                cutting--
                if (current == null) startNext(actions)
            }
            run(actions)
        }
    }

    /** Under the lock: takes the next message and starts its synthesis, unless a stop is cutting. */
    private fun startNext(actions: MutableList<() -> Unit>) {
        if (cutting > 0) return
        val next = waiting.removeFirstOrNull() ?: return
        current = Active(next.client, next.message, next.sentences)
        pump(actions)
    }

    /** Under the lock: synthesizes the next sentence when there is room for it, or ends the message. */
    private fun pump(actions: MutableList<() -> Unit>) {
        val active = current ?: return
        if (active.synthesizing) return
        val more = active.failure == null && active.nextToSynthesize < active.sentences.size
        if (more && active.inOutput < LOOKAHEAD + 1) {
            active.synthesizing = true
            val sentence = active.sentences[active.nextToSynthesize]
            actions += { synthesis.execute { synthesize(active, sentence) } }
        } else if (!more && active.inOutput == 0) {
            current = null
            val outcome = active.failure ?: if (active.sentences.isEmpty()) Outcome.Empty else Outcome.Completed
            val idle = waiting.none { it.client === active.client }
            // Its end before anything of the next message.
            actions += { active.client.listener.onFinished(active.message, outcome, idle) }
            startNext(actions)
        }
    }

    /** On the synthesis worker. */
    private fun synthesize(active: Active, sentence: String) {
        if (synchronized(lock) { current !== active }) return // Stopped while it waited for the worker.
        val result = runCatching { engine.synthesize(sentence, active.client.settings) }
        val actions = mutableListOf<() -> Unit>()
        synchronized(lock) {
            if (current !== active) return // Stopped meanwhile.
            active.synthesizing = false
            val clip = result.getOrElse { error ->
                if (active.failure == null) active.failure = Outcome.Failed(error.message ?: error.toString())
                null
            }
            val plays = clip != null && active.failure == null
            if (plays) {
                active.nextToSynthesize++
                active.inOutput++
            }
            pump(actions)
            // Under the lock (the output only queues it): a stop either came first and nothing plays, or
            // comes after and its output.stop() stops this sentence too.
            if (plays) output.play(clip!!, KIND, SentencePlayback(active))
        }
        run(actions)
    }

    private inner class SentencePlayback(private val active: Active) : PlaybackListener {
        private var ended = false

        override fun onStarted() {
            val actions = mutableListOf<() -> Unit>()
            synchronized(lock) { markStarted(actions) }
            run(actions)
        }

        override fun onEnded(end: PlaybackEnd) {
            val actions = mutableListOf<() -> Unit>()
            synchronized(lock) {
                if (ended || current !== active) return
                ended = true
                if (end.completed) markStarted(actions)
                active.inOutput--
                if (!end.completed && active.failure == null) active.failure = Outcome.Interrupted
                pump(actions)
            }
            run(actions)
        }

        /** Under the lock. */
        private fun markStarted(actions: MutableList<() -> Unit>) {
            if (current !== active || active.started) return
            active.started = true
            actions += { active.client.listener.onStarted(active.message) }
        }
    }

    private fun run(actions: List<() -> Unit>) {
        for (action in actions) action()
    }

    companion object {
        /** Sentences synthesized ahead of the one that sounds. */
        const val LOOKAHEAD = 1

        /** The [AudioOutput] kind of the TTS. */
        const val KIND = "tts"
    }
}
