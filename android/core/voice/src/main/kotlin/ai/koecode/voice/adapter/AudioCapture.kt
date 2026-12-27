// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.audio.SpeechDetector
import ai.koecode.voice.route.AudioRouteController
import ai.koecode.voice.route.AudioRouteEvent
import ai.koecode.voice.route.AudioRouteState
import ai.koecode.voice.time.MonotonicClock
import ai.koecode.voice.time.TimerScheduler
import java.util.concurrent.Executor
import java.util.concurrent.atomic.AtomicBoolean

/**
 * The adapter's capture (Swift's `SharedAudioCapture`): one [CaptureRun] at a time on the capture thread,
 * each with its own generation; the microphone's level for the meter; and the watchdog (Swift's
 * `checkWatchdog`). The route machine drives it ([start], [teardown]). What a run reports is posted to the
 * voice thread and sent to [routeController], unless the run was torn down meanwhile.
 *
 * [start], [teardown] and the watchdog run on the voice thread; each run on [captureThread].
 *
 * @param pipeline the pipeline of a run, over the VAD it was started with; `isCurrent` tells (on the voice
 *   thread) whether that run is still the current one.
 */
internal class AudioCapture(
    private val routeController: AudioRouteController,
    private val routes: AudioRoutePlatform,
    private val captureThread: Executor,
    private val clock: MonotonicClock,
    private val timers: TimerScheduler,
    private val listener: VoiceAudioListener,
    private val post: (() -> Unit) -> Unit,
    private val pipeline: (detector: SpeechDetector, isCurrent: () -> Boolean) -> UtterancePipeline,
) {
    /** Each capture run has its own generation; a run keeps reading while it is the current one. */
    @Volatile
    private var generation = 0L

    /** The run in progress, so a teardown can unblock its source ([CaptureRun.stop]). */
    @Volatile
    private var running: CaptureRun? = null

    @Volatile
    private var lastFrameAtMs = 0L

    @Volatile
    private var lastAudibleAtMs = 0L

    private val silenceSignaled = AtomicBoolean(false)

    /** A new run with [detector] (null: the VAD did not load, the start fails). */
    fun start(detector: SpeechDetector?) {
        val run = ++generation
        captureThread.execute { run(run, detector) }
    }

    /** Ends the run in progress; `TeardownCompleted` comes once the capture thread is free of it. */
    fun teardown() {
        generation++
        stopWatchdog()
        // A recorder stuck in a read (the stale tap the watchdog caught) would hold the capture thread forever.
        running?.stop()
        captureThread.execute { post { routeController.send(AudioRouteEvent.TeardownCompleted) } }
    }

    /** One capture run, on the capture thread, until it is torn down or its source fails. */
    private fun run(run: Long, detector: SpeechDetector?) {
        val isActive = { generation == run }
        if (!isActive()) return
        if (detector == null) {
            postRoute(run, AudioRouteEvent.StartFailed(micHeld = false))
            return
        }
        val capture = CaptureRun(pipeline(detector, isActive), clock) { level -> post { listener.onInputLevel(level) } }
        running = capture
        val end = try {
            capture.run(
                open = routes::beginCapture,
                isActive = isActive,
                onStarted = {
                    val now = clock.nowMs()
                    lastFrameAtMs = now
                    lastAudibleAtMs = now
                    post { started(run) }
                },
                onFrame = ::noteFrame,
            )
        } finally {
            if (running === capture) running = null
        }
        val event = when (end) {
            // Torn down while opening: its stop may have missed the source, and a stop's DeactivateSession
            // may have run before beginCapture took the route. Give it back unless a new run holds it.
            CaptureRun.End.Abandoned -> return post { if (!routeController.state.value.isActive) routes.deactivateSession() }
            is CaptureRun.End.Ended -> if (end.started) return else AudioRouteEvent.StartFailed(micHeld = false)
            is CaptureRun.End.Failed -> when {
                !end.started -> AudioRouteEvent.StartFailed(micHeld = end.kind == CaptureException.Kind.MicHeld)
                end.kind == CaptureException.Kind.DeadObject -> AudioRouteEvent.MediaServicesReset
                else -> AudioRouteEvent.InputDeviceDied
            }
        }
        postRoute(run, event)
    }

    /** Sends [event] of capture [run] on the voice thread, unless the run was torn down meanwhile. */
    private fun postRoute(run: Long, event: AudioRouteEvent) = post {
        if (run == generation) routeController.send(event)
    }

    private fun started(run: Long) {
        if (run != generation) return
        startWatchdog()
        routeController.send(AudioRouteEvent.StartSucceeded(routes.routeHasBluetooth()))
    }

    /** Capture thread: the watchdog's clocks. A non-zero sample means the mic hears something. */
    private fun noteFrame(frame: ShortArray) {
        val now = clock.nowMs()
        lastFrameAtMs = now
        if (frame.any { it.toInt() != 0 }) {
            lastAudibleAtMs = now
            if (silenceSignaled.compareAndSet(true, false)) post { listener.onHearingSilenceChanged(false) }
        }
    }

    // The watchdog (Swift's `checkWatchdog`)

    private fun startWatchdog() {
        clearSilenceSignal()
        armWatchdog()
    }

    fun stopWatchdog() {
        timers.cancel(VoiceAudioAdapter.WATCHDOG_KEY)
        clearSilenceSignal()
    }

    private fun armWatchdog() = timers.schedule(VoiceAudioAdapter.WATCHDOG_KEY, VoiceAudioAdapter.WATCHDOG_INTERVAL_MS) { checkWatchdog() }

    private fun clearSilenceSignal() {
        if (silenceSignaled.compareAndSet(true, false)) listener.onHearingSilenceChanged(false)
    }

    /**
     * Only with capture stable: no read for more than [VoiceAudioAdapter.TAP_STALE_MS] is a dead recorder
     * (restart). Zeros for more than [VoiceAudioAdapter.SILENT_MS] are a revoked permission (terminal) or,
     * with the permission, a mic muted at the source, which is only signalled: restarting does not fix it.
     */
    private fun checkWatchdog() {
        armWatchdog()
        if (routeController.state.value != AudioRouteState.Capturing) return
        val now = clock.nowMs()
        if (now - lastFrameAtMs > VoiceAudioAdapter.TAP_STALE_MS) {
            routeController.send(AudioRouteEvent.WatchdogTapStale)
            return
        }
        if (now - lastAudibleAtMs <= VoiceAudioAdapter.SILENT_MS) return
        if (!routes.hasMicPermission()) {
            routeController.send(AudioRouteEvent.MicPermissionRevoked)
            return
        }
        if (silenceSignaled.compareAndSet(false, true)) listener.onHearingSilenceChanged(true)
    }
}
