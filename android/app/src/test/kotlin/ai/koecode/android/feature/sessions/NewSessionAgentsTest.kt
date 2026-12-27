// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import ai.koecode.android.TestFixtures
import ai.koecode.koewire.AgentConfig
import ai.koecode.koewire.AgentLogin
import ai.koecode.koewire.AgentOrigin
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.AgentSettings
import ai.koecode.koewire.AgentsStartingResult
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.ProjectStartingAgent
import ai.koecode.koewire.Text
import ai.koecode.state.ClientState
import ai.koecode.state.agents.StartingAgents
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** «Nueva sesión»'s agents: the engine's catalogue, with an agent this app does not know («Fake ACP»). */
class NewSessionAgentsTest {
    private fun agent(
        id: String,
        name: String,
        provider: AgentProvider = AgentProvider.Acp,
        installed: Boolean = true,
        login: AgentLogin = AgentLogin.Ok,
        unavailable: Text? = null,
    ) = CatalogAgent(id, name, provider, AgentOrigin.Included, installed, login, unavailable = unavailable)

    private val catalog = listOf(
        agent("claude_code", "Claude Code", AgentProvider.ClaudeCode),
        agent("codex", "Codex", AgentProvider.Codex),
        agent("opencode", "OpenCode", AgentProvider.Opencode, login = AgentLogin.Unchecked),
        agent("fake-acp", "Fake ACP"),
        agent("gemini", "Gemini CLI", installed = false),
        agent("user-grok", "Grok", AgentProvider.Unknown("grok"), login = AgentLogin.Required),
    )

    private val claudeCode = StartingAgent.Agent("claude_code")

    private fun target(
        agents: List<CatalogAgent>?,
        settings: AgentSettings? = settings(),
        starting: StartingAgents? = StartingAgents(AgentsStartingResult(agent = "claude_code", projects = emptyList())),
    ): CreateTarget {
        val engine = TestFixtures.engine("e1")
        val read = engine.copy(state = engine.state.copy(agentCatalog = agents, agentSettings = settings, startingAgents = starting))
        return SessionListModel.of(ClientState(listOf(read))).createTargets.single()
    }

    @Test
    fun `only the installed agents come, in the catalogue's order, with its names, their icons and their status`() {
        val options = target(catalog).agents as AgentOptions.Catalog
        // Gemini CLI is not installed: Settings › Agentes lists it, with how to install it.
        assertEquals(listOf("Claude Code", "Codex", "OpenCode", "Fake ACP", "Grok"), options.agents.map { it.name })
        assertEquals(
            listOf(AgentIcon("claude_code"), AgentIcon("codex"), AgentIcon("opencode"), AgentIcon("fake-acp"), AgentIcon("user-grok")),
            options.agents.map { it.icon },
        )
        assertEquals(
            listOf(
                AgentStatus.Available, AgentStatus.Available,
                // Sign-in unknown: it can be chosen, with no mark.
                AgentStatus.Available,
                AgentStatus.Available, AgentStatus.SignedOut,
            ),
            options.agents.map { it.status },
        )
    }

    @Test
    fun `the agents not installed stay out, also as the default`() {
        val settings = AgentSettings(sessionAgent = "gemini", planAgent = "claude_code", coAuthorship = true, agents = emptyList())
        val options = AgentOptions.of(catalog, settings, claudeCode)
        assertEquals(listOf("claude_code", "codex", "opencode", "fake-acp", "user-grok"), options.agents.map { it.id })
    }

    @Test
    fun `every icon of the common source has its own drawable, and the table has no other`() {
        val ids = AgentIconSource.ids()
        assertTrue("the common source read from the wrong place: $ids", "opencode" in ids)
        for (id in ids) assertNotEquals("$id draws the generic icon", AgentIconResources.generic, AgentIcon.of(id).drawable)
        assertEquals("the generated table and assets/agents/icons", ids, AgentIconResources.byId.keys)
    }

    @Test
    fun `an agent without an icon of its own draws the generic one`() {
        for (id in listOf("user-x", "unknown-agent", "fake-acp", "generic")) {
            assertEquals(id, AgentIconResources.generic, AgentIcon.of(id).drawable)
        }
        assertEquals(R.drawable.agent_icon_generic, AgentIconResources.generic)
    }

