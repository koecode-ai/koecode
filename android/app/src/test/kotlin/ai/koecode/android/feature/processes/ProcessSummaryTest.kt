// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.processes

import ai.koecode.android.TestFixtures
import ai.koecode.koewire.ProjectProcessState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ProcessSummaryTest {
    private fun summary(vararg states: ProjectProcessState) =
        ProcessSummary.of(states.mapIndexed { index, state -> TestFixtures.process("p$index", state) })

    @Test
    fun `running and stopping count, green with the number`() {
        val summary = summary(ProjectProcessState.Running, ProjectProcessState.Stopping, ProjectProcessState.Stopped)
        assertEquals(ProcessIconTint.Running, summary.tint)
        assertEquals(2, summary.badge)
    }

    @Test
    fun `one failed is red, and the badge keeps the number running`() {
        val summary = summary(ProjectProcessState.Failed, ProjectProcessState.Running)
        assertEquals(ProcessIconTint.Failed, summary.tint)
        assertEquals(1, summary.badge)
        val alone = summary(ProjectProcessState.Failed)
        assertEquals(ProcessIconTint.Failed, alone.tint)
        assertNull("red with none running: no number", alone.badge)
    }

    @Test
    fun `none running nor failed is the usual icon with no number`() {
        for (summary in listOf(
            summary(),
            summary(ProjectProcessState.Idle, ProjectProcessState.Stopped, ProjectProcessState.Exited, ProjectProcessState.Unknown("new")),
            ProcessSummary.None,
        )) {
            assertEquals(ProcessIconTint.Plain, summary.tint)
            assertNull(summary.badge)
        }
    }
}
