// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.time

/**
 * One-shot timers by key, the only way the voice controllers wait: the state machines ask for a timer as
 * an effect and the controller arms it here (Swift's `pendingTimers` of `AudioRouteController`).
 *
 * Like the controllers, it is not thread-safe: it is used from the voice thread only, and [schedule]'s
 * `fire` runs on that thread. In the app it sits on a `CoroutineScope` confined to that thread; in the
 * tests, `FakeTimerScheduler` fires them when its `FakeClock` is advanced, with no real waiting.
 */
interface TimerScheduler {
    /** Arms [key] to fire after [delayMs], replacing a pending timer with the same key. */
    fun schedule(key: String, delayMs: Long, fire: () -> Unit)

    /** Cancels the pending timer [key], if any. */
    fun cancel(key: String)

    /**
     * Cancels every pending timer, whoever armed it: only the scheduler's owner calls it (when the voice
     * shuts down). A controller cancels its own timers by key.
     */
    fun cancelAll()
}
