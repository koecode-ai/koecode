// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.testtags.AgentsTestTags
import ai.koecode.testtags.KoeSettingsTestTags
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsNotDisplayed
import ai.koecode.testtags.SettingsTestTags
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.AfterClass
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * Multiple rows can open on the selected engine. A removed agent disappears even while expanded.
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class SettingsAgentsUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext

    @Before
    fun openAgents() {
        FakeHosts.serveAgents(context.appGraph, pair!!, app.hosts)
        runBlocking { context.appGraph.settings.setSettingsEngine(app.hosts.first.id) }
        ui.waitFor(hasContentDescription(context.getString(R.string.settings)))
        compose.onNode(hasContentDescription(context.getString(R.string.settings)), useUnmergedTree = true).performClick()
        ui.waitForTag(SettingsTestTags.AGENTS)
        compose.onNodeWithTag(SettingsTestTags.AGENTS).performScrollTo().performClick()
        ui.waitForTag(AgentsTestTags.agent("codex"))
    }

    @Test
    fun scrollingToKoeMovesTheEnginePickerWithTheList() {
        compose.onNodeWithTag(AgentsTestTags.agent("codex")).performClick()
        ui.waitForTag(KoeSettingsTestTags.AGENT)
        compose.onNodeWithTag(KoeSettingsTestTags.AGENT).performScrollTo()
        compose.onNodeWithTag(AgentsTestTags.ENGINE).assertIsNotDisplayed()
    }

    /** Under its name, folded with what its sessions start with and alone when open; nothing for an agent without one. */
    @Test
    fun theInstalledVersionShowsUnderTheName() {
        val summary = context.getString(R.string.agents_default_summary)
        fun row(id: String, text: String) =
            compose.onNodeWithTag(AgentsTestTags.agent(id), useUnmergedTree = true).assert(hasAnyDescendant(hasText(text, substring = true)))
        row("codex", "0.176.0\u00a0· $summary")
        row("opencode", summary)
        compose.onAllNodes(hasText("null", substring = true)).assertCountEquals(0)
        compose.onNodeWithTag(AgentsTestTags.agent("codex")).performClick()
        ui.waitForTag(AgentsTestTags.MODE)
        compose.onNodeWithTag(AgentsTestTags.agent("codex"), useUnmergedTree = true).assert(hasAnyDescendant(hasText("0.176.0")))
    }

    @Test
    fun severalAgentsCanStayOpenOnTheSelectedEngine() {
        ui.tap(AgentsTestTags.ENGINE)
        compose.onNode(hasText(FakeHosts.DEMO_2_HOST)).performClick()
        ui.waitFor(hasText(context.getString(R.string.agents_in_engine, FakeHosts.DEMO_2_HOST)))
        ui.waitForTag(AgentsTestTags.agent("codex"))
        compose.onNodeWithTag(AgentsTestTags.agent("codex")).performScrollTo().performClick()
        compose.onNodeWithTag(AgentsTestTags.agent(USER_AGENT)).performScrollTo().performClick()
        ui.waitForTag(AgentsTestTags.REMOVE)
        ui.waitForTag(AgentsTestTags.MODE)
        ui.waitForTag(AgentsTestTags.RECHECK)
        // And from the list, back is Settings.
        app.back()
        ui.waitForTag(SettingsTestTags.AGENTS)
    }

    @Test
    fun anAgentRemovedByAnotherClientDisappearsFromTheList() {
        compose.onNodeWithTag(AgentsTestTags.agent(USER_AGENT)).performScrollTo().performClick()
        ui.waitForTag(AgentsTestTags.REMOVE)
        pair!!.first.control.removeAgent(USER_AGENT)
        ui.waitForTag(AgentsTestTags.RECHECK)
        ui.waitUntilGone(hasTestTag(AgentsTestTags.agent(USER_AGENT)))
    }

    private companion object {
        const val USER_AGENT = "user-grok"

        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()

        @JvmStatic
        @AfterClass
        fun unpairAll() {
            // The other tests (the smoke test's empty list) start with no host.
            FakeHosts.unpairAll(InstrumentationRegistry.getInstrumentation().targetContext.appGraph)
        }
    }
}
