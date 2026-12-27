// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.AgentLogin
import ai.koecode.koewire.AgentOrigin
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.AgentSettings
import ai.koecode.koewire.AgentsChanged
import ai.koecode.koewire.AgentsListResult
import ai.koecode.koewire.AgentsSettingsChanged
import ai.koecode.koewire.AgentsStartingResult
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.ProjectStartingAgent
import ai.koecode.koewire.ProjectUpsert
import ai.koecode.state.agents.AgentCatalogRef
import ai.koecode.state.agents.StartingAgentsRef
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The engine's agent catalogue in the state: loaded by `agents.list`, replaced whole by `agents.changed`. */
class AgentCatalogStateTest {
    private fun agent(id: String, installed: Boolean = true) =
        CatalogAgent(id, name = id, provider = AgentProvider.Acp, origin = AgentOrigin.Included, installed = installed, login = AgentLogin.Unchecked)

    @Test
    fun `the catalogue is held once loaded and each change replaces it whole`() {
        val empty = EngineState("e1")
        assertNull(empty.agentCatalog)
        assertFalse(AgentCatalogRef in empty.heldLists, "not loaded: not loaded again with the sessions")
        assertEquals(empty, empty.reduce(KoeWire.event(AgentsChanged(listOf(agent("x"))))).copy(agentCatalog = null))

        val loaded = AgentCatalogRef.applyTo(empty, AgentsListResult(listOf(agent("claude_code"), agent("fake-acp"))), 0)
        assertEquals(listOf("claude_code", "fake-acp"), loaded.agentCatalog?.map { it.id })
        assertTrue(AgentCatalogRef in loaded.heldLists, "loaded again after a reconnection")

        val changed = loaded.reduce(KoeWire.event(AgentsChanged(listOf(agent("fake-acp"), agent("gemini", installed = false)))))
        assertEquals(listOf("fake-acp", "gemini"), changed.agentCatalog?.map { it.id })
        assertEquals(false, changed.agentCatalog?.last()?.installed)
    }

    @Test
    fun `the agent a session starts on is read again after what decides it changes, and only then`() {
        val project = KoeWire.project("p1").copy(agent = "codex")
        val state = EngineState("e1", projects = mapOf("p1" to project), agentCatalog = emptyList())
        val changes = listOf(AgentsChanged(emptyList()), AgentsSettingsChanged(AgentSettings(sessionAgent = "codex", planAgent = "codex", coAuthorship = false, agents = emptyList())), ProjectUpsert(project.copy(agent = null)))
        for (change in changes) assertEquals(emptyList<HeldList<*, *>>(), state.reduce(KoeWire.event(change)).staleLists, "not held: not asked for")

        val said = AgentsStartingResult(agent = "claude_code", projects = listOf(ProjectStartingAgent("p1", "codex"), ProjectStartingAgent("p2")))
        val loaded = StartingAgentsRef.applyTo(state, said, 0)
        assertTrue(StartingAgentsRef in loaded.heldLists, "loaded again after a reconnection")
        assertEquals("codex", loaded.startingAgents?.agentIn("p1"))
        assertNull(loaded.startingAgents?.agentIn("p2"), "none can run there")
        assertEquals("claude_code", loaded.startingAgents?.agentIn("new"))
        for (change in changes) {
            val stale = loaded.reduce(KoeWire.event(change))
            assertEquals(listOf<HeldList<*, *>>(StartingAgentsRef), stale.staleLists, "$change")
            assertEquals(said, stale.startingAgents?.said, "shown until the next one comes")
            assertEquals(emptyList<HeldList<*, *>>(), stale.withReloading(StartingAgentsRef).staleLists)
        }
        assertEquals(emptyList<HeldList<*, *>>(), loaded.reduce(KoeWire.event(ProjectUpsert(project.copy(name = "Other")))).staleLists, "its agent is the same")
    }
}
