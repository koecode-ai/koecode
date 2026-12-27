// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.tone

import ai.koecode.voice.audio.AudioOutput
import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.audio.PlaybackEnd
import ai.koecode.voice.audio.PlaybackListener
import kotlin.math.PI
import kotlin.math.roundToInt
import kotlin.math.sin

/** Which of the user's three volumes a tone follows (iPhone: `CloudSettingsService`). */
enum class ToneVolume { Feedback, Tool, Processing }

/**
 * The feedback tones, with the iPhone's notes, note lengths and levels (`FeedbackToneConfig` in
 * `VoiceDetectionConfig.swift`). [kind] names it on the [ai.koecode.voice.audio.AudioOutput].
 */
enum class Tone(
    /** One note per frequency, in Hz, one after another. */
    val frequencies: List<Double>,
    /** Length of each note, in seconds. */
    val noteSec: Double,
    /** The level baked into the tone, before the user's volume. */
    val level: Float,
    val volume: ToneVolume,
    /** iPhone `FeedbackSounds`: only «ready» and «sent» still sound when the user muted the speaker. */
    val silencedWhenSpeakerMuted: Boolean,
) {
    /** The microphone is listening: up, A4 → A5. */
    Ready(listOf(440.0, 880.0), 0.12, 0.8f, ToneVolume.Feedback, silencedWhenSpeakerMuted = false),

    /** The message went to the agent: down, A5 → A4. */
    Sent(listOf(880.0, 440.0), 0.12, 0.8f, ToneVolume.Feedback, silencedWhenSpeakerMuted = false),

    /** A tool runs: a short click. */
    Tool(listOf(1200.0), 0.05, 0.8f, ToneVolume.Tool, silencedWhenSpeakerMuted = true),

    /** The agent is still working after a long silence: soft low pulses. */
    Processing(listOf(220.0, 200.0, 220.0, 200.0), 0.08, 0.4f, ToneVolume.Processing, silencedWhenSpeakerMuted = true),

    /** Waiting for the connection: A4 → E4. */
    Reconnect(listOf(440.0, 330.0), 0.1, 0.5f, ToneVolume.Feedback, silencedWhenSpeakerMuted = true),

    /** A session in the background finished: A5 → D6. */
    SessionDone(listOf(880.0, 1175.0), 0.1, 0.5f, ToneVolume.Feedback, silencedWhenSpeakerMuted = true),

    /** The agent turned voice mode off: down, E5 → B4 → E4. */
    ListeningClosed(listOf(659.0, 494.0, 330.0), 0.12, 0.5f, ToneVolume.Feedback, silencedWhenSpeakerMuted = true),
    ;

    val kind: String get() = "tone.${name.lowercase()}"

    companion object {
        /** Silence before the processing tone sounds (iPhone: `processingSilenceThreshold`). */
        const val PROCESSING_SILENCE_MS = 10_000L
    }
}

