// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.time

/**
 * The clock the voice controllers read, injected so the tests drive it ([FakeClock] in testFixtures).
 * Monotonic milliseconds (on Android, `SystemClock.elapsedRealtime()`): an instant of it is only
 * comparable with another of the same clock, never a time of day.
 *
 * The transition functions never read it: whatever they need of the time comes in the event or the
 * context.
 */
fun interface MonotonicClock {
    fun nowMs(): Long
}
