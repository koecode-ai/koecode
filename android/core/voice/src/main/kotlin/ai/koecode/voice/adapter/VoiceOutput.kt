// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.audio.AudioOutput
import ai.koecode.voice.audio.GatedAudioOutput
import ai.koecode.voice.audio.PlaybackEnd
import ai.koecode.voice.audio.PlaybackGate
import ai.koecode.voice.speech.TextToSpeechEngine
import ai.koecode.voice.speech.TtsQueue
import ai.koecode.voice.tone.Tone
import ai.koecode.voice.tone.ToneSettings
import ai.koecode.voice.tone.ToneSynth
import java.util.concurrent.Executor

/**
 * Our own audio, built once by the app's `VoiceAudioGraph`: the one TTS queue and
 * the tones, each on its output behind the [gate] (wrapped here, once), so the VAD never hears them. Voice
 * mode, «Probar voz» and the debug commands all speak through [tts], each with its own client, and play
 * their tones with [playTone].
 *
 * @param ttsOutput the raw TTS output; gated here.
 * @param toneOutput the tones' raw output, separate so a tone never waits behind an answer; gated here.
 * @param toneSynth renders the tones at [toneOutput]'s native rate.
 * @param synthesis the TTS synthesis worker (`koe-tts`).
 */
class VoiceOutput(
    ttsEngine: TextToSpeechEngine,
    ttsOutput: AudioOutput,
    toneOutput: AudioOutput,
    private val toneSynth: ToneSynth,
    gate: PlaybackGate,
    synthesis: Executor,
) {
    /** The one FIFO of speech: every speaker takes a [TtsQueue.Client] of it. */
    val tts = TtsQueue(ttsEngine, GatedAudioOutput(ttsOutput, gate), synthesis)

    private val tones = GatedAudioOutput(toneOutput, gate)

    /**
     * Plays [tone] at [settings]; false, with [onEnd] called at once with null, when the settings or the
     * speaker mute silence it. Otherwise [onEnd] hears its real end, from the output's thread.
     */
    fun playTone(tone: Tone, settings: ToneSettings, speakerMuted: Boolean, onEnd: (PlaybackEnd?) -> Unit = {}): Boolean =
        toneSynth.play(tones, tone, settings, speakerMuted, onEnd)
}