    @Test
    fun `the agent chosen is sent with the catalogue's id, untouched`() {
        val options = target(catalog).agents
        assertEquals(AgentPick.Ready("fake-acp"), AgentPick.of(options, "fake-acp"))
        assertEquals("nothing chosen: nothing sent, the engine starts on its own", AgentPick.Ready(null), AgentPick.of(options, null))
    }

    @Test
    fun `an agent not installed, signed out or unavailable cannot create`() {
        val reason = Text(code = "agent_too_old", text = "Too old")
        val options = AgentOptions.Catalog(
            (catalog + agent("old", "Old", unavailable = reason)).map(AgentChoice::of), claudeCode,
        )
        assertEquals(AgentPick.Blocked, AgentPick.of(options, "gemini"))
        assertEquals(AgentPick.Blocked, AgentPick.of(options, "user-grok"))
        assertEquals(AgentPick.Blocked, AgentPick.of(options, "old"))
        assertEquals(AgentStatus.Unavailable, options.agents.last().status)
        assertEquals(reason, options.agents.last().reason)
    }

    @Test
    fun `a catalogue change or another engine keeps the agent it lists, else shows the one the engine starts on`() {
        val options = AgentOptions.Catalog(catalog.map(AgentChoice::of), StartingAgent.Agent("opencode"))
        assertEquals("still listed, even if it no longer runs: the dialog says why", "gemini", options.kept("gemini")?.id)
        assertEquals("gone from the catalogue (or not in this engine's)", "opencode", options.kept("removed")?.id)
    }

    @Test
    fun `an engine with no agent to start on creates nothing until one is chosen`() {
        assertEquals(AgentPick.Blocked, AgentPick.of(AgentOptions.Catalog(emptyList(), StartingAgent.None), null))
        val none = AgentOptions.Catalog(catalog.map(AgentChoice::of), StartingAgent.None)
        assertNull(none.kept(null))
        assertEquals(AgentPick.Blocked, AgentPick.of(none, null))
        assertEquals(AgentPick.Ready("codex"), AgentPick.of(none, "codex"))
        val single = AgentOptions.Catalog(catalog.take(1).map(AgentChoice::of), claudeCode, picker = false)
        assertTrue("the only one there is can be chosen", single.startingOn(StartingAgent.None).picker)
        assertFalse(single.startingOn(StartingAgent.Agent("claude_code")).picker)
    }

    // --- The agent of the folder's project ---

    private fun settings(vararg hidden: String) = AgentSettings(
        sessionAgent = "claude_code", planAgent = "claude_code", coAuthorship = true,
        agents = hidden.map { AgentConfig(id = it, newSession = false, plans = false) },
    )

    @Test
    fun `each project comes with the agent the engine says its sessions start on, whatever its own is`() {
        val projects = listOf(TestFixtures.project("p1", "One").copy(agent = "codex"), TestFixtures.project("p2", "Two"), TestFixtures.project("p3", "Three"))
        val engine = TestFixtures.engine("e1", projects = projects)
        fun target(starting: StartingAgents?) =
            SessionListModel.of(ClientState(listOf(engine.copy(state = engine.state.copy(agentCatalog = catalog, agentSettings = settings(), startingAgents = starting))))).createTargets.single()
        assertEquals("not said yet", AgentOptions.Loading, target(null).agents)
        val said = AgentsStartingResult(agent = "fake-acp", projects = listOf(ProjectStartingAgent("p1", "opencode"), ProjectStartingAgent("p2")))
        val target = target(StartingAgents(said))
        assertEquals(
            listOf(StartingAgent.Agent("opencode"), StartingAgent.None, StartingAgent.Agent("fake-acp")),
            target.projects.map { it.starting },
        )
        assertEquals(StartingAgent.Agent("fake-acp"), (target.agents as AgentOptions.Catalog).starting)
    }

    /** A target whose engine says it starts on each of [agents] in the project named after it, and on Claude Code in «/plain» and anywhere else. */
    private fun inProjects(options: AgentOptions, vararg agents: String) = CreateTarget(
        "e1", "Studio",
        agents.map { ProjectChoice("p-$it", it, "/$it", starting = StartingAgent.Agent(it)) } +
            ProjectChoice("p-plain", "plain", "/plain", starting = StartingAgent.Agent("claude_code")),
        if (options is AgentOptions.Catalog) options.copy(starting = StartingAgent.Agent("claude_code")) else options,
    )

    /** The agent the form shows at [folder], which is also the one that starts; what it sends is [pick]. */
    private fun CreateTarget.shown(folder: String, picked: String? = null, pending: ProjectChoice? = null) =
        (agentsAt(FolderPlace.of(projects + listOfNotNull(pending), folder), picked) as AgentOptions.Catalog).kept(picked)?.id