/** The user's tone settings: a master switch and three volumes, 0–1, with the iPhone's defaults. */
class ToneSettings(
    val enabled: Boolean = true,
    feedbackVolume: Float = DEFAULT_FEEDBACK_VOLUME,
    toolVolume: Float = DEFAULT_TOOL_VOLUME,
    processingVolume: Float = DEFAULT_PROCESSING_VOLUME,
) {
    val feedbackVolume: Float = clamp(feedbackVolume)
    val toolVolume: Float = clamp(toolVolume)
    val processingVolume: Float = clamp(processingVolume)

    fun volume(kind: ToneVolume): Float = when (kind) {
        ToneVolume.Feedback -> feedbackVolume
        ToneVolume.Tool -> toolVolume
        ToneVolume.Processing -> processingVolume
    }

    fun volumeOf(tone: Tone): Float = volume(tone.volume)

    /** These settings with [kind]'s volume at [volume] (clamped). */
    fun with(kind: ToneVolume, volume: Float): ToneSettings = ToneSettings(
        enabled = enabled,
        feedbackVolume = if (kind == ToneVolume.Feedback) volume else feedbackVolume,
        toolVolume = if (kind == ToneVolume.Tool) volume else toolVolume,
        processingVolume = if (kind == ToneVolume.Processing) volume else processingVolume,
    )

    /** These settings with the master switch [enabled]. */
    fun withEnabled(enabled: Boolean): ToneSettings = ToneSettings(enabled, feedbackVolume, toolVolume, processingVolume)

    override fun equals(other: Any?): Boolean = other is ToneSettings && enabled == other.enabled &&
        feedbackVolume == other.feedbackVolume && toolVolume == other.toolVolume && processingVolume == other.processingVolume

    override fun hashCode(): Int =
        listOf(enabled, feedbackVolume, toolVolume, processingVolume).hashCode()

    override fun toString(): String =
        "ToneSettings(enabled=$enabled, feedback=$feedbackVolume, tool=$toolVolume, processing=$processingVolume)"

    companion object {
        const val DEFAULT_FEEDBACK_VOLUME = 0.8f
        const val DEFAULT_TOOL_VOLUME = 0.7f
        const val DEFAULT_PROCESSING_VOLUME = 0.7f

        private fun clamp(volume: Float): Float = if (volume.isNaN()) 0f else volume.coerceIn(0f, 1f)
    }
}

/**
 * Renders the tones as the iPhone does (`SharedAudioCapture.generateToneBuffer`): one sine per note, each
 * with a half-sine envelope (silent at both ends, so no clicks), at the tone's level times the user's
 * volume. [sampleRate] is the output's native rate, so nothing resamples them. Thread-safe.
 */
class ToneSynth(val sampleRate: Int) {
    init {
        require(sampleRate > 0) { "sampleRate $sampleRate" }
    }

    /** The waveform of each tone at full user volume, computed once. */
    private val waveforms: Map<Tone, FloatArray> = Tone.entries.associateWith(::waveform)

    /** Samples per note of [tone]. */
    fun samplesPerNote(tone: Tone): Int = (sampleRate * tone.noteSec).toInt()

    /**
     * [tone] at the user's [settings], or null when it must not sound: the switch is off, its volume is 0,
     * or the speaker is muted and the tone is not one of «ready» and «sent». Whoever waits for its end (the
     * ready tone) goes on at once on null, as on the iPhone.
     */
    fun render(tone: Tone, settings: ToneSettings, speakerMuted: Boolean = false): PcmClip? {
        if (!settings.enabled || (speakerMuted && tone.silencedWhenSpeakerMuted)) return null
        val volume = settings.volumeOf(tone)
        if (volume == 0f) return null
        val wave = waveforms.getValue(tone)
        return PcmClip(ShortArray(wave.size) { (wave[it] * volume * Short.MAX_VALUE).roundToInt().toShort() }, sampleRate)
    }

    /**
     * Renders [tone] and plays it on [output]; [onEnd] hears its real end, or null at once when it must not
     * sound ([render]). Returns whether it sounds.
     */
    fun play(
        output: AudioOutput,
        tone: Tone,
        settings: ToneSettings,
        speakerMuted: Boolean,
        onEnd: (PlaybackEnd?) -> Unit,
    ): Boolean {
        val clip = render(tone, settings, speakerMuted)
        if (clip == null) {
            onEnd(null)
            return false
        }
        output.play(
            clip,
            tone.kind,
            object : PlaybackListener {
                override fun onEnded(end: PlaybackEnd) = onEnd(end)
            },
        )
        return true
    }

    private fun waveform(tone: Tone): FloatArray {
        val perNote = samplesPerNote(tone)
        val out = FloatArray(perNote * tone.frequencies.size)
        tone.frequencies.forEachIndexed { note, frequency ->
            val start = note * perNote
            for (i in 0 until perNote) {
                val t = i.toDouble() / sampleRate
                val envelope = sin(PI * i / perNote)
                out[start + i] = (sin(2.0 * PI * frequency * t) * envelope * tone.level).toFloat()
            }
        }
        return out
    }
}
