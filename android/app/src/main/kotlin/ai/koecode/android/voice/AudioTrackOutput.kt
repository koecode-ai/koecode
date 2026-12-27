// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.connection.log
import ai.koecode.voice.audio.AudioOutput
import ai.koecode.voice.audio.PcmClip
import ai.koecode.voice.audio.PlaybackEnd
import ai.koecode.voice.audio.PlaybackListener
import ai.koecode.voice.time.MonotonicClock
import java.util.concurrent.TimeUnit
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock

/**
 * Where [AudioTrackOutput] writes: a streaming `AudioTrack` on the device ([AudioTrackSink]), a fake in the
 * JVM tests. Used from the output's playback thread only.
 */
interface PcmSink {
    val sampleRate: Int

    /** Starts consuming what is written (idempotent). */
    fun play()

    /** Writes without blocking: the frames accepted (0 when the buffer is full), negative on error. */
    fun write(samples: ShortArray, offset: Int, count: Int): Int

    /** Frames the mixer consumed since the last [flush]. */
    fun headPosition(): Long

    /** A frame recently presented at the output and when (`System.nanoTime`), or null when unknown. */
    fun timestamp(): PresentedFrame?

    /** Stops consuming at once and drops what was not consumed; [headPosition] starts again at 0. */
    fun pauseAndFlush()

    /** The attributes it was built with no longer match the route: rebuild it before the next clip. */
    fun isStale(): Boolean = false

    /** The device it plays on, for the logs. */
    fun describeRoute(): String? = null

    fun release()
}

/** [PcmSink.timestamp]: [framePosition] left the speaker at [nanoTime]. */
data class PresentedFrame(val framePosition: Long, val nanoTime: Long)

/**
 * Our own [AudioOutput]: every clip goes into one streaming sink, back to back,
 * and its end is the real one: the mixer consumed its last frame ([PcmSink.headPosition]), and
 * [PcmSink.timestamp] says how long that frame still takes to leave the speaker or the headphones
 * ([PlaybackEnd.outputLatencyMs]). Not the clip's duration, which would open the VAD while the end still
 * sounds (iPhone: the player node's completion + `outputLatency`).
 *
 * One playback thread ([threadName]) owns the sink: it writes without blocking, polls the head every
 * [POLL_MS] while something plays, and calls the listeners. A clip at another rate, or a sink whose
 * attributes no longer follow the route ([PcmSink.isStale]), waits until what plays drained and then gets
 * a new sink. [IDLE_RELEASE_MS] after everything drained the sink is paused and flushed; [onActiveChanged]
 * hears the output become busy and idle (the audio focus).
 */