    private fun CreateTarget.pick(folder: String, picked: String? = null, pending: ProjectChoice? = null) =
        AgentPick.of(agentsAt(FolderPlace.of(projects + listOfNotNull(pending), folder), picked), picked)

    @Test
    fun `a session shows the agent the engine starts on in its project, and sends none`() {
        val target = inProjects(AgentOptions.of(catalog, settings(), claudeCode), "codex", "opencode")
        val pending = NewProjectDraft("New", "/new").choice()
        assertEquals("codex", target.shown("/codex/sub"))
        assertEquals("another folder, another project", "opencode", target.shown("/opencode"))
        assertEquals("claude_code", target.shown("/plain"))
        assertEquals("no folder yet", "claude_code", target.shown(""))
        assertEquals("a project not made yet", "claude_code", target.shown("/new", pending = pending))
        for (folder in listOf("/codex/sub", "/opencode", "/plain", "")) assertEquals(folder, AgentPick.Ready(null), target.pick(folder))
        assertEquals(AgentPick.Ready(null), target.pick("/new", pending = pending))
    }

    @Test
    fun `an agent chosen by hand stays when the folder changes, and is sent`() {
        val target = inProjects(AgentOptions.of(catalog, settings(), claudeCode), "codex", "opencode")
        for (folder in listOf("/codex", "/opencode", "/plain")) assertEquals(AgentPick.Ready("fake-acp"), target.pick(folder, picked = "fake-acp"))
        assertEquals("also the one that starts there", AgentPick.Ready("codex"), target.pick("/codex", picked = "codex"))
    }

    @Test
    fun `a project whose agent is signed out shows it with its notice, and creates nothing`() {
        val target = inProjects(AgentOptions.of(catalog, settings(), claudeCode), "user-grok")
        assertEquals("user-grok", target.shown("/user-grok"))
        assertEquals(AgentPick.Blocked, target.pick("/user-grok"))
    }

    @Test
    fun `a project's agent hidden from «Nueva sesión» is listed in that project alone`() {
        val target = inProjects(AgentOptions.of(catalog, settings("codex"), claudeCode), "codex")
        fun listed(folder: String, picked: String? = null) =
            (target.agentsAt(FolderPlace.of(target.projects, folder), picked) as AgentOptions.Catalog).agents.map { it.id }
        assertEquals("codex", target.shown("/codex"))
        assertEquals(listOf("claude_code", "opencode", "fake-acp", "user-grok", "codex"), listed("/codex"))
        assertEquals(listOf("claude_code", "opencode", "fake-acp", "user-grok"), listed("/plain"))
        assertEquals("chosen by hand there, it stays", AgentPick.Ready("codex"), target.pick("/plain", picked = "codex"))
        // An agent chosen on another engine and hidden on this one, where no project has it, is not brought back.
        assertEquals(AgentPick.Ready(null), inProjects(AgentOptions.of(catalog, settings("codex"), claudeCode)).pick("/plain", picked = "codex"))
    }

    @Test
    fun `with one agent enabled there is a picker only where the project's agent is another`() {
        val target = inProjects(AgentOptions.of(catalog, settings("codex", "opencode", "fake-acp", "user-grok"), claudeCode), "claude_code", "codex")
        fun options(folder: String) = target.agentsAt(FolderPlace.of(target.projects, folder), null) as AgentOptions.Catalog
        assertFalse(options("/plain").picker)
        assertFalse(options("/claude_code").picker)
        assertTrue(options("/codex").picker)
        assertEquals("codex", target.shown("/codex"))
        assertEquals("taken back by hand", AgentPick.Ready("claude_code"), target.pick("/codex", picked = "claude_code"))
    }

    @Test
    fun `an engine still loading its agents waits, whatever the project's agent is`() {
        assertEquals(AgentOptions.Loading, target(null).agents)
        assertEquals("the starting agent not said yet", AgentOptions.Loading, target(catalog, starting = null).agents)
        assertEquals("the settings not read yet", AgentOptions.Loading, target(catalog, settings = null).agents)
        assertEquals(AgentPick.Blocked, AgentPick.of(AgentOptions.Loading, null))
        assertEquals(AgentPick.Blocked, inProjects(AgentOptions.Loading, "codex").pick("/codex"))
    }
}
