// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

/**
 * Monotonic milliseconds: the default clock of whatever measures time spans (the transport's idle
 * time, the outbox's time to live). Not a date; the tests pass their own clock instead.
 */
fun monotonicMs(): Long = System.nanoTime() / 1_000_000
