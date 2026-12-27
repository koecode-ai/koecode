// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.audio.Pcm
import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.fsm.VoiceController
import ai.koecode.voice.fsm.VoiceEvent
import ai.koecode.voice.recognition.RecognitionCallback
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.recognition.transcribe
import ai.koecode.voice.time.TimerScheduler
import java.util.concurrent.atomic.AtomicLong

/**
 * Matches each recognition result to the `TranscribeAudio` that waits for it: an utterance streamed while
 * it was spoken has its result come from its session (maybe before its `TranscribeAudio` ran); one that was
 * not is transcribed whole. No result within [VoiceAudioAdapter.TRANSCRIPTION_TIMEOUT_MS] is a failure
 * (Swift's state watchdog for `transcribing`). Voice thread.
 *
 * @param ids the utterance ids, shared with the capture's pipelines.
 */
internal class TranscriptionMatcher(
    private val timers: TimerScheduler,
    private val ids: AtomicLong,
    private val describe: (VoiceAudioFailure) -> String,
    private val post: (() -> Unit) -> Unit,
    private val onPartial: (String) -> Unit,
) {
    private class EndedUtterance(val id: Long, val streamed: Boolean)

    private class AwaitedResult(val id: Long, val controller: VoiceController)

    /** The utterance whose `SpeechEnded` is being sent: its `TranscribeAudio` reads it. */
    private var endedUtterance: EndedUtterance? = null

    /** A result that came before its `TranscribeAudio`. */
    private var earlyResult: Pair<Long, RecognitionResult>? = null

    /** The utterance whose result the machine waits for. */
    private var awaited: AwaitedResult? = null

    /** A new utterance started: a result kept for an earlier one will not be asked for. */
    fun speechStarted() {
        earlyResult = null
    }

    /** Utterance [id] ended: [sendSpeechEnded] sends its `SpeechEnded`, whose `TranscribeAudio` runs inside it. */
    fun utteranceEnded(id: Long, streamed: Boolean, sendSpeechEnded: () -> Unit) {
        endedUtterance = EndedUtterance(id, streamed)
        sendSpeechEnded()
        endedUtterance = null
    }

    /**
     * The result of the utterance that just ended: the one its streaming session gives (maybe already
     * here), or a whole transcription of [audio] by [target] when nothing streamed it.
     */
    fun transcribe(controller: VoiceController, audio: PcmClip, target: RecognitionTarget?) {
        val ended = endedUtterance
        endedUtterance = null
        cancelAwaited()
        if (ended != null && ended.streamed) {
            val early = earlyResult
            if (early != null && early.first == ended.id) {
                earlyResult = null
                post { deliver(controller, early.second) }
            } else {
                await(controller, ended.id)
            }
            return
        }
        if (target == null) {
            val error = describe(VoiceAudioFailure.RecognizerFailed("no recognizer ready"))
            post { controller.send(VoiceEvent.TranscriptionFailed(error)) }
            return
        }
        if (audio.samples.isEmpty() || audio.sampleRate != Pcm.SAMPLE_RATE) {
            post { deliver(controller, RecognitionResult.of(null)) }
            return
        }
        val id = ids.incrementAndGet()
        await(controller, id)
        try {
            target.recognizer.transcribe(target.request, audio.samples, callback(id))
        } catch (e: Exception) {
            post { result(id, RecognitionResult.Failed(e.message ?: e.toString())) }
        }
    }

    private fun callback(id: Long) = object : RecognitionCallback {
        override fun onPartial(text: String) = post { partial(id, text) }

        override fun onResult(result: RecognitionResult) = post { result(id, result) }
    }

    /** The final result of utterance [id]. */
    fun result(id: Long, result: RecognitionResult) {
        val waiting = awaited
        if (waiting != null && waiting.id == id) {
            cancelAwaited()
            deliver(waiting.controller, result)
        } else {
            // Its TranscribeAudio has not run yet (the recognizer answered before the SpeechEnded was
            // posted), or never will (the machine ignored the utterance): kept until the next one starts.
            earlyResult = id to result
        }
    }

    /** The text so far of utterance [id]: shown while it is the one spoken or awaited. */
    fun partial(id: Long, text: String) {
        if (awaited?.id == id || id == ids.get()) onPartial(text)
    }

    /** Forgets every utterance (the capture or voice stopped). */
    fun clear() {
        cancelAwaited()
        earlyResult = null
        endedUtterance = null
    }

    private fun await(controller: VoiceController, id: Long) {
        awaited = AwaitedResult(id, controller)
        timers.schedule(VoiceAudioAdapter.TRANSCRIPTION_TIMEOUT_KEY, VoiceAudioAdapter.TRANSCRIPTION_TIMEOUT_MS) {
            if (awaited?.id != id) return@schedule
            awaited = null
            controller.send(VoiceEvent.TranscriptionFailed(describe(VoiceAudioFailure.TranscriptionTimeout)))
        }
    }

    private fun cancelAwaited() {
        awaited = null
        timers.cancel(VoiceAudioAdapter.TRANSCRIPTION_TIMEOUT_KEY)
    }

    private fun deliver(controller: VoiceController, result: RecognitionResult) {
        when (result) {
            is RecognitionResult.Transcribed -> controller.send(VoiceEvent.TranscriptionCompleted(result.text))
            is RecognitionResult.Failed ->
                controller.send(VoiceEvent.TranscriptionFailed(describe(VoiceAudioFailure.TranscriptionFailed(result.error))))
        }
    }
}
