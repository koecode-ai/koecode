// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.chat.page
import ai.koecode.android.feature.chat.place
import ai.koecode.android.feature.chat.terminal
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.feature.sessions.session
import ai.koecode.android.settings.SessionListFilter
import ai.koecode.state.SessionRef
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.SessionsTestTags
import android.os.SystemClock
import android.view.InputDevice
import android.view.MotionEvent
import android.view.ViewConfiguration
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.isSelected
import androidx.compose.ui.test.junit4.ComposeTestRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.test.platform.app.InstrumentationRegistry

/** The UI tests' wait for each step against the fake hosts (their state arrives after the screen). */
const val UI_TIMEOUT_MS = 20_000L

/** How long a session opened on a tablet takes at most to turn into its agent's terminal. */
private const val TERMINAL_OPENS_MS = 4_000L

/** A drag's moves, and the time between them. */
private const val DRAG_STEPS = 20
private const val DRAG_STEP_MS = 30L

/**
 * The waits of the UI tests on the session list and the chat, each test with its own [timeoutMs]. The
 * list's rows load lazily (and the host's state arrives after the screen), so every step waits for its
 * node instead of expecting it there.
 */
class UiWaits(private val compose: ComposeTestRule, private val timeoutMs: Long = UI_TIMEOUT_MS) {
    private val graph = InstrumentationRegistry.getInstrumentation().targetContext.appGraph

