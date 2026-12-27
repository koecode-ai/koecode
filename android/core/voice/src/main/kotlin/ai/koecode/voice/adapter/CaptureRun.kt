// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.audio.AudioFrameSource
import ai.koecode.voice.audio.InputLevelMeter
import ai.koecode.voice.time.MonotonicClock

/**
 * One capture run, the only loop over an input and an [UtterancePipeline]: voice mode's capture
 * ([AudioCapture]), the voice test and the debug `listen` command all go through it.
 *
 * [run] opens the source and feeds each frame to the level meter, to `onFrame` and to the [pipeline], until
 * the input ends or `isActive` turns false. Then the utterance in progress is confirmed if the input ended, or
 * dropped if the run was stopped. A source that fails drops it too, so its recognition session is cancelled
 * and no result is awaited for it. Blocks the calling (capture) thread; [stop] may come from any thread.
 *
 * @param onLevel the input's level (0–1), about every 100 ms ([InputLevelMeter]); null: no meter.
 */
class CaptureRun(
    private val pipeline: UtterancePipeline,
    private val clock: MonotonicClock,
    onLevel: ((Float) -> Unit)? = null,
) {
    /** How a run ended. */
    sealed interface End {
        /** The source delivered its first frames ([AudioFrameSource.run]'s `onStarted`). */
        val started: Boolean

        /** The input ended, or `isActive` turned false. */
        data class Ended(override val started: Boolean) : End

        /** No longer active once the source was open: it never ran. */
        data object Abandoned : End {
            override val started: Boolean get() = false
        }

        /** The source could not open or failed: [kind] tells why when it was a [CaptureException]. */
        data class Failed(override val started: Boolean, val error: Exception) : End {
            val kind: CaptureException.Kind? get() = (error as? CaptureException)?.kind
        }
    }

    private val meter = onLevel?.let(::InputLevelMeter)

    @Volatile
    private var source: AudioFrameSource? = null

    /**
     * Opens the input with [open] and runs it until it ends or [isActive] turns false. [onStarted] gets the
     * source's facts when it starts delivering; [onFrame] sees every frame before the pipeline does.
     */
    fun run(
        open: () -> AudioFrameSource,
        isActive: () -> Boolean,
        onStarted: (Map<String, Any?>) -> Unit = {},
        onFrame: (ShortArray) -> Unit = {},
    ): End {
        var started = false
        try {
            val opened = open()
            source = opened
            if (!isActive()) return End.Abandoned
            pipeline.start()
            opened.run(
                isActive,
                { facts ->
                    started = true
                    onStarted(facts)
                },
            ) { frame ->
                meter?.note(frame, clock.nowMs())
                onFrame(frame)
                pipeline.process(frame)
            }
            if (isActive()) pipeline.finish() else pipeline.stop()
            return End.Ended(started)
        } catch (e: Exception) {
            runCatching { pipeline.stop() }
            return End.Failed(started, e)
        } finally {
            source = null
        }
    }

    /**
     * From another thread, once `isActive` turned false: unblocks a source stuck in a read (a recorder that
     * stopped delivering), so the capture thread is free for the next run ([AudioFrameSource.stop]).
     */
    fun stop() {
        source?.stop()
    }
}
