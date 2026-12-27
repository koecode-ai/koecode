// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.speech.TtsQueue
import java.util.Locale
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred

/**
 * Speaks one text at a time outside voice mode and waits for it to really end: «Probar voz» in the voice
 * settings and the voice test (iPhone: `SharedTTSService.speak` from `SharedConversationSettingsView` and
 * `VoiceTestView`). A client of voice's one TTS [queue] (`VoiceAudioGraph.output`): its text waits its turn behind
 * a voice reply, and its stop drops only what it queued, so it never cuts voice mode.
 */
class VoiceSpeaker(queue: TtsQueue) {
    private val outcomes = ConcurrentHashMap<Long, CompletableDeferred<TtsQueue.Outcome>>()

    private fun outcome(id: Long) = outcomes.computeIfAbsent(id) { CompletableDeferred() }

    private val client = queue.client(
        settings = SpeechSettings(Locale.getDefault()),
        listener = object : TtsQueue.Listener {
            override fun onFinished(message: TtsQueue.Message, outcome: TtsQueue.Outcome, idle: Boolean) {
                outcome(message.id).complete(outcome)
            }
        },
    )

    /**
     * Speaks [text] with [settings], cutting what this speaker was saying, and returns how it ended once it
     * did. Cancelling the caller stops it.
     */
    suspend fun say(text: String, settings: SpeechSettings): TtsQueue.Outcome {
        stop()
        client.settings = settings
        val message = client.speak(text)
        try {
            return outcome(message.id).await()
        } catch (e: CancellationException) {
            stop()
            throw e
        } finally {
            outcomes.remove(message.id)
        }
    }

    /** Stops what it is saying: [say] returns [TtsQueue.Outcome.Stopped]. */
    fun stop() = client.stop()
}
