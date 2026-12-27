// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.adapter.CaptureException
import ai.koecode.voice.audio.AudioFrameSource
import ai.koecode.voice.audio.Pcm
import android.annotation.SuppressLint
import android.media.AudioDeviceInfo
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioRecord
import android.media.AudioRecordingConfiguration
import android.media.AudioRouting
import android.media.MediaRecorder
import java.util.concurrent.Executor
import java.util.concurrent.atomic.AtomicBoolean

/** The recorder's audio source. The iPhone captures without echo cancellation, and so does the default. */
enum class MicSource(val audioSource: Int) {
    /** Tuned for recognition, no echo cancellation (the iPhone's choice): the default. */
    VoiceRecognition(MediaRecorder.AudioSource.VOICE_RECOGNITION),

    /** With the platform's echo cancellation: an option to compare on a real phone, no UI. */
    VoiceCommunication(MediaRecorder.AudioSource.VOICE_COMMUNICATION),
    ;

    /** For the logs: "voice_recognition", "voice_communication". */
    val label: String get() = if (this == VoiceRecognition) "voice_recognition" else "voice_communication"

    companion object {
        val DEFAULT = VoiceRecognition
    }
}

/**
 * The single owner of the microphone (the iPhone's `SharedAudioCapture`): an [AudioRecord] at 16 kHz mono
 * PCM 16-bit, read in frames of [Pcm.FRAME_SAMPLES] on the thread that calls [run] (the capture thread,
 * never the main one), with the preferred input and the failures the route machine
 * tells apart ([CaptureException]).
 *
 * The caller holds `RECORD_AUDIO` (`AndroidAudioRoutes.hasMicPermission`); without it the start fails.
 *
 * @param preferredInput the input chosen by `AndroidAudioRoutes` ("the last one wins"), or null for the
 *   system's choice. A Bluetooth input also needs its communication device, which the routes set first.
 * @param listener what the recorder learns while it runs, called on [callbackExecutor].
 */
