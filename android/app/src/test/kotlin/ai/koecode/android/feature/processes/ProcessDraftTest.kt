// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.processes

import ai.koecode.android.TestFixtures
import ai.koecode.koewire.ProcessDefineParams
import ai.koecode.koewire.ProjectProcess
import ai.koecode.koewire.ProjectProcessState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** The editor's checks, the iPhone's (`ProjectProcessesPanel.validate`), and what `process.define` gets. */
class ProcessDraftTest {
    private val web = ProjectProcess(id = "w", projectId = TestFixtures.P1, rev = 1, name = "Web", command = "npm run dev", createdAt = 0, state = ProjectProcessState.Idle)

    private fun draft(name: String, command: String = "make", id: String = "n") = ProcessDraft(id = id, isNew = id == "n", name = name, command = command)

    @Test
    fun `name and command must not be blank once trimmed, the name first`() {
        assertEquals(ProcessDraftError.NameRequired, draft("  \n", command = "").validate(emptyList()))
        assertEquals(ProcessDraftError.CommandRequired, draft("Docs", command = " \t ").validate(emptyList()))
        assertNull(draft("Docs").validate(emptyList()))
    }

    @Test
    fun `the name is unique in the project regardless of case, except for the process itself`() {
        assertEquals(ProcessDraftError.NameTaken("WEB"), draft(" WEB ").validate(listOf(web)))
        assertNull("its own name", draft("web", id = "w").validate(listOf(web)))
        assertNull(draft("Website").validate(listOf(web)))
    }

    @Test
    fun `process define gets the fields trimmed, a blank folder or URL as none, and the draft's id`() {
        val params = ProcessDraft(id = "n", isNew = true, name = " Docs ", command = " npm run docs ", folder = " site ", url = "   ").params(TestFixtures.P1)
        assertEquals(ProcessDefineParams(projectId = TestFixtures.P1, processId = "n", name = "Docs", command = "npm run docs", folder = "site", url = null), params)
    }

    @Test
    fun `an edited process keeps its fields and id, and each new one gets its own id`() {
        val edited = ProcessDraft.of(web.copy(folder = "app", url = "http://localhost:4200"))
        assertEquals(ProcessDraft(id = "w", isNew = false, name = "Web", command = "npm run dev", folder = "app", url = "http://localhost:4200"), edited)
        assertNotEquals(ProcessDraft.new().id, ProcessDraft.new().id)
    }

    @Test
    fun `the states read as the iPhone's`() {
        assertEquals(ProcessPhase.Finished, ProcessPhase.of(ProjectProcessState.Exited))
        assertEquals(ProcessPhase.Failed, ProcessPhase.of(ProjectProcessState.Failed))
        assertEquals(ProcessPhase.Stopped, ProcessPhase.of(ProjectProcessState.Unknown("paused")))
        assertEquals(setOf(ProcessPhase.Running, ProcessPhase.Stopping), ProcessPhase.entries.filter { it.isAlive }.toSet())
    }
}
