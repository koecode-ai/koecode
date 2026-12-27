// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.chat.page
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.feature.sessions.session
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.PaneTestTags
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.testtags.TasksTestTags
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isSelected
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.Assert.assertFalse
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The two panes of a wide window, on the phone emulator made a tablet with `wm size` and `wm density` (1280 ×
 * 800 dp) while the app runs, as rotating or unfolding does: the open session and its draft stay, the list comes
 * on the left with the session marked, another session replaces it on the right, a place opens on the right and
 * Back returns to the session; narrow again, one screen with the same session.
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class TabletPanesUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val graph = context.appGraph

    /** The emulator's own screen back, whatever the test did. */
    @After
    fun narrowAgain() {
        shell("wm size reset")
        shell("wm density reset")
    }

    @Test
    fun aWideWindowShowsTheListBesideTheSessionAndKeepsItWhenTheWidthChanges() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        val api = FakeHosts.ref(graph, app.hosts.first.id, "api")

        // Narrow: the chat alone, with a draft.
        ui.openSession(koecode)
        val koecodeInput = compose.onNode(hasAnyAncestor(hasTestTag(ChatTestTags.page(koecode))) and hasTestTag(ChatTestTags.INPUT))
        koecodeInput.performTextInput("borrador")
        assertFalse("one pane on a phone", ui.exists(PaneTestTags.LIST))

        // Wide: the list on the left with koecode marked, the same chat on the right with its draft.
        shell("wm size 2560x1600")
        shell("wm density 320")
        ui.waitForTag(PaneTestTags.LIST)
        ui.waitFor(inList(SessionsTestTags.session(koecode)) and isSelected())
        ui.waitFor(inDetail(ChatTestTags.page(koecode)))
        koecodeInput.assert(hasText("borrador"))

        // Another session from the list: on the right, the list still there with it marked.
        compose.onNode(inList(SessionsTestTags.session(api))).performClick()
        ui.settleOnChat(api)
        ui.waitFor(inDetail(ChatTestTags.page(api)))
        ui.waitFor(inList(SessionsTestTags.session(api)) and isSelected())
        ui.waitForTag(PaneTestTags.LIST)

        // A place of the session opens on the right; Back returns to the session.
        ui.openPlace(ProjectPlace.Tasks)
        ui.waitFor(inDetail(TasksTestTags.BOARD))
        ui.waitFor(inList(SessionsTestTags.session(api)) and isSelected())
        app.back()
        ui.waitFor(inDetail(ChatTestTags.page(api)))

        // Narrow again: one screen, the same session.
        shell("wm size reset")
        shell("wm density reset")
        ui.waitUntilGone(hasTestTag(PaneTestTags.LIST))
        ui.waitForTag(ChatTestTags.page(api))
    }

    private fun inList(tag: String): SemanticsMatcher = hasTestTag(tag) and hasAnyAncestor(hasTestTag(PaneTestTags.LIST))

    private fun inDetail(tag: String): SemanticsMatcher = hasTestTag(tag) and hasAnyAncestor(hasTestTag(PaneTestTags.DETAIL))

    private companion object {
        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
