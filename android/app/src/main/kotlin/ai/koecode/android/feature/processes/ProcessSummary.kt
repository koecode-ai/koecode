// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.processes

import ai.koecode.koewire.ProjectProcess

/** The tint of a project's processes icon: red with one failed, else green with one running, else its usual colour. */
enum class ProcessIconTint { Plain, Running, Failed }

/**
 * A project's processes as the icon of its top bar tells them: how many run (running or stopping, as the processes
 * screen paints them alive) and whether one failed (the [ProcessPhase.Failed] the screen paints red).
 */
data class ProcessSummary(val running: Int = 0, val failed: Boolean = false) {
    val tint: ProcessIconTint
        get() = when {
            failed -> ProcessIconTint.Failed
            running > 0 -> ProcessIconTint.Running
            else -> ProcessIconTint.Plain
        }

    /** The number on the icon's badge; null shows none. Kept with the red tint. */
    val badge: Int? get() = running.takeIf { it > 0 }

    companion object {
        /** No list held yet, or none of its processes runs nor failed: the icon as always. */
        val None = ProcessSummary()

        fun of(processes: List<ProjectProcess>): ProcessSummary = ProcessSummary(
            running = processes.count { it.phase.isAlive },
            failed = processes.any { it.phase == ProcessPhase.Failed },
        )
    }
}
