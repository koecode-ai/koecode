// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.connection.log
import android.content.Context
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioTimestamp
import android.media.AudioTrack

/**
 * A streaming `AudioTrack`, mono PCM 16-bit at [sampleRate], for [AudioTrackOutput]. It plays with the
 * attributes [attributes] gave when it was built and turns stale when they change (the route moved to or
 * from a Bluetooth communication device), so the output rebuilds it between clips.
 */
class AudioTrackSink(
    override val sampleRate: Int,
    private val attributes: () -> AudioAttributes,
) : PcmSink {
    private val builtWith: AudioAttributes = attributes()

    private val track: AudioTrack = run {
        val minBytes = AudioTrack.getMinBufferSize(sampleRate, AudioFormat.CHANNEL_OUT_MONO, AudioFormat.ENCODING_PCM_16BIT)
        val bytes = maxOf(minBytes * 2, sampleRate * BYTES_PER_FRAME * BUFFER_MS / 1000)
        val track = AudioTrack.Builder()
            .setAudioAttributes(builtWith)
            .setAudioFormat(
                AudioFormat.Builder()
                    .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                    .setSampleRate(sampleRate)
                    .setChannelMask(AudioFormat.CHANNEL_OUT_MONO)
                    .build(),
            )
            .setTransferMode(AudioTrack.MODE_STREAM)
            .setBufferSizeInBytes(bytes)
            .build()
        if (track.state != AudioTrack.STATE_INITIALIZED) {
            track.release()
            throw IllegalStateException("AudioTrack at $sampleRate Hz did not initialize")
        }
        // A streaming track waits for a full buffer before it starts: a short tone would never sound. It
        // starts with the first few milliseconds instead.
        runCatching { track.setStartThresholdInFrames(minOf(track.bufferSizeInFrames, sampleRate * START_MS / 1000).coerceAtLeast(1)) }
        track
    }

    override fun play() = track.play()

    override fun write(samples: ShortArray, offset: Int, count: Int): Int =
        track.write(samples, offset, count, AudioTrack.WRITE_NON_BLOCKING)

    override fun headPosition(): Long = track.playbackHeadPosition.toLong() and 0xFFFF_FFFFL

    override fun timestamp(): PresentedFrame? {
        val stamp = AudioTimestamp()
        if (!track.getTimestamp(stamp)) return null
        return PresentedFrame(stamp.framePosition, stamp.nanoTime)
    }

    override fun pauseAndFlush() {
        track.pause()
        track.flush()
    }

    override fun isStale(): Boolean = attributes().usage != builtWith.usage

    override fun describeRoute(): String? = track.routedDevice?.let { AudioDevices.describe(it).toString() }

    override fun release() = track.release()

    companion object {
        private const val BYTES_PER_FRAME = 2

        /** The track's buffer: the most written ahead of what sounds (what a «skip» throws away). */
        private const val BUFFER_MS = 200

        /** How much must be written before the track starts. */
        private const val START_MS = 20
    }
}

/**
 * The attributes of our playback: `USAGE_VOICE_COMMUNICATION`
 * while our communication device is Bluetooth, so the TTS and the tones go to the headset with the
 * capture (HFP, LE Audio), and `USAGE_ASSISTANT` otherwise (speaker, cable, Bluetooth media).
 */
fun voicePlaybackAttributes(bluetoothCommunication: Boolean, contentType: Int): AudioAttributes =
    AudioAttributes.Builder()
        .setUsage(if (bluetoothCommunication) AudioAttributes.USAGE_VOICE_COMMUNICATION else AudioAttributes.USAGE_ASSISTANT)
        .setContentType(contentType)
        .build()

/**
 * Transient audio focus that lets others duck while the TTS speaks:
 * requested when its output becomes busy and given back when it drained ([AudioTrackOutput.onActiveChanged]).
 * A loss is only logged: calls reach the route machine through the audio mode, and «skip» is the user's.
 */
class VoiceAudioFocus(
    context: Context,
    private val attributes: () -> AudioAttributes,
    private val logger: VoiceLogger,
) {
    private val am: AudioManager = context.getSystemService(AudioManager::class.java)
    private var request: AudioFocusRequest? = null

    private val listener = AudioManager.OnAudioFocusChangeListener { change ->
        logger.log("audio_focus_change", "change" to change)
    }

    /** From the output's playback thread. */
    @Synchronized
    fun onActiveChanged(active: Boolean) {
        if (active) {
            if (request != null) return
            val focus = AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN_TRANSIENT_MAY_DUCK)
                .setAudioAttributes(attributes())
                .setOnAudioFocusChangeListener(listener)
                .build()
            val result = am.requestAudioFocus(focus)
            logger.log("audio_focus_request", "granted" to (result == AudioManager.AUDIOFOCUS_REQUEST_GRANTED))
            if (result == AudioManager.AUDIOFOCUS_REQUEST_GRANTED) request = focus
        } else {
            request?.let(am::abandonAudioFocusRequest)
            request = null
        }
    }
}