class AudioTrackOutput(
    private val threadName: String,
    private val openSink: (sampleRate: Int) -> PcmSink,
    private val clock: MonotonicClock,
    private val logger: VoiceLogger = VoiceLogger.NONE,
    private val onActiveChanged: (active: Boolean) -> Unit = {},
    private val nanoTime: () -> Long = System::nanoTime,
    startThread: Boolean = true,
) : AudioOutput, AutoCloseable {
    private class Entry(val clip: PcmClip, val kind: String, val listener: PlaybackListener) {
        var startFrame = 0L
        var endFrame = 0L
        var started = false
    }

    private val lock = ReentrantLock()
    private val wake = lock.newCondition()

    // Under [lock]: what callers hand to the playback thread.
    private val inbox = ArrayDeque<Entry>()
    private val toCancel = mutableListOf<Entry>()
    private var stopRequested = false
    private var closed = false

    // Playback thread only.
    private var sink: PcmSink? = null
    /** Written or being written, in order; [writeIndex] is the first one not fully written. */
    private val inFlight = ArrayDeque<Entry>()
    private var writeIndex = 0
    private var writeOffset = 0
    private var framesQueued = 0L
    private var lastHead = 0L
    private var lastProgressAtMs = 0L
    private var active = false
    private var sinkPlaying = false
    /** When the sink last started to play: a timestamp older than that is from before a flush. */
    private var playingSinceNanos = 0L

    /** When the stream drained, while it waits [IDLE_RELEASE_MS] for another clip before pausing. */
    private var idleSinceMs: Long? = null

    /** Clips taken from the inbox that wait for the sink (another rate, or a stale sink, while one drains). */
    private val pending = ArrayDeque<Entry>()

    override fun play(clip: PcmClip, kind: String, listener: PlaybackListener) {
        val rejected = lock.withLock {
            if (closed) {
                true
            } else {
                inbox.addLast(Entry(clip, kind, listener))
                wake.signal()
                false
            }
        }
        if (rejected) listener.onEnded(PlaybackEnd(completed = false, endedAtMs = clock.nowMs(), outputLatencyMs = 0))
    }

    override fun stop() {
        lock.withLock {
            toCancel += inbox
            inbox.clear()
            stopRequested = true
            wake.signal()
        }
    }

    /** Stops the playback thread; what was queued ends as not completed. */
    override fun close() {
        lock.withLock {
            if (closed) return
            closed = true
            stopRequested = true
            toCancel += inbox
            inbox.clear()
            wake.signal()
        }
        if (thread == null) step()
    }

    private fun loop() {
        while (true) {
            val waitMs = step()
            lock.withLock {
                if (closed && !stopRequested) return
                if (inbox.isEmpty() && !stopRequested && !closed) {
                    if (waitMs == null) wake.await() else wake.await(waitMs, TimeUnit.MILLISECONDS)
                }
            }
        }
    }

    /**
     * One turn of the playback thread: handles a stop, takes new clips, writes, and reports the starts and
     * ends the head passed. Returns how long to wait before the next turn, or null to wait for a clip.
     * Internal for the tests, which drive it without the thread.
     */
    internal fun step(): Long? {
        val (cancelled, stopping, closing, arrived) = lock.withLock {
            val cancelled = toCancel.toList()
            toCancel.clear()
            val stopping = stopRequested
            stopRequested = false
            val arrived = if (closed) emptyList() else inbox.toList().also { inbox.clear() }
            Turn(cancelled, stopping, closed, arrived)
        }
        if (stopping) {
            val dropped = inFlight.toList() + pending.toList() + cancelled
            pending.clear()
            resetStream(paused = true)
            endAll(dropped, "stopped")
        }
        if (closing) {
            sink?.release()
            sink = null
            setActive(false)
            return null
        }
        pending.addAll(arrived)
        // The ends first, so a clip waiting for the stream to drain gets its sink in the same turn.
        progress()
        admit()
        write()
        if (inFlight.isNotEmpty() || pending.isNotEmpty()) {
            idleSinceMs = null
            return POLL_MS
        }
        // Drained. The sink keeps running a while, so the next sentence follows without a restart and the
        // last frames, already in the route's pipeline, are not cut; then it pauses and the focus goes.
        val now = clock.nowMs()
        val idleSince = idleSinceMs ?: now.also { idleSinceMs = it }
        if (active && now - idleSince < IDLE_RELEASE_MS) return IDLE_RELEASE_MS - (now - idleSince)
        idleSinceMs = null
        if (framesQueued > 0) resetStream(paused = true)
        setActive(false)
        return null
    }

    private data class Turn(val cancelled: List<Entry>, val stopping: Boolean, val closing: Boolean, val arrived: List<Entry>)

    /** Moves pending clips into the stream while they fit the current sink. */
    private fun admit() {
        while (pending.isNotEmpty()) {
            val next = pending.first()
            val current = sink
            val fits = current != null && current.sampleRate == next.clip.sampleRate && !current.isStale()
            if (!fits) {
                if (inFlight.isNotEmpty()) return // Let what plays drain first.
                if (!openFor(next)) {
                    pending.removeFirst()
                    end(next, completed = false, latencyMs = 0, reason = "sink_failed")
                    continue
                }
            }
            pending.removeFirst()
            if (next.clip.samples.isEmpty()) {
                // Nothing to sound: it ends where the stream is, after what precedes it.
                next.startFrame = framesQueued
                next.endFrame = framesQueued
            } else {
                next.startFrame = framesQueued
                next.endFrame = framesQueued + next.clip.samples.size
                framesQueued = next.endFrame
            }
            if (inFlight.isEmpty()) lastProgressAtMs = clock.nowMs()
            inFlight.addLast(next)
            setActive(true)
        }
    }

    /** A new sink for [entry]'s rate. False when the platform refused it. */
    private fun openFor(entry: Entry): Boolean {
        sink?.release()
        sink = null
        resetCounters()
        return try {
            sink = openSink(entry.clip.sampleRate)
            lastProgressAtMs = clock.nowMs()
            logger.log("playback_sink", "output" to threadName, "sample_rate" to entry.clip.sampleRate, "route" to sink?.describeRoute())
            true
        } catch (error: Exception) {
            logger.log("playback_error", "output" to threadName, "kind" to entry.kind, "error" to error.toString())
            false
        }
    }

    /** Writes what fits of the clips not fully written, in order. */
    private fun write() {
        val sink = sink ?: return
        while (writeIndex < inFlight.size) {
            val entry = inFlight[writeIndex]
            val samples = entry.clip.samples
            if (writeOffset >= samples.size) {
                writeIndex++
                writeOffset = 0
                continue
            }
            val written = sink.write(samples, writeOffset, samples.size - writeOffset)
            if (written < 0) {
                fail("write_error_$written")
                return
            }
            if (written == 0) break // Full: the next turn.
            writeOffset += written
            if (!sinkPlaying) {
                sinkPlaying = true
                playingSinceNanos = nanoTime()
                sink.play()
            }
        }
    }

    /** Reports the starts and the ends the head passed; a head that stopped moving fails what plays. */
    private fun progress() {
        val sink = sink ?: return
        if (inFlight.isEmpty()) return
        val head = sink.headPosition()
        val now = clock.nowMs()
        if (head != lastHead) {
            lastHead = head
            lastProgressAtMs = now
        }
        while (inFlight.isNotEmpty()) {
            val entry = inFlight.first()
            if (!entry.started && (head > entry.startFrame || entry.endFrame == entry.startFrame)) {
                entry.started = true
                logger.log("playback_start", "output" to threadName, "kind" to entry.kind, "audio_ms" to entry.clip.durationMs, "route" to sink.describeRoute())
                entry.listener.onStarted()
            }
            if (head < entry.endFrame) break
            inFlight.removeFirst()
            writeIndex = (writeIndex - 1).coerceAtLeast(0)
            end(entry, completed = true, latencyMs = latencyOf(sink, entry.endFrame), reason = "completed")
        }
        val stalled = inFlight.isNotEmpty() && now - lastProgressAtMs > STALL_MS
        if (stalled) fail("stalled")
    }

    /** How long after now the frame [endFrame] leaves the output, from the sink's timestamp; 0 when unknown. */
    private fun latencyOf(sink: PcmSink, endFrame: Long): Long {
        val stamp = sink.timestamp()?.takeIf { it.nanoTime >= playingSinceNanos } ?: return 0
        val presentedNanos = stamp.nanoTime + (endFrame - stamp.framePosition) * NANOS_PER_SECOND / sink.sampleRate
        val latencyMs = (presentedNanos - nanoTime()) / NANOS_PER_MS
        return latencyMs.coerceIn(0, MAX_LATENCY_MS)
    }

    /** The sink failed: what plays and what waits end as not completed, and the next clip gets a new sink. */
    private fun fail(reason: String) {
        val dropped = inFlight.toList() + pending.toList()
        pending.clear()
        logger.log("playback_error", "output" to threadName, "error" to reason, "clips" to dropped.size)
        resetStream(paused = true)
        sink?.release()
        sink = null
        endAll(dropped, reason)
    }

    private fun resetStream(paused: Boolean) {
        if (paused && sinkPlaying) runCatching { sink?.pauseAndFlush() }
        inFlight.clear()
        resetCounters()
    }

    private fun resetCounters() {
        sinkPlaying = false
        writeIndex = 0
        writeOffset = 0
        framesQueued = 0
        lastHead = 0
        lastProgressAtMs = clock.nowMs()
    }

    private fun endAll(entries: List<Entry>, reason: String) {
        for (entry in entries) end(entry, completed = false, latencyMs = 0, reason = reason)
    }

    private fun end(entry: Entry, completed: Boolean, latencyMs: Long, reason: String) {
        val end = PlaybackEnd(completed = completed, endedAtMs = clock.nowMs(), outputLatencyMs = latencyMs)
        logger.log(
            "playback_end",
            "output" to threadName,
            "kind" to entry.kind,
            "reason" to reason,
            "audio_ms" to entry.clip.durationMs,
            "output_latency_ms" to latencyMs,
        )
        entry.listener.onEnded(end)
    }

    private fun setActive(value: Boolean) {
        if (active == value) return
        active = value
        runCatching { onActiveChanged(value) }
    }

    companion object {
        /** The head is checked this often while something plays: the end is known within this. */
        const val POLL_MS = 5L

        /** A head that does not move for this long with frames to play means the output is gone. */
        const val STALL_MS = 3_000L

        /** A drained stream waits this long for another clip before it pauses and gives the focus back. */
        const val IDLE_RELEASE_MS = 1_000L

        /** A timestamp that puts the end further than this is wrong (a stale one): ignored past it. */
        const val MAX_LATENCY_MS = 1_000L

        private const val NANOS_PER_SECOND = 1_000_000_000L
        private const val NANOS_PER_MS = 1_000_000L
    }

    /** Started last: every field above is set before the playback thread reads it. */
    private val thread: Thread? = if (startThread) Thread(::loop, threadName).apply { isDaemon = true; start() } else null
}
