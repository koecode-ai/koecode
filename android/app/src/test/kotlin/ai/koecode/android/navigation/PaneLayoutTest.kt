// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.navigation

import ai.koecode.state.SessionRef
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PaneLayoutTest {

    private val a = SessionRef("e", "a")
    private val b = SessionRef("e", "b")

    @Test
    fun twoPanesFrom840Dp() {
        assertEquals(PaneLayout.Single, PaneLayout.of(411))
        assertEquals(PaneLayout.Single, PaneLayout.of(839))
        assertEquals(PaneLayout.Two, PaneLayout.of(840))
        assertEquals(PaneLayout.Two, PaneLayout.of(1280))
    }

    @Test
    fun theListShowsBesideTheSessionAndItsPlaces() {
        listOf(
            SessionsRoute::class, ChatRoute::class, TasksRoute::class, GitRoute::class, FilesRoute::class,
            KnowledgeRoute::class, KnowledgeEntryRoute::class, KnowledgeEditorRoute::class, ProcessesRoute::class,
            ProcessRoute::class, WebViewRoute::class, PlanRoute::class, KoeLogRoute::class,
        ).forEach { route ->
            assertTrue("$route beside the list", PaneLayout.showsList(PaneLayout.Two, route))
            assertFalse("$route alone on a narrow window", PaneLayout.showsList(PaneLayout.Single, route))
        }
    }

    @Test
    fun formScreensHaveNoListBesideThem() {
        listOf(
            WelcomeRoute::class, PairingRoute::class, SettingsRoute::class, GuideRoute::class, GuidePageRoute::class,
            WhatsNewRoute::class, VoiceSettingsRoute::class, EngineDetailRoute::class,
            OnboardingAlertsRoute::class, OnboardingDoneRoute::class, GeneralRoute::class,
        ).forEach { route -> assertFalse("$route has no list beside it", PaneLayout.showsList(PaneLayout.Two, route)) }
        // Before the first screen there is nothing on top.
        assertFalse(PaneLayout.showsList(PaneLayout.Two, null))
    }

    private val chat = ChatRoute("e", "a")

    private fun sideBar(vararg above: Any, layout: PaneLayout = PaneLayout.Two) = PaneLayout.showsSettings(layout, listOf(SessionsRoute, chat, *above))

    @Test
    fun settingsScreensGoBesideItsSections() {
        val screens = SettingsSection.entries.map { it.route } + listOf(
            EngineDetailRoute("e"), AgentsSettingsRoute("e"), McpSettingsRoute, LicensesRoute, LicenseTextRoute("go"),
        )
        for (screen in screens) {
            assertTrue("$screen over a session", sideBar(screen))
            assertFalse("$screen on a narrow window", sideBar(screen, layout = PaneLayout.Single))
        }
        // Opened from a screen of Settings, they are Settings' too.
        for (screen in listOf(GuidePageRoute("voice"), WhatsNewRoute(), VoiceTestRoute(), AccountRoute())) {
            assertTrue("$screen from Settings", sideBar(SettingsRoute, screen))
            assertFalse("$screen from Settings, on a narrow window", sideBar(SettingsRoute, screen, layout = PaneLayout.Single))
        }
    }

    @Test
    fun screensThatAreNotSettingsHaveNoSideBar() {
        assertFalse("a session", sideBar())
        assertFalse("nothing yet", PaneLayout.showsSettings(PaneLayout.Two, emptyList()))
        // The guide and the news from a session, the home or an update, and pairing, wherever it was opened from.
        assertFalse(sideBar(GuideRoute()))
        assertFalse(sideBar(GuideRoute(), GuidePageRoute("voice")))
        assertFalse(sideBar(GuidePageRoute("plans")))
        assertFalse(sideBar(WhatsNewRoute("1.2.0")))
        assertFalse(sideBar(SettingsRoute, WhatsNewRoute("1.2.0")))
        assertFalse(sideBar(PairingRoute()))
        assertFalse(sideBar(SettingsRoute, PairingRoute()))
        assertFalse("Account on the way of pairing", sideBar(PairingRoute(), AccountRoute()))
        // The first run.
        for (screen in listOf(WelcomeRoute, PairingRoute(), VoiceTestRoute(onboarding = true), OnboardingAlertsRoute, OnboardingDoneRoute)) {
            assertFalse("$screen", PaneLayout.showsSettings(PaneLayout.Two, listOf(screen)))
        }
        // A session opened over Settings on a phone, then unfolded: the session, beside the list.
        assertFalse(sideBar(SettingsRoute, ChatRoute("e", "b")))
    }

    @Test
    fun aPageMarksItsSection() {
        fun marked(vararg above: Any) = SettingsStack(listOf(SessionsRoute, chat, *above), PaneLayout.Two).section
        assertNull(marked())
        SettingsSection.entries.forEach { assertEquals(it, marked(it.route)) }
        assertEquals(SettingsSection.Connection, marked(EngineDetailRoute("e")))
        assertEquals(SettingsSection.Agents, marked(AgentsSettingsRoute("e")))
        assertEquals(SettingsSection.Mcp, marked(McpSettingsRoute))
        assertEquals(SettingsSection.About, marked(AboutRoute, LicensesRoute, LicenseTextRoute("go")))
        assertEquals(SettingsSection.Conversation, marked(VoiceSettingsRoute, VoiceTestRoute()))
        assertEquals(SettingsSection.About, marked(AboutRoute, GuideRoute(settings = true), GuidePageRoute("voice")))
        assertEquals(SettingsSection.About, marked(AboutRoute, WhatsNewRoute(settings = true)))
        // The account an engine asks for is Account's page, over the engine's.
        assertEquals(SettingsSection.Account, marked(SettingsRoute, EngineDetailRoute("e"), AccountRoute()))
    }

    @Test
    fun theMarkedSessionIsTheOneOnScreenElseTheLastChat() {
        // The pager moved to b: b is marked.
        assertEquals(b, PaneLayout.marked(listOf(a), onScreen = b))
        // A place of a on top (no chat on screen): a stays marked.
        assertEquals(a, PaneLayout.marked(listOf(b, a), onScreen = null))
        // The list alone: none.
        assertNull(PaneLayout.marked(emptyList(), onScreen = null))
    }

    @Test
    fun tappingTheMarkedSessionGoesBackToItsChat() {
        assertEquals(PaneOpen.BackToChat, PaneOpen.of(a, marked = a, chatInStack = true))
        assertEquals(PaneOpen.Replace, PaneOpen.of(b, marked = a, chatInStack = true))
        assertEquals(PaneOpen.Replace, PaneOpen.of(a, marked = null, chatInStack = false))
        // Marked by the screen while no chat route is in the stack (cannot go back to it): opened anew.
        assertEquals(PaneOpen.Replace, PaneOpen.of(a, marked = a, chatInStack = false))
    }
}
