// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.agents

import ai.koecode.android.feature.agents.AgentFixtures.catalog
import ai.koecode.android.feature.agents.AgentFixtures.config
import ai.koecode.android.feature.agents.AgentFixtures.settings
import ai.koecode.android.feature.sessions.AgentIcon
import ai.koecode.android.feature.sessions.AgentIconResources
import ai.koecode.android.feature.sessions.AgentOptions
import ai.koecode.android.feature.sessions.AgentPick
import ai.koecode.android.feature.sessions.StartingAgent
import ai.koecode.android.feature.sessions.AgentStatus
import ai.koecode.koewire.AgentConfigUpdate
import ai.koecode.koewire.AgentSettingsField
import ai.koecode.koewire.AgentsAddParams
import ai.koecode.koewire.AgentsUpdateSettingsParams
import ai.koecode.koewire.PermissionMode
import ai.koecode.koewire.Text
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Settings › Agentes as pure functions of the engine's catalogue and settings, and «Nueva sesión»'s shared rule. */
class AgentSettingsModelTest {
    private fun entry(id: String, with: ai.koecode.koewire.AgentSettings = settings) = AgentEntry.of(catalog, with, id)!!

    @Test
    fun `agents are grouped by availability in catalogue order`() {
        val page = AgentsPage.of(catalog, settings)
        assertTrue(page.detected.first().sessionDefault)
        assertEquals(listOf("claude_code", "codex", "opencode", "fake-acp"), page.detected.map { it.id })
        val fake = page.detected.last()
        assertEquals(AgentIcon("fake-acp"), fake.choice.icon)
        assertEquals(AgentIconResources.generic, fake.choice.icon.drawable)
        assertEquals(true, fake.agent.preview)
        val user = page.more.single { it.userAdded }
        assertEquals(AgentStatus.SignedOut, user.choice.status)
        assertEquals(AgentStatus.NotInstalled, page.more.single { it.id == "gemini" }.choice.status)
    }

    @Test
    fun `the default agent comes from the engine, never chosen by the app`() {
        val fake = AgentsPage.of(catalog, settings.copy(sessionAgent = "fake-acp"))
        assertEquals("fake-acp", fake.detected.single { it.sessionDefault }.id)
        assertEquals("claude_code", fake.detected.first().id)
        val nothing = AgentsPage.of(listOf(AgentFixtures.gemini), settings.copy(sessionAgent = "gemini"))
        assertTrue(nothing.detected.isEmpty())
        assertEquals(listOf("gemini"), nothing.more.map { it.id })
    }

    @Test
    fun `modes are the catalogue's, an unknown one by its id, a saved one no longer offered marked`() {
        val codex = entry("codex")
        assertEquals(listOf(PermissionMode.Plan, PermissionMode.AutoMode, PermissionMode.BypassPermissions), codex.modeChoices().map { it.mode })
        assertEquals(PermissionMode.AutoMode, codex.chosenMode())
        assertEquals(PermissionMode.Unknown("yolo"), entry("fake-acp").modeChoices().last().mode)
        val stale = entry("codex", settings.copy(agents = listOf(config("codex", mode = PermissionMode.AcceptEdits))))
        assertEquals(ModeChoice(PermissionMode.AcceptEdits, offered = false), stale.modeChoices().last())
        assertEquals(PermissionMode.AcceptEdits, stale.chosenMode())
        assertTrue(stale.copy(agent = stale.agent.copy(permissionModes = null)).modeChoices().isEmpty())
        assertTrue(entry("gemini").modeChoices().isEmpty())
    }

    @Test
    fun `models offer the agent's own first, none for an agent without models, a stale saved one marked`() {
        val codex = entry("codex")
        assertEquals(listOf(null, "gpt-5", "gpt-5-mini"), codex.modelChoices().map { it.value })
        assertNull(codex.chosenModel())
        assertTrue(entry("claude_code").modelChoices().isEmpty())
        val stale = entry("codex", settings.copy(agents = listOf(config("codex", model = "gpt-4"))))
        assertEquals(ModelChoice("gpt-4", offered = false), stale.modelChoices().last())
    }

    @Test
    fun `efforts offer the agent's default first, then the catalogue's levels by name`() {
        val codex = entry("codex")
        assertEquals(listOf(null, "low", "medium", "high"), codex.effortChoices().map { it.value })
        assertEquals(listOf(null, "Low", "Medium", "High"), codex.effortChoices().map { it.option?.displayName })
        // An agent that lists no levels has no field.
        assertTrue(entry("claude_code").effortChoices().isEmpty())
        assertTrue(entry("gemini").effortChoices().isEmpty())
    }

