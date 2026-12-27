// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import android.os.SystemClock
import androidx.lifecycle.ViewModel
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

enum class ScreenDuration(val minutes: Int) {
    System(0), Two(2), Five(5), Ten(10), Fifteen(15), Thirty(30), Always(-1)
}

// Keep the last input across activity recreation, without retaining its window.
class ScreenDeadline(private val now: () -> Long = SystemClock::elapsedRealtime) : ViewModel() {
    var choice = ScreenDuration.System
        private set
    private var lastInput = now()

    fun select(value: ScreenDuration) {
        if (value != choice) {
            choice = value
            input()
        }
    }

    fun input() { lastInput = now() }

    fun remaining(active: Boolean): Long = when {
        !active || choice == ScreenDuration.System -> 0L
        choice == ScreenDuration.Always -> Long.MAX_VALUE
        else -> (lastInput + choice.minutes * 60_000L - now()).coerceAtLeast(0L)
    }
}

internal class ScreenAwake(
    private val deadline: ScreenDeadline,
    private val scope: CoroutineScope,
    private val request: (Boolean) -> Unit,
) {
    private var active = false
    private var held = false
    private var timer: Job? = null

    fun select(choice: ScreenDuration) {
        deadline.select(choice)
        refresh()
    }

    fun foreground(value: Boolean) {
        active = value
        refresh()
    }

    fun input() {
        if (!active || deadline.choice.minutes <= 0) return
        deadline.input()
        if (!held) refresh()
    }

    private fun refresh() {
        timer?.cancel()
        timer = null
        val remaining = deadline.remaining(active)
        if (held != (remaining > 0)) {
            held = remaining > 0
            request(held)
        }
        if (held && deadline.choice != ScreenDuration.Always) {
            timer = scope.launch {
                delay(remaining)
                refresh()
            }
        }
    }
}