class MicAudioSource(
    private val source: MicSource,
    private val preferredInput: AudioDeviceInfo?,
    private val callbackExecutor: Executor,
    private val listener: Listener,
) : AudioFrameSource {
    /** What the recorder learns while it runs. */
    interface Listener {
        /** The device the recorder reads from now: at the start, and whenever the system moves it. */
        fun onRouted(device: AudioDeviceInfo?)

        /**
         * Another app with priority took the microphone (a call, an assistant): the recorder keeps running
         * but gets only zeros (`AudioRecordingConfiguration.isClientSilenced`).
         */
        fun onSilenced()

        /** The app that silenced the recorder let go of the microphone: it hears again. Only after [onSilenced]. */
        fun onUnsilenced()
    }

    override val label: String get() = "mic:${source.label}"

    /** The recorder of the run in progress, guarded by [recordLock] against [stop] on another thread. */
    private val recordLock = Any()
    private var running: AudioRecord? = null
    private var stopped = false

    @SuppressLint("MissingPermission") // Checked by the caller (AndroidAudioRoutes.hasMicPermission).
    override fun run(isActive: () -> Boolean, onStarted: (Map<String, Any?>) -> Unit, onFrame: (ShortArray) -> Unit) {
        val minBuffer = AudioRecord.getMinBufferSize(Pcm.SAMPLE_RATE, CHANNEL, ENCODING)
        if (minBuffer <= 0) throw CaptureException(CaptureException.Kind.Failed, "AudioRecord.getMinBufferSize failed: $minBuffer")
        // Room for ~0.5 s, so a slow VAD step never drops audio.
        val bufferBytes = maxOf(minBuffer, Pcm.FRAME_SAMPLES * BYTES_PER_SAMPLE * BUFFER_FRAMES)
        val record = try {
            AudioRecord.Builder()
                .setAudioSource(source.audioSource)
                .setAudioFormat(AudioFormat.Builder().setSampleRate(Pcm.SAMPLE_RATE).setChannelMask(CHANNEL).setEncoding(ENCODING).build())
                .setBufferSizeInBytes(bufferBytes)
                .build()
        } catch (e: UnsupportedOperationException) {
            throw CaptureException(CaptureException.Kind.Failed, "AudioRecord could not be built", e)
        } catch (e: SecurityException) {
            throw CaptureException(CaptureException.Kind.Failed, "RECORD_AUDIO not granted", e)
        }
        // Called on the main looper (the capture thread has none), handed to the callback executor.
        val routing = AudioRouting.OnRoutingChangedListener { router ->
            val device = router.routedDevice
            callbackExecutor.execute { listener.onRouted(device) }
        }
        // Both edges: silenced, and hearing again once the other app lets go (each reported once per change).
        val silenced = AtomicBoolean(false)
        val silencing = object : AudioManager.AudioRecordingCallback() {
            override fun onRecordingConfigChanged(configs: List<AudioRecordingConfiguration>) {
                val ours = configs.firstOrNull { it.clientAudioSessionId == record.audioSessionId } ?: return
                if (ours.isClientSilenced) {
                    if (silenced.compareAndSet(false, true)) listener.onSilenced()
                } else if (silenced.compareAndSet(true, false)) {
                    listener.onUnsilenced()
                }
            }
        }
        try {
            if (record.state != AudioRecord.STATE_INITIALIZED) {
                throw CaptureException(CaptureException.Kind.Failed, "AudioRecord not initialized (state=${record.state})")
            }
            preferredInput?.let(record::setPreferredDevice)
            try {
                record.startRecording()
            } catch (e: IllegalStateException) {
                throw CaptureException(CaptureException.Kind.MicHeld, "AudioRecord.startRecording failed", e)
            }
            // Another client with priority holds the mic: either the start is refused or we only get zeros.
            if (record.recordingState != AudioRecord.RECORDSTATE_RECORDING) {
                throw CaptureException(CaptureException.Kind.MicHeld, "AudioRecord did not start (the mic is held)")
            }
            if (record.activeRecordingConfiguration?.isClientSilenced == true) {
                throw CaptureException(CaptureException.Kind.MicHeld, "AudioRecord is silenced (another app holds the mic)")
            }
            synchronized(recordLock) {
                if (stopped) return
                running = record
            }
            record.addOnRoutingChangedListener(routing, null)
            record.registerAudioRecordingCallback(callbackExecutor, silencing)
            val device = record.routedDevice
            callbackExecutor.execute { listener.onRouted(device) }
            onStarted(
                linkedMapOf(
                    "source" to source.label,
                    "sample_rate" to record.sampleRate,
                    "min_buffer_bytes" to minBuffer,
                    "buffer_bytes" to bufferBytes,
                    "preferred_input" to preferredInput?.let(AudioDevices::describe),
                    "device" to device?.let(AudioDevices::describe),
                    "session" to record.audioSessionId,
                ),
            )
            readLoop(record, isActive, onFrame)
        } finally {
            record.removeOnRoutingChangedListener(routing)
            record.unregisterAudioRecordingCallback(silencing)
            synchronized(recordLock) {
                running = null
                if (record.recordingState == AudioRecord.RECORDSTATE_RECORDING) runCatching { record.stop() }
                record.release()
            }
        }
    }

    /** Stopping the recorder wakes a blocked [AudioRecord.read], which returns and lets [run] see it ended. */
    override fun stop() {
        synchronized(recordLock) {
            stopped = true
            running?.let { record -> runCatching { record.stop() } }
        }
    }

    private fun readLoop(record: AudioRecord, isActive: () -> Boolean, onFrame: (ShortArray) -> Unit) {
        while (isActive()) {
            val frame = ShortArray(Pcm.FRAME_SAMPLES)
            var filled = 0
            while (filled < frame.size && isActive()) {
                val n = record.read(frame, filled, frame.size - filled, AudioRecord.READ_BLOCKING)
                when {
                    n == AudioRecord.ERROR_DEAD_OBJECT ->
                        throw CaptureException(CaptureException.Kind.DeadObject, "AudioRecord.read: dead object (the audio server restarted)")
                    n < 0 -> throw CaptureException(CaptureException.Kind.Failed, "AudioRecord.read error $n")
                }
                filled += n
            }
            if (filled == frame.size) onFrame(frame)
        }
    }

    private companion object {
        const val CHANNEL = AudioFormat.CHANNEL_IN_MONO
        const val ENCODING = AudioFormat.ENCODING_PCM_16BIT
        const val BYTES_PER_SAMPLE = 2
        const val BUFFER_FRAMES = 16
    }
}