    /** Waits until a node matches [matcher] (unmerged: rows and cards merge their texts). */
    fun waitFor(matcher: SemanticsMatcher, timeoutMs: Long = this.timeoutMs) {
        compose.waitUntil(timeoutMs) { compose.onAllNodes(matcher, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty() }
    }

    fun waitForTag(tag: String) = waitFor(hasTestTag(tag))

    /** Waits for the node tagged [tag], then clicks it. */
    fun tap(tag: String) {
        waitForTag(tag)
        compose.onNode(hasTestTag(tag)).performClick()
    }

    /**
     * Drags the node tagged [from] onto the one tagged [to] as a finger does, through the system's input (a long
     * press, then the move): a drag of the platform, which events sent to the view do not start. [holding] runs
     * with the finger over [to], before it lifts.
     */
    fun drag(from: String, to: String, holding: () -> Unit = {}) {
        val start = center(from)
        val end = center(to)
        val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
        val downAt = SystemClock.uptimeMillis()
        fun send(action: Int, at: Offset) {
            val event = MotionEvent.obtain(downAt, SystemClock.uptimeMillis(), action, at.x, at.y, 0)
            event.source = InputDevice.SOURCE_TOUCHSCREEN
            automation.injectInputEvent(event, true)
            event.recycle()
        }
        send(MotionEvent.ACTION_DOWN, start)
        // The long press is timed by the test's clock, which a sleep does not move.
        compose.mainClock.advanceTimeBy(ViewConfiguration.getLongPressTimeout() * 2L)
        Thread.sleep(DRAG_STEP_MS)
        for (step in 1..DRAG_STEPS) {
            send(MotionEvent.ACTION_MOVE, start + (end - start) * (step / DRAG_STEPS.toFloat()))
            Thread.sleep(DRAG_STEP_MS)
        }
        Thread.sleep(DRAG_STEP_MS * 5)
        holding()
        send(MotionEvent.ACTION_UP, end)
        compose.waitForIdle()
    }

    /** The centre of the node tagged [tag], on the screen. */
    private fun center(tag: String): Offset {
        waitForTag(tag)
        val node = compose.onNode(hasTestTag(tag)).fetchSemanticsNode()
        return node.positionOnScreen + Offset(node.size.width / 2f, node.size.height / 2f)
    }

    /** Waits until no node matches [matcher]. */
    fun waitUntilGone(matcher: SemanticsMatcher) {
        compose.waitUntil(timeoutMs) { compose.onAllNodes(matcher, useUnmergedTree = true).fetchSemanticsNodes().isEmpty() }
    }

    /** Waits for the list, then scrolls it to the item tagged [tag] (it must be there). */
    fun scrollTo(tag: String) {
        waitForTag(SessionsTestTags.LIST)
        compose.waitUntil(timeoutMs) {
            runCatching { compose.onNode(hasTestTag(SessionsTestTags.LIST)).performScrollToNode(hasTestTag(tag)) }.isSuccess
        }
        compose.onNode(hasTestTag(tag)).assertIsDisplayed()
    }

    /** The node tagged [tag] is selected (a chip chosen). */
    fun chosen(tag: String): Boolean =
        compose.onAllNodes(hasTestTag(tag) and isSelected()).fetchSemanticsNodes().isNotEmpty()

    /** The node tagged [tag] is on screen now. */
    fun exists(tag: String): Boolean = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().isNotEmpty()

    /**
     * The list's first level, of [engineId] (its chip of the engine strip, with more than one engine) in [filter]'s
     * view, as a person gets there: out of the project open, then the engine, then the view.
     */
    fun showList(engineId: String, filter: SessionListFilter = SessionListFilter.Projects) {
        waitForTag(SessionsTestTags.LIST)
        if (exists(SessionsTestTags.PROJECT_BACK)) tap(SessionsTestTags.PROJECT_BACK)
        // With more than one engine listed, its chip of the strip (once: tapping it again shows them all).
        if (exists(SessionsTestTags.ENGINE_STRIP) && !chosen(SessionsTestTags.engineChip(engineId))) {
            tap(SessionsTestTags.engineChip(engineId))
        }
        tap(SessionsTestTags.filter(filter.name.lowercase()))
    }

    /** [ref]'s engine, its project open (the Projects view, for a session outside any). */
    fun showProjectOf(ref: SessionRef) {
        showList(ref.engineId)
        val state = graph.client.state.value
        val projectId = state.session(ref)?.projectId?.takeIf { it in state.engine(ref.engineId)?.state?.projects.orEmpty() }
        if (projectId != null) {
            scrollTo(SessionsTestTags.project(projectId))
            compose.onNode(hasTestTag(SessionsTestTags.project(projectId))).performClick()
        }
    }

    /** Opens [ref]'s chat from its project, as on the iPhone (the project's sessions are its pages). */
    fun openSession(ref: SessionRef) {
        showProjectOf(ref)
        open(SessionsTestTags.session(ref))
    }

    /**
     * The chat of [ref], just opened on a tablet's screen: the first time there, the engine opens its agent's terminal
     * instead ([ai.koecode.android.feature.chat.SessionView]), which the «⋯» menu puts back to the chat, for good.
     */
    fun settleOnChat(ref: SessionRef) {
        val terminal = hasTestTag(ChatTestTags.terminal(ref))
        if (runCatching { waitFor(terminal, TERMINAL_OPENS_MS) }.isSuccess) {
            toggleTerminal()
            waitUntilGone(terminal)
        }
        waitForTag(ChatTestTags.page(ref))
    }

    /** Opens [ref]'s chat from «Lo que te espera» (what waits is its pages), by the engine's item for the session. */
    fun openFromInbox(ref: SessionRef) {
        showList(ref.engineId, SessionListFilter.Inbox)
        open(waitingTag(ref))
    }

    /** The tag of [ref]'s item in «Lo que te espera», once the engine lists one for the session. */
    fun waitingTag(ref: SessionRef): String {
        var alertId: String? = null
        compose.waitUntil(timeoutMs) {
            alertId = graph.client.state.value.engine(ref.engineId)?.state?.alerts?.waiting.orEmpty()
                .firstOrNull { it.sessionId == ref.sessionId }?.id
            alertId != null
        }
        return SessionsTestTags.waiting(ref.engineId, alertId!!)
    }

    /** Opens the chat of the row tagged [tag]. */
    fun open(tag: String) {
        scrollTo(tag)
        compose.onNode(hasTestTag(tag)).performClick()
        waitForTag(ChatTestTags.PAGER)
    }

    /** Opens [place] from the chat's «⋯» menu. */
    fun openPlace(place: ProjectPlace) {
        tap(ChatTestTags.MORE)
        tap(ChatTestTags.place(place))
    }

    /** The chat's «⋯» menu entry between the chat and the agent's terminal. */
    fun toggleTerminal() {
        tap(ChatTestTags.MORE)
        tap(ChatTestTags.TERMINAL_TOGGLE)
    }
}
