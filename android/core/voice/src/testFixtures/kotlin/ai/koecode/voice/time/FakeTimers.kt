// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.time

/** A clock the test moves by hand. Usually moved by [FakeTimerScheduler.advanceBy], which fires timers too. */
class FakeClock(var nowMs: Long = 0) : MonotonicClock {
    override fun nowMs(): Long = nowMs
}

/**
 * Timers that fire only when the test moves time with [advanceBy]: in due order, ties in the order they
 * were armed, each with the [clock] set to its due instant. A timer armed while firing another one fires
 * in the same [advanceBy] if it falls due within it. No thread and no real waiting.
 */
class FakeTimerScheduler(val clock: FakeClock = FakeClock()) : TimerScheduler {
    private class Pending(val key: String, val dueMs: Long, val order: Long, val fire: () -> Unit)

    private val pending = mutableMapOf<String, Pending>()
    private var armed = 0L

    /** The keys of the timers armed and not yet fired nor cancelled. */
    val pendingKeys: Set<String> get() = pending.keys.toSet()

    /** When [key] falls due, or null if it is not pending. */
    fun dueMs(key: String): Long? = pending[key]?.dueMs

    override fun schedule(key: String, delayMs: Long, fire: () -> Unit) {
        pending[key] = Pending(key, clock.nowMs + delayMs, armed++, fire)
    }

    override fun cancel(key: String) {
        pending.remove(key)
    }

    override fun cancelAll() {
        pending.clear()
    }

    /** Moves time forward by [ms], firing in order every timer that falls due on the way. */
    fun advanceBy(ms: Long) {
        require(ms >= 0) { "time only moves forward" }
        val end = clock.nowMs + ms
        while (true) {
            val next = pending.values
                .filter { it.dueMs <= end }
                .minWithOrNull(compareBy<Pending>({ it.dueMs }, { it.order }))
                ?: break
            pending.remove(next.key)
            clock.nowMs = maxOf(clock.nowMs, next.dueMs)
            next.fire()
        }
        clock.nowMs = end
    }
}