    @Test
    fun `the effort shown is the saved one, the agent's default when none or no longer offered`() {
        fun with(effort: String?) = settings.copy(agents = settings.agents.map { if (it.id == "codex") config("codex", effort = effort) else it })
        assertNull(entry("codex").chosenEffort())
        assertEquals("high", entry("codex", with("high")).chosenEffort())
        // A saved level the agent no longer offers shows «Agent's default», as the engine runs it.
        assertNull(entry("codex", with("xhigh")).chosenEffort())
        // Without the agent's configuration, the catalogue's effort in force.
        val noConfig = settings.copy(agents = settings.agents.filter { it.id != "codex" })
        val catalogDefault = catalog.map { if (it.id == "codex") it.copy(defaultEffort = "medium") else it }
        assertEquals("medium", AgentEntry.of(catalogDefault, noConfig, "codex")!!.chosenEffort())
    }

    @Test
    fun `the default agents keep their switches, an agent that cannot run unattended never runs plans`() {
        assertEquals(SwitchLock.SessionDefault, entry("claude_code").newSessionLock())
        assertEquals(SwitchLock.PlanDefault, entry("claude_code").plansLock())
        assertNull(entry("codex").newSessionLock())
        assertNull(entry("codex").plansLock())
        assertEquals(SwitchLock.NoPlans, entry("gemini").plansLock())
        val turnedOff = settings.copy(agents = listOf(config("codex", plans = false, plansSaved = true)))
        assertNull("the user turned it off: it can be turned on", entry("codex", turnedOff).plansLock())
    }

    @Test
    fun `the default agents offer the installed shown ones and those plans may run`() {
        val hidden = settings.copy(agents = settings.agents.map { if (it.id == "codex") it.copy(newSession = false) else it })
        assertEquals(listOf("claude_code", "opencode", "fake-acp", "user-grok"), sessionAgentChoices(catalog, hidden).map { it.id })
        assertEquals(listOf("claude_code", "codex", "opencode", "fake-acp", "user-grok"), planAgentChoices(catalog, settings).map { it.id })
    }

    @Test
    fun `an installed agent the engine cannot run is not offered as a default, and stays when it is the current one`() {
        val outdated = catalog.map { if (it.id == "codex") it.copy(unavailable = Text(code = "too_old", text = "Codex is too old")) else it }
        assertFalse("codex" in sessionAgentChoices(outdated, settings).map { it.id })
        assertFalse("codex" in planAgentChoices(outdated, settings).map { it.id })
        assertTrue("codex" in sessionAgentChoices(outdated, settings.copy(sessionAgent = "codex")).map { it.id })
        assertTrue("codex" in planAgentChoices(outdated, settings.copy(planAgent = "codex")).map { it.id })
        assertEquals(listOf("codex", "gemini"), AgentsPage.of(outdated, settings).more.map { it.id }.filter { it == "codex" || it == "gemini" })
    }

    @Test
    fun `a command line is split by spaces, quotes keep an argument whole, nothing is expanded`() {
        assertEquals(SplitCommand("qwen", listOf("--acp")), splitCommand("qwen --acp"))
        assertEquals(SplitCommand("my-agent", listOf("--profile", "work dev")), splitCommand("my-agent --profile \"work dev\""))
        assertEquals(SplitCommand("a", listOf("it's", "\$HOME", "~/x", "*")), splitCommand("  a 'it'\"'\"'s' \$HOME ~/x *  "))
        assertEquals(SplitCommand("a", listOf("")), splitCommand("a ''"))
        assertNull(splitCommand("   "))
        assertEquals(AgentsAddParams("Qwen Code", "qwen", listOf("--acp")), addAgentParams(" Qwen Code ", "qwen --acp"))
        assertEquals(AgentsAddParams("Mine", "/opt/mine"), addAgentParams("Mine", "/opt/mine"))
        assertNull(addAgentParams("", "qwen"))
        assertNull(addAgentParams("Qwen", " "))
    }

