// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

/** One counter per generation. Reset on adoption, even for short sessions. */
internal class Backoff {
    private var wait = 500L
    fun next(): Long = wait.also { wait = (it * 2).coerceAtMost(10_000) }
    fun reset() { wait = 500 }
}
