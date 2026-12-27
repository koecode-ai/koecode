// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.audio.AudioFrameSource
import ai.koecode.voice.audio.AudioOutput
import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.audio.PlaybackEnd
import ai.koecode.voice.audio.PlaybackListener
import ai.koecode.voice.audio.SpeechDetector
import ai.koecode.voice.recognition.RecognizerSelection
import ai.koecode.voice.route.AudioInputSelection
import ai.koecode.voice.time.FakeClock
import java.util.Collections
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit

// The fake audio services of the adapter: shared by its tests here and by voice mode's tests in :app.

class FakeRoutes : AudioRoutePlatform {
    val sources = Collections.synchronizedList(mutableListOf<ScriptedSource>())
    val preferred = mutableListOf<AudioInputSelection>()
    var deactivations = 0
    var bluetoothIds: Set<String> = emptySet()
    var onBluetooth = false
    var micPermission = true

    /** The next source fails to start with it. */
    @Volatile
    var failNextStart: Exception? = null

    /** While set, [beginCapture] counts down [beginEntered] and waits for it: a start caught mid-way. */
    @Volatile
    var holdBegin: CountDownLatch? = null
    val beginEntered = CountDownLatch(1)

    /** Whether the route is taken for capture: [beginCapture] takes it, [deactivateSession] gives it back. */
    @Volatile
    var holdsRoute = false

    override fun beginCapture(): AudioFrameSource {
        holdBegin?.let {
            beginEntered.countDown()
            it.await()
        }
        holdsRoute = true
        val failure = failNextStart
        failNextStart = null
        return ScriptedSource(failure).also { sources += it }
    }

    override fun deactivateSession() {
        holdsRoute = false
        deactivations++
    }

    override fun setPreferredInput(selection: AudioInputSelection) {
        preferred += selection
    }

    override fun bluetoothInputIds(): Set<String> = bluetoothIds

    override fun routeHasBluetooth(): Boolean = onBluetooth

    override fun hasMicPermission(): Boolean = micPermission
}

/**
 * A capture source the test feeds: [run] blocks the capture thread, delivering each frame given to [feed]
 * and acknowledging it, until the run is no longer active.
 */
class ScriptedSource(private val startFailure: Exception?) : AudioFrameSource {
    private sealed interface Item {
        class Frames(val frames: List<ShortArray>, val done: CountDownLatch) : Item

        class Fail(val error: Exception) : Item
    }

    private val items = LinkedBlockingQueue<Item>()
    private val started = CountDownLatch(1)

    @Volatile
    var ended = false
        private set

    /** How many times a teardown asked it to unblock ([AudioFrameSource.stop]). */
    @Volatile
    var stops = 0
        private set

    override val label get() = "scripted"

    override fun stop() {
        stops++
    }

    override fun run(isActive: () -> Boolean, onStarted: (Map<String, Any?>) -> Unit, onFrame: (ShortArray) -> Unit) {
        try {
            startFailure?.let { throw it }
            onStarted(emptyMap())
            started.countDown()
            while (isActive()) {
                when (val item = items.poll(5, TimeUnit.MILLISECONDS) ?: continue) {
                    is Item.Frames -> {
                        item.frames.forEach(onFrame)
                        item.done.countDown()
                    }
                    is Item.Fail -> throw item.error
                }
            }
        } finally {
            ended = true
        }
    }

    fun awaitStarted() = check(started.await(5, TimeUnit.SECONDS)) { "source did not start" }

    /** Delivers [frames] on the capture thread and waits until they were processed. */
    fun feed(frames: List<ShortArray>) {
        awaitStarted()
        val done = CountDownLatch(1)
        items.put(Item.Frames(frames, done))
        check(done.await(5, TimeUnit.SECONDS)) { "frames not processed" }
    }

    /** The next read fails with [error]. */
    fun fail(error: Exception) = items.put(Item.Fail(error))

    fun close() = items.put(Item.Fail(IllegalStateException("closed")))
}

/** Hears speech in frames whose first sample is loud. */
class FakeDetector : SpeechDetector {
    @Volatile
    var resets = 0

    @Volatile
    var closed = false

    override fun isSpeech(frame: ShortArray): Boolean = frame[0] > 100

    override fun reset() {
        resets++
    }

    override fun close() {
        closed = true
    }
}

/** Records what it is asked to play; the test starts and ends each clip, at the clock's time. */
class FakeOutput(private val clock: FakeClock) : AudioOutput {
    class Play(val clip: PcmClip, val kind: String, val listener: PlaybackListener) {
        var ended = false
    }

    val plays = mutableListOf<Play>()
    var stops = 0

    val kinds: List<String> get() = plays.map { it.kind }

    override fun play(clip: PcmClip, kind: String, listener: PlaybackListener) {
        plays += Play(clip, kind, listener)
    }

    override fun stop() {
        stops++
        plays.filter { !it.ended }.forEach { end(plays.indexOf(it), completed = false) }
    }

    fun start(index: Int) = plays[index].listener.onStarted()

    fun end(index: Int, completed: Boolean = true) {
        val play = plays[index]
        if (play.ended) return
        play.ended = true
        if (completed) play.listener.onStarted()
        play.listener.onEnded(PlaybackEnd(completed, endedAtMs = clock.nowMs, outputLatencyMs = 20))
    }

    /** Starts and ends every clip not ended yet. */
    fun endAll() = plays.indices.forEach { end(it) }
}

class RecordingListener : VoiceAudioListener {
    val selections = mutableListOf<RecognizerSelection>()
    val partials = mutableListOf<String>()
    val silence = mutableListOf<Boolean>()
    var headphonesLost = 0

    override fun onRecognizerSelected(selection: RecognizerSelection) {
        selections += selection
    }

    override fun onPartialTranscription(text: String) {
        partials += text
    }

    override fun onHearingSilenceChanged(silent: Boolean) {
        silence += silent
    }

    override fun onHeadphonesLost() {
        headphonesLost++
    }
}