    @Test
    fun `each change is one agents_update_settings, the agent's own model by reset`() {
        fun one(update: AgentConfigUpdate) = AgentsUpdateSettingsParams(agents = listOf(update))
        assertEquals(one(AgentConfigUpdate("codex", permissionMode = PermissionMode.Plan)), AgentChange.Mode(PermissionMode.Plan).params("codex"))
        assertEquals(one(AgentConfigUpdate("codex", model = "gpt-5")), AgentChange.Model("gpt-5").params("codex"))
        assertEquals(one(AgentConfigUpdate("codex", reset = listOf(AgentSettingsField.Model))), AgentChange.Model(null).params("codex"))
        assertEquals(one(AgentConfigUpdate("codex", effort = "high")), AgentChange.Effort("high").params("codex"))
        assertEquals(one(AgentConfigUpdate("codex", reset = listOf(AgentSettingsField.Effort))), AgentChange.Effort(null).params("codex"))
        assertEquals(one(AgentConfigUpdate("codex", newSession = false)), AgentChange.NewSession(false).params("codex"))
        assertEquals(one(AgentConfigUpdate("codex", plans = false)), AgentChange.Plans(false).params("codex"))
        assertEquals(AgentsUpdateSettingsParams(sessionAgent = "codex"), CommonChange.SessionAgent("codex").params())
        assertEquals(AgentsUpdateSettingsParams(planAgent = "codex"), CommonChange.PlanAgent("codex").params())
        assertEquals(AgentsUpdateSettingsParams(restoreSessions = false), CommonChange.RestoreSessions(false).params())
        assertEquals(AgentsUpdateSettingsParams(startOnUse = false), CommonChange.StartOnUse(false).params())
        assertEquals(AgentsUpdateSettingsParams(coAuthorship = false), CommonChange.CoAuthorship(false).params())
    }

    // --- «Nueva sesión» ----------------------------------------------------------------------------------

    @Test
    fun `with one agent enabled, «Nueva sesión» has no picker and leaves it to the engine`() {
        // Configuration A: only Claude Code enabled (the others hidden or not installed).
        val onlyClaude = settings.copy(agents = settings.agents.map { if (it.id == "claude_code") it else it.copy(newSession = false) })
        val options = AgentOptions.of(catalog, onlyClaude, StartingAgent.Agent("claude_code"))
        assertFalse(options.picker)
        assertEquals(listOf("claude_code"), options.agents.map { it.id })
        assertEquals("claude_code", options.kept("codex")?.id)
        assertEquals(AgentPick.Ready(null), AgentPick.of(options, "codex"))
    }

    @Test
    fun `with two or more, the picker shows the agent the engine starts on and leaves the hidden and not installed ones out`() {
        // Configuration B: default «Fake ACP», Codex hidden.
        val b = settings.copy(sessionAgent = "fake-acp", agents = settings.agents.map { if (it.id == "codex") it.copy(newSession = false) else it })
        val options = AgentOptions.of(catalog, b, StartingAgent.Agent("fake-acp"))
        assertTrue(options.picker)
        // Gemini CLI is not installed: only Settings › Agentes lists it.
        assertEquals(listOf("claude_code", "opencode", "fake-acp", "user-grok"), options.agents.map { it.id })
        assertEquals("fake-acp", options.kept(null)?.id)
        assertEquals(AgentPick.Ready(null), AgentPick.of(options, null))
        assertEquals("the user's choice wins", AgentPick.Ready("opencode"), AgentPick.of(options, "opencode"))
    }

    @Test
    fun `the only enabled agent signed out blocks creating, with no picker`() {
        val onlyGrok = settings.copy(sessionAgent = "user-grok", agents = settings.agents.map { if (it.id == "user-grok") it else it.copy(newSession = false) })
        val options = AgentOptions.of(catalog, onlyGrok, StartingAgent.Agent("user-grok"))
        assertFalse(options.picker)
        assertEquals("user-grok", options.kept(null)?.id)
        assertEquals(AgentPick.Blocked, AgentPick.of(options, null))
    }

    @Test
    fun `a user agent's command shows as typed, and splitting it gives the same command back`() {
        assertEquals("qwen --acp", commandLine("qwen", listOf("--acp")))
        val line = commandLine("my-agent", listOf("--profile", "work dev", "say \"hi\""))
        assertEquals("my-agent --profile \"work dev\" 'say \"hi\"'", line)
        assertEquals(SplitCommand("my-agent", listOf("--profile", "work dev", "say \"hi\"")), splitCommand(line))
    }
}
