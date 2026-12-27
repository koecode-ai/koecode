// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import ai.koecode.android.TestFixtures
import ai.koecode.koewire.AgentLogin
import ai.koecode.koewire.AgentOrigin
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.ProviderCapability
import ai.koecode.koewire.SessionKind
import ai.koecode.state.ClientState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class SessionAgentTest {
    private val fakeAcp = CatalogAgent("fake-acp", "Fake ACP", AgentProvider.Acp, AgentOrigin.Included, installed = true, login = AgentLogin.Ok)

    private fun acp(id: String = "s", agent: String? = "fake-acp", capabilities: List<ProviderCapability>? = listOf(ProviderCapability.Resume)) =
        TestFixtures.session(id).copy(provider = AgentProvider.Acp, agent = agent, providerCapabilities = capabilities)

    @Test
    fun `the agent's terminal is decided by agent_terminal alone`() {
        assertTrue("an agent announcing agent_terminal", acp(capabilities = listOf(ProviderCapability.AgentTerminal)).hasAgentTerminal)
        assertFalse("pty_terminal alone does not count", acp(capabilities = listOf(ProviderCapability.PtyTerminal)).hasAgentTerminal)
        assertFalse("ACP without it", acp().hasAgentTerminal)
        assertTrue(
            "Claude Code announcing it",
            TestFixtures.session("cc").copy(
                provider = AgentProvider.ClaudeCode,
                providerCapabilities = listOf(ProviderCapability.PtyTerminal, ProviderCapability.AgentTerminal),
            ).hasAgentTerminal,
        )
        assertFalse(
            "OpenCode without it",
            TestFixtures.session("oc").copy(provider = AgentProvider.Opencode, providerCapabilities = listOf(ProviderCapability.Resume)).hasAgentTerminal,
        )
        assertFalse("a shell", TestFixtures.session("sh").copy(kind = SessionKind.Shell).hasAgentTerminal)
    }

    @Test
    fun `only claude_code is Claude Code`() {
        assertTrue(TestFixtures.session("cc").copy(provider = AgentProvider.ClaudeCode).isClaudeCode)
        for (provider in listOf(AgentProvider.Acp, AgentProvider.Codex, AgentProvider.Opencode, AgentProvider.Unknown("grok"))) {
            assertFalse("$provider", TestFixtures.session("s").copy(provider = provider).isClaudeCode)
        }
        assertFalse("a shell", TestFixtures.session("sh").copy(kind = SessionKind.Shell).isClaudeCode)
    }

    @Test
    fun `an unknown agent is named by the catalogue, else by its raw id, with the generic icon`() {
        assertEquals(AgentIconResources.generic, SessionAgent.of(acp(), listOf(fakeAcp))?.icon?.drawable)
        assertEquals(SessionAgent("fake-acp", name = "Fake ACP", icon = AgentIcon("fake-acp")), SessionAgent.of(acp(), listOf(fakeAcp)))
        assertEquals("gone from the catalogue", SessionAgent("fake-acp", name = "fake-acp", icon = AgentIcon("fake-acp")), SessionAgent.of(acp(), emptyList()))
        assertEquals("catalogue not loaded", SessionAgent("fake-acp", name = "fake-acp", icon = AgentIcon("fake-acp")), SessionAgent.of(acp(), null))
        val unknown = TestFixtures.session("u").copy(provider = AgentProvider.Unknown("grok"))
        assertEquals("an unknown provider", SessionAgent("grok", name = "grok", icon = AgentIcon("grok")), SessionAgent.of(unknown, null))
        assertEquals(
            "an ACP session without its agent id: the provider",
            SessionAgent("acp", name = "acp", icon = AgentIcon("acp")),
            SessionAgent.of(acp(agent = null), null),
        )
    }

    @Test
    fun `an included ACP agent draws its own icon, by its catalogue id, not the provider's`() {
        for (id in AgentIconSource.ids()) {
            val agent = SessionAgent.of(acp(agent = id), null)
            assertEquals(id, AgentIcon(id), agent?.icon)
            assertEquals(id, AgentIconResources.byId.getValue(id), agent?.icon?.drawable)
        }
        assertEquals("copilot", AgentIcon("copilot"), SessionAgent.of(acp(agent = "copilot"), null)?.icon)
    }

    @Test
    fun `native agents keep their own icon, and their own name when the catalogue does not give one`() {
        val codex = TestFixtures.session("c").copy(provider = AgentProvider.Codex)
        assertEquals(SessionAgent("codex", nameRes = R.string.provider_codex, icon = AgentIcon("codex")), SessionAgent.of(codex, null))
        val named = CatalogAgent("codex", "Codex CLI", AgentProvider.Codex, AgentOrigin.Included, installed = true, login = AgentLogin.Ok)
        assertEquals(SessionAgent("codex", name = "Codex CLI", icon = AgentIcon("codex")), SessionAgent.of(codex, listOf(named)))
        val opencode = TestFixtures.session("o").copy(provider = AgentProvider.Opencode)
        assertEquals(SessionAgent("opencode", nameRes = R.string.provider_opencode, icon = AgentIcon("opencode")), SessionAgent.of(opencode, null))
        assertEquals(SessionAgent("claude_code", nameRes = R.string.claude_code, icon = AgentIcon("claude_code")), SessionAgent.of(TestFixtures.session("cc"), null))
    }

    @Test
    fun `the list names every agent but Claude Code, which it leaves unnamed`() {
        val engine = TestFixtures.engine(
            "e1",
            sessions = listOf(
                acp("acp"),
                TestFixtures.session("cc", sortOrder = 1).copy(provider = AgentProvider.ClaudeCode),
                TestFixtures.session("sh", sortOrder = 3).copy(kind = SessionKind.Shell),
            ),
        ).let { it.copy(state = it.state.withAgentCatalog(listOf(fakeAcp))) }
        val rows = SessionListModel.of(ClientState(listOf(engine))).projects.single().sessions.associateBy { it.ref.sessionId }
        assertEquals(SessionAgent("fake-acp", name = "Fake ACP", icon = AgentIcon("fake-acp")), rows.getValue("acp").agent)
        assertNull(rows.getValue("cc").agent)
        assertNull(rows.getValue("sh").agent)
    }
}
