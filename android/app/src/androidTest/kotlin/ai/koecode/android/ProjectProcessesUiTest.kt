// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.chat.place
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.koewire.ProjectProcess
import ai.koecode.koewire.ProjectProcessState
import ai.koecode.state.EngineState
import ai.koecode.state.SessionRef
import ai.koecode.state.processes.ProcessScopeRef
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.ProcessTestTags
import ai.koecode.testtags.ProcessesTestTags
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.testtags.TerminalTestTags
import android.view.KeyEvent
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The project's processes, their terminal and the processes icon of the project's top bar on the emulator, against the fake
 * KoeWire engine playing «demo» (its processes: testing/fake-engine FakeDomain.demoProcesses, «web» stopped
 * with a URL and «tests» running; its terminals: FakeProcesses, which echo what is typed).
 *
 * The terminal is Termux's TerminalView, outside Compose's semantics: the test reads what it shows from
 * its emulator's transcript and types into it with key events, as a keyboard does ([TerminalOnScreen]).
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class ProjectProcessesUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)
    private val terminal = TerminalOnScreen(app, compose)

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val graph = context.appGraph

    @Test
    fun theProcessesStartShowTheirTerminalTakeKeysStopAndAreCreatedAndRemoved() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        ui.openPlace(ProjectPlace.Processes)

        // The demo's processes, with their state.
        ui.waitForTag(ProcessesTestTags.LIST)
        val web = engineProcess(koecode) { it.name == "web" }
        val tests = engineProcess(koecode) { it.name == "tests" }
        ui.waitFor(hasTestTag(ProcessesTestTags.row(web.id)))
        ui.waitFor(hasText(context.getString(R.string.process_state_stopped)) and hasAnyAncestor(hasTestTag(ProcessesTestTags.row(web.id))))
        ui.waitFor(hasText(context.getString(R.string.process_state_running)) and hasAnyAncestor(hasTestTag(ProcessesTestTags.row(tests.id))))

        // The running one's terminal shows what it wrote (the engine's buffer).
        compose.onNode(hasTestTag(ProcessesTestTags.row(tests.id))).performClick()
        ui.waitForTag(TerminalTestTags.VIEW)
        terminal.waitFor("tests ready")
        app.back()
        ui.waitForTag(ProcessesTestTags.LIST)

        // A new process from «+»; the editor closes once the engine took it.
        compose.onNode(hasTestTag(ProcessesTestTags.ADD)).performClick()
        ui.waitForTag(ProcessesTestTags.EDITOR)
        compose.onNode(hasTestTag(ProcessesTestTags.EDITOR_NAME)).performTextInput(NAME)
        compose.onNode(hasTestTag(ProcessesTestTags.EDITOR_COMMAND)).performTextInput(COMMAND)
        compose.onNode(hasTestTag(ProcessesTestTags.EDITOR_SAVE)).performClick()
        ui.waitUntilGone(hasTestTag(ProcessesTestTags.EDITOR))
        val created = engineProcess(koecode) { it.name == NAME }
        assertEquals(COMMAND, created.command)
        ui.waitFor(hasText(context.getString(R.string.process_state_idle)) and hasAnyAncestor(hasTestTag(ProcessesTestTags.row(created.id))))

        // Never started: its screen has a centred «Arrancar»; started, its terminal shows its first lines.
        compose.onNode(hasTestTag(ProcessesTestTags.row(created.id))).performClick()
        ui.tap(ProcessTestTags.START)
        ui.waitForTag(TerminalTestTags.VIEW)
        terminal.waitFor("$ $COMMAND")
        terminal.waitFor("$NAME ready")
        assertEquals(ProjectProcessState.Running, engineProcess(koecode) { it.id == created.id }.state)

        // Typed keys reach the engine, which echoes them; Ctrl from the key row goes with the next key.
        compose.onNode(hasTestTag(TerminalTestTags.VIEW)).performClick()
        terminal.type("hola android\n")
        terminal.waitFor("hola android")
        compose.onNode(hasTestTag(TerminalTestTags.KEY_CTRL)).performClick()
        compose.waitForIdle()
        instrumentation.sendKeyDownUpSync(KeyEvent.KEYCODE_C)
        terminal.waitFor("^C")

        // «Parar» from its menu: the run ends and the terminal goes back to the list.
        terminal.hideKeyboard()
        compose.onNode(hasTestTag(ProcessesTestTags.menu(created.id))).performClick()
        ui.tap(ProcessesTestTags.MENU_STOP)
        ui.waitForTag(ProcessesTestTags.LIST)
        ui.waitFor(hasText(context.getString(R.string.process_state_stopped)) and hasAnyAncestor(hasTestTag(ProcessesTestTags.row(created.id))))
        assertEquals(ProjectProcessState.Stopped, engineProcess(koecode) { it.id == created.id }.state)

        // «Eliminar» asks first; confirmed, the engine removes it and the list loses it.
        compose.onNode(hasTestTag(ProcessesTestTags.menu(created.id))).performClick()
        ui.tap(ProcessesTestTags.MENU_DELETE)
        ui.waitForTag(ProcessesTestTags.CONFIRM_DELETE)
        compose.onNode(hasText(context.getString(R.string.delete)) and hasAnyAncestor(hasTestTag(ProcessesTestTags.CONFIRM_DELETE))).performClick()
        ui.waitUntilGone(hasTestTag(ProcessesTestTags.row(created.id)))
        assertNull(processes(koecode)?.firstOrNull { it.id == created.id })
        ui.waitFor(hasTestTag(ProcessesTestTags.row(web.id)))
    }

    /**
     * The open project's processes icon follows them without opening their screen: green with the number running
     * («tests»), then red once that one failed (the engine ends it with code 1), and TalkBack says both.
     */
    @Test
    fun theProcessesIconCountsTheRunningOnesAndTurnsRedWhenOneFails() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.showProjectOf(koecode)
        val running = context.resources.getQuantityString(R.plurals.processes_running, 1, 1)
        val failed = context.getString(R.string.processes_some_failed)
        ui.waitFor(processesIcon(running))
        assertTrue("nothing failed yet", !present(processesIcon(failed)))

        val tests = engineProcess(koecode) { it.name == "tests" }
        pair!!.first.control.finishProcess(tests.id, 1)
        ui.waitFor(processesIcon(failed))
        // Nothing runs any more: no number.
        ui.waitUntilGone(processesIcon(running))
        assertEquals(ProjectProcessState.Failed, engineProcess(koecode) { it.id == tests.id }.state)
    }

    /** The processes icon of the open project's top bar, saying [text]. */
    private fun processesIcon(text: String) = hasTestTag(SessionsTestTags.PROJECT_PROCESSES) and hasContentDescription(text, substring = true)

    private fun present(matcher: SemanticsMatcher): Boolean =
        compose.onAllNodes(matcher, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    /** [session]'s project's processes as the app holds them from the engine (its events). */
    private fun processes(session: SessionRef): List<ProjectProcess>? = app.projectItems(session, ::processesOf)

    /** The process of [session]'s project that [matches], waiting for it. */
    private fun engineProcess(session: SessionRef, matches: (ProjectProcess) -> Boolean): ProjectProcess =
        app.projectItem("the process on the engine", session, ::processesOf, matches)

    private fun processesOf(state: EngineState, projectId: String): List<ProjectProcess>? = state.processLists[ProcessScopeRef(projectId)]?.processes

    private companion object {
        /** The process the test creates: `cat`, but the fake engine only echoes what is typed. */
        const val NAME = "eco"
        const val COMMAND = "cat -u"

        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
