// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.scenario

import java.io.Closeable
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * Plays the [Beat]s of the [script] and hands each [Applied] to [tell] (the host's protocol), all under
 * [lock], the host's own: the state and what the host sends change together.
 *
 * The first beat of an action is played at once, on the caller's thread, so the next action already sees
 * it (a second answer to a question, sent before the first one's beats are told, finds the next question
 * current). The rest follow in order on one thread, [delayMs] apart (0 in the tests; a few hundred ms
 * on the emulator, to see the session working).
 */
class BeatPlayer(
    private val script: ScenarioScript,
    private val lock: Any,
    private val delayMs: Long = 0,
    private val tell: (Applied) -> Unit,
) : Closeable {
    private val executor = Executors.newSingleThreadScheduledExecutor { r -> Thread(r, "scenario-beats").apply { isDaemon = true } }
    private var nextAt = 0L

    fun play(beats: List<Beat>) {
        if (beats.isEmpty()) return
        synchronized(lock) { script.apply(beats.first())?.let(tell) }
        for (beat in beats.drop(1)) {
            val delay = synchronized(this) {
                val now = System.nanoTime()
                nextAt = maxOf(now, nextAt) + TimeUnit.MILLISECONDS.toNanos(delayMs)
                nextAt - now
            }
            executor.schedule({ synchronized(lock) { script.apply(beat)?.let(tell) } }, delay, TimeUnit.NANOSECONDS)
        }
    }

    override fun close() {
        executor.shutdownNow()
    }
}
