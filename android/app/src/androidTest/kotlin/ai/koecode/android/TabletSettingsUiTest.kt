// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.chat.page
import ai.koecode.android.feature.sessions.session
import ai.koecode.android.navigation.AppLink
import ai.koecode.android.navigation.SettingsSection
import ai.koecode.android.navigation.intent
import ai.koecode.state.SessionRef
import ai.koecode.testtags.AgentsTestTags
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.EngineDetailTestTags
import ai.koecode.testtags.LicensesTestTags
import ai.koecode.testtags.PaneTestTags
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.testtags.SettingsTestTags
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isSelected
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.AfterClass
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * Settings on a wide window, on the phone emulator made a tablet (as TabletPanesUiTest does): its sections on the left
 * with the one on screen marked and the page on the right with the only arrow; a section replaces another, a page goes
 * on its section, and one back, the arrow or the system's, returns to the session with its draft; a link leaves
 * Settings; and a change of width keeps the page and the session, with every screen back to it once.
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class TabletSettingsUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val graph = context.appGraph

    @Before
    fun wideWithASession() {
        graph.lastSettingsSection.value = SettingsSection.Connection
        FakeHosts.serveAgents(graph, pair!!, app.hosts)
        wide()
        ui.waitForTag(PaneTestTags.LIST)
    }

    /** The emulator's own screen back, whatever the test did. */
    @After
    fun narrowAgain() = narrow()

    @Test
    fun aSectionReplacesAnotherAndOneBackReturnsToTheSessionWithItsDraft() {
        val koecode = openWithDraft()
        for (back in listOf(app::back, ::arrow)) {
            openSettings()
            section(SettingsTestTags.NOTIFICATIONS)
            section(SettingsTestTags.AGENTS)
            detail(AgentsTestTags.agent("codex"))
            tapInDetail(AgentsTestTags.agent("codex"))
            detail(AgentsTestTags.MODE)
            shows(SettingsTestTags.AGENTS)
            section(SettingsTestTags.GENERAL)

            back()
            sessionWithDraft(koecode)
        }
        // Settings opens again on the last section seen.
        openSettings(on = SettingsTestTags.GENERAL)
    }

    @Test
    fun aPageGoesOnItsSectionAndBackGoesThroughBoth() {
        val koecode = openWithDraft()
        // The first time, on Connection; an engine's page marks it too.
        openSettings(on = SettingsTestTags.CONNECTION)
        tapEngine()
        detail(EngineDetailTestTags.OVERVIEW)
        shows(SettingsTestTags.CONNECTION)
        app.back()
        detail(SettingsTestTags.ADD_HOST)
        shows(SettingsTestTags.CONNECTION)
        arrow()
        sessionWithDraft(koecode)

        // Expanding a row adds no navigation step.
        openSettings()
        section(SettingsTestTags.AGENTS)
        tapInDetail(AgentsTestTags.agent("codex"))
        detail(AgentsTestTags.MODE)
        shows(SettingsTestTags.AGENTS)
        detail(AgentsTestTags.RECHECK)
        app.back()
        sessionWithDraft(koecode)

        // A license's, on About.
        openSettings(on = SettingsTestTags.AGENTS)
        section(SettingsTestTags.ABOUT)
        tapInDetail(SettingsTestTags.LICENSES)
        tapInDetail(LicensesTestTags.KOECODE_LICENSE)
        detail(LicensesTestTags.TEXT)
        shows(SettingsTestTags.ABOUT)
        app.back()
        detail(LicensesTestTags.LIST)
        app.back()
        detail(SettingsTestTags.LICENSES)
        app.back()
        sessionWithDraft(koecode)
    }

    @Test
    fun aLinkFromOutsideSettingsGoesBackToWhereItWas() {
        val second = app.hosts.second.id
        pair!!.second.control.down()
        try {
            ui.tap(SessionsTestTags.engineChip(second))
            ui.tap(SessionsTestTags.engine(second))
            ui.waitForTag(SessionsTestTags.ENGINE_DETAILS)
            ui.tap(SessionsTestTags.ENGINE_DETAILS)
            detail(EngineDetailTestTags.OVERVIEW)
            shows(SettingsTestTags.CONNECTION)
            arrow()
            // The list with no session chosen, not Connection, which was never seen.
            ui.waitForTag(PaneTestTags.LIST)
            detail(PaneTestTags.EMPTY)
        } finally {
            pair.second.control.up()
        }
    }

    @Test
    fun aLinkToASessionLeavesSettings() {
        val koecode = openWithDraft()
        val api = FakeHosts.ref(graph, app.hosts.first.id, "api")
        openSettings()
        section(SettingsTestTags.AGENTS)
        tapInDetail(AgentsTestTags.agent("codex"))
        detail(AgentsTestTags.MODE)

        follow(AppLink.Session(api.engineId, api.sessionId))
        ui.settleOnChat(api)
        detail(ChatTestTags.page(api))
        ui.waitForTag(PaneTestTags.LIST)
        assertFalse("no side bar of Settings", ui.exists(PaneTestTags.SETTINGS))
        app.back()
        detail(PaneTestTags.EMPTY)

        // To the session that was under Settings: that one, with its draft.
        openWithDraft(write = false)
        openSettings(on = SettingsTestTags.AGENTS)
        follow(AppLink.Session(koecode.engineId, koecode.sessionId))
        ui.waitFor(inDetail(ChatTestTags.page(koecode)))
        assertFalse("no side bar of Settings", ui.exists(PaneTestTags.SETTINGS))
        app.back()
        detail(PaneTestTags.EMPTY)
    }

    @Test
    fun aChangeOfWidthKeepsThePageAndTheWayBack() {
        val koecode = openWithDraft()

        // Wide to narrow on an engine's page: the same page, the engine list, the session.
        openSettings()
        tapEngine()
        detail(EngineDetailTestTags.OVERVIEW)
        narrow()
        ui.waitUntilGone(hasTestTag(PaneTestTags.SETTINGS))
        detail(EngineDetailTestTags.OVERVIEW)
        app.back()
        detail(SettingsTestTags.ADD_HOST)
        assertFalse("the engine list is a single page", ui.exists(EngineDetailTestTags.OVERVIEW))
        app.back()
        detail(ChatTestTags.page(koecode))
        ui.waitUntilGone(hasTestTag(SettingsTestTags.ADD_HOST))
        draft(koecode)

        // The expanded row stays in Agents as the window widens.
        wide()
        ui.waitForTag(PaneTestTags.LIST)
        app.back()
        narrow()
        ui.waitUntilGone(hasTestTag(PaneTestTags.LIST))
        ui.openSession(koecode)
        follow(AppLink.Sessions)
        gear()
        compose.onNode(hasTestTag(SettingsTestTags.AGENTS)).performScrollTo().performClick()
        tapInDetail(AgentsTestTags.agent("codex"))
        detail(AgentsTestTags.MODE)
        wide()
        ui.waitForTag(PaneTestTags.SETTINGS)
        detail(AgentsTestTags.MODE)
        shows(SettingsTestTags.AGENTS)
        detail(AgentsTestTags.RECHECK)
        app.back()
        detail(SettingsTestTags.ADD_HOST)
        shows(SettingsTestTags.CONNECTION)
        app.back()
        detail(PaneTestTags.EMPTY)
        ui.waitForTag(PaneTestTags.LIST)
    }

    /** koecode's chat on the right, with a draft in its bar ([write]). */
    private fun openWithDraft(write: Boolean = true): SessionRef {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        if (write) {
            ui.settleOnChat(koecode)
            compose.onNode(hasAnyAncestor(hasTestTag(ChatTestTags.page(koecode))) and hasTestTag(ChatTestTags.INPUT)).performTextInput(DRAFT)
        }
        return koecode
    }

    /** [link] opened with the app on screen, as a notification's tap or another app does. */
    private fun follow(link: AppLink) {
        app.activity!!.onActivity {
            // The activity keeps the link as its intent, and ActivityScenario knows it by the one it was launched with.
            val launched = it.intent
            InstrumentationRegistry.getInstrumentation().callActivityOnNewIntent(it, link.intent(it))
            it.intent = launched
        }
    }

    private fun draft(session: SessionRef) {
        compose.onNode(hasAnyAncestor(hasTestTag(ChatTestTags.page(session))) and hasTestTag(ChatTestTags.INPUT)).assert(hasText(DRAFT))
    }

    /** [session] beside the list, as it was left. */
    private fun sessionWithDraft(session: SessionRef) {
        detail(ChatTestTags.page(session))
        ui.waitForTag(PaneTestTags.LIST)
        assertFalse("no side bar of Settings", ui.exists(PaneTestTags.SETTINGS))
        draft(session)
    }

    /** The gear of the list's top bar, out of the project open. */
    private fun gear() {
        ui.waitForTag(SessionsTestTags.LIST)
        if (ui.exists(SessionsTestTags.PROJECT_BACK)) ui.tap(SessionsTestTags.PROJECT_BACK)
        val gear = hasContentDescription(context.getString(R.string.settings))
        ui.waitFor(gear)
        compose.onNode(gear, useUnmergedTree = true).performClick()
    }

    /** Opens Settings from the list's gear: its side bar, on the section of the row [on] when given. */
    private fun openSettings(on: String? = null) {
        gear()
        ui.waitForTag(PaneTestTags.SETTINGS)
        on?.let(::shows)
        oneArrow()
    }

    /** Chooses the section of the row tagged [tag] in the side bar. */
    private fun section(tag: String) {
        compose.onNode(hasTestTag(tag) and hasAnyAncestor(hasTestTag(PaneTestTags.SETTINGS))).performScrollTo().performClick()
        shows(tag)
    }

    /** The side bar has the row tagged [tag], and only it, marked, and the screen one arrow. */
    private fun shows(tag: String) {
        val marked = isSelected() and hasAnyAncestor(hasTestTag(PaneTestTags.SETTINGS))
        ui.waitFor(hasTestTag(tag) and marked)
        assertEquals("one section marked", 1, compose.onAllNodes(marked).fetchSemanticsNodes().size)
        oneArrow()
    }

    /** One arrow, once the page before is gone. */
    private fun oneArrow() {
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(arrow, useUnmergedTree = true).fetchSemanticsNodes().size == 1 }
    }

    private val arrow = hasContentDescription(context.getString(R.string.back))

    /** The page's arrow. */
    private fun arrow() {
        oneArrow()
        compose.onNode(arrow, useUnmergedTree = true).performClick()
    }

    /** The first engine's row, on the right. */
    private fun tapEngine() {
        val row = hasTestTag(SettingsTestTags.HOST) and hasText(FakeHosts.DEMO_HOST)
        compose.waitUntil(UI_TIMEOUT_MS) { compose.onAllNodes(row).fetchSemanticsNodes().size == 1 }
        compose.onNode(row).performClick()
    }

    private fun detail(tag: String) = ui.waitFor(inDetail(tag))

    private fun tapInDetail(tag: String) {
        detail(tag)
        compose.onNode(inDetail(tag)).performScrollTo().performClick()
    }

    private fun inDetail(tag: String): SemanticsMatcher = hasTestTag(tag) and hasAnyAncestor(hasTestTag(PaneTestTags.DETAIL))

    private fun wide() {
        shell("wm size 2560x1600")
        shell("wm density 320")
    }

    private fun narrow() {
        shell("wm size reset")
        shell("wm density reset")
    }

    private companion object {
        const val DRAFT = "borrador"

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
