// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.chat.page
import ai.koecode.android.feature.chat.terminal
import ai.koecode.koewire.SessionStatus
import ai.koecode.state.SessionRef
import ai.koecode.testing.control.FakeEngineControl
import ai.koecode.testing.control.pollUntil
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.RemoteTerminalTestTags
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.testtags.TerminalTestTags
import android.content.ClipboardManager
import android.util.Base64
import android.view.KeyEvent
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The agent's terminal in the chat, against the fake hosts playing
 * «demo»: the session «koecode»'s agent terminal (testing/fake-engine FakeAgentTerminals, `slot: agent`),
 * which opens with a header and a prompt and echoes what is typed.
 *
 * The top bar's button takes the terminal and its size; when the host's other device takes it (its control's
 * `agent_terminal_drive`), the page goes back to its chat, with no notice, and only the button takes it back.
 *
 * A Codex session («docs», with no terminal of its own) is its chat alone, marked «Chat only».
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class AgentTerminalUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)
    private val terminal = TerminalOnScreen(app, compose)

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val graph = context.appGraph

    /** The session whose agent terminal the test opens (read once the hosts are paired). */
    private val koecode: SessionRef by lazy { FakeHosts.ref(graph, app.hosts.first.id, "koecode") }

    @Test
    fun terminalBufferSurvivesBothEnginesGoingAway() {
        ui.openSession(koecode)
        showTerminal(koecode)
        terminal.waitFor("cwd: ")
        val hosts = checkNotNull(pair)
        try {
            hosts.first.control.down()
            hosts.second.control.down()
            ui.waitForTag("sessionAvatar")
            compose.waitUntil(30_000) { graph.client.state.value.engines.none { it.isConnected } }
            terminal.waitFor("cwd: ")
            ui.waitForTag(ChatTestTags.terminal(koecode))
        } finally {
            FakeHosts.up(hosts)
            graph.connections.wakeUpAll()
        }
        waitForHost("subscribed again") { appSubscribers(it).size == 1 }
        terminal.waitFor("cwd: ")
    }

    @Test
    fun theChatSwitchesToTheAgentsTerminalWhichTypesOpensOnOneDeviceAndLeaves() {
        val host = pair!!.first
        ui.openSession(koecode)

        // The top bar's button turns the page to the terminal: the engine's buffer first.
        showTerminal(koecode)
        terminal.waitFor("cwd: ")
        waitForHost("the app subscribed") { appSubscribers(it).size == 1 }
        // The button took its size.
        waitForHost("the app driving on opening") { it.driverClientId != null && it.driverClientId != FakeEngineControl.OTHER_DEVICE }

        // A line typed reaches the agent, which echoes it.
        compose.onNode(hasTestTag(TerminalTestTags.VIEW)).performClick()
        terminal.type("hola agente\n")
        terminal.waitFor("hola agente")
        waitForHost("the line typed on the host") { "hola agente" in it.typed }

        // Ctrl from the key row goes with the next key: C arrives as ETX.
        compose.onNode(hasTestTag(TerminalTestTags.KEY_CTRL)).performClick()
        compose.waitForIdle()
        instrumentation.sendKeyDownUpSync(KeyEvent.KEYCODE_C)
        terminal.waitFor("^C")
        waitForHost("Ctrl+C as \\u0003 on the host") { it.typed.endsWith("\u0003") }
        terminal.hideKeyboard()

        // Another device takes the terminal: the page goes back to its chat; the top bar's button takes it back.
        host.control.driveAgentTerminal(koecode.sessionId)
        waitForHost("the other device driving") { it.driverClientId == FakeEngineControl.OTHER_DEVICE }
        ui.waitUntilGone(hasTestTag(ChatTestTags.terminal(koecode)))
        ui.waitForTag(ChatTestTags.page(koecode))
        assertTrue(compose.onAllNodes(hasTestTag(RemoteTerminalTestTags.OPEN_ELSEWHERE)).fetchSemanticsNodes().isEmpty())
        showTerminal(koecode)
        waitForHost("the app driving again") { it.driverClientId != null && it.driverClientId != FakeEngineControl.OTHER_DEVICE }
        assertTrue(FakeEngineControl.OTHER_DEVICE in agentTerminal(koecode).subscribers)

        // Back to the chat: the terminal is no longer followed.
        ui.toggleTerminal()
        ui.waitForTag(ChatTestTags.page(koecode))
        ui.waitUntilGone(hasTestTag(ChatTestTags.terminal(koecode)))
        waitForHost("the app unsubscribed after the chat") { appSubscribers(it).isEmpty() }

        // The choice is kept per session: leaving the chat with the terminal on screen unsubscribes it, and
        // the session entered again shows its terminal.
        showTerminal(koecode)
        waitForHost("the app subscribed again") { appSubscribers(it).size == 1 }
        app.back()
        ui.waitForTag(SessionsTestTags.LIST)
        waitForHost("the app unsubscribed after leaving") { appSubscribers(it).isEmpty() }
        ui.openSession(koecode)
        ui.waitForTag(ChatTestTags.terminal(koecode))
        terminal.waitFor("hola agente")
        assertNotEquals(emptyList<String>(), appSubscribers(agentTerminal(koecode)))
    }

    @Test
    fun aStoppedSessionIsReadWithoutStartingAndOpeningItsTerminalStartsIt() {
        // «Close session» from its chat: the agent stops, and the app goes back to the list.
        ui.openSession(koecode)
        ui.tap(ChatTestTags.MORE)
        ui.tap(ChatTestTags.CLOSE)
        ui.waitForTag(SessionsTestTags.LIST)
        compose.waitUntil(UI_TIMEOUT_MS) { status(koecode) == SessionStatus.Stopped }

        // Read again: its chat, and it stays stopped.
        ui.openSession(koecode)
        ui.waitForTag(ChatTestTags.page(koecode))
        compose.waitForIdle()
        assertEquals(SessionStatus.Stopped, status(koecode))
        compose.onNodeWithTag(ChatTestTags.terminal(koecode)).assertDoesNotExist()

        // Its terminal, opened: the one action that starts it, and the terminal follows once it runs.
        showTerminal(koecode)
        assertNotEquals(SessionStatus.Stopped, status(koecode))
        terminal.waitFor("cwd: ")
        waitForHost("the app subscribed after the start") { appSubscribers(it).size == 1 }
    }

    @Test
    fun aProgramCopiesToTheClipboardThroughTheTerminalOnScreen() {
        ui.openSession(koecode)
        showTerminal(koecode)
        // OSC 52, as vim or tmux copy through a remote shell: the text in base64.
        val copied = "copiado desde el motor"
        val osc52 = "\u001b]52;c;" + Base64.encodeToString(copied.toByteArray(), Base64.NO_WRAP) + "\u0007"
        pair!!.first.control.printAgentTerminal(koecode.sessionId, osc52)
        pollUntil("the clipboard holds the copy", UI_TIMEOUT_MS, 100) { clipboardText() == copied }
    }

    @Test
    fun aCodexSessionIsChatOnlyWithNoTerminalEntry() {
        // «docs» is a Codex session (no agent_terminal): its «⋯» menu says «Chat only», which does nothing, and
        // has no entry to a terminal.
        val docs = FakeHosts.ref(graph, app.hosts.first.id, "docs")
        ui.openSession(docs)
        ui.waitForTag(ChatTestTags.page(docs))
        ui.tap(ChatTestTags.MORE)
        ui.waitForTag(ChatTestTags.CHAT_ONLY)
        compose.onNodeWithTag(ChatTestTags.CHAT_ONLY).assertIsNotEnabled()
        compose.onNodeWithTag(ChatTestTags.TERMINAL_TOGGLE).assertDoesNotExist()
        compose.onNodeWithTag(ChatTestTags.terminal(docs)).assertDoesNotExist()

        // A Claude Code session keeps its entry and has no mark. Leaving the chat takes its open menu with it.
        app.back()
        ui.waitForTag(SessionsTestTags.LIST)
        ui.openSession(koecode)
        ui.tap(ChatTestTags.MORE)
        ui.waitForTag(ChatTestTags.TERMINAL_TOGGLE)
        compose.onNodeWithTag(ChatTestTags.CHAT_ONLY).assertDoesNotExist()
    }

    /**
     * The terminal stays this device's on the engines, which the next test classes share: «koecode» shows its chat
     * again (its Chat button), as they expect.
     */
    @After
    fun showTheChatAgain() {
        runBlocking { graph.dispatcher.chooseAgentTerminal(koecode, terminal = false) }
    }

    /** The «⋯» menu's entry, from the chat of [session], until its terminal is on screen. */
    private fun showTerminal(session: SessionRef) {
        ui.toggleTerminal()
        ui.waitForTag(ChatTestTags.terminal(session))
        ui.waitForTag(TerminalTestTags.VIEW)
        ui.waitUntilGone(hasTestTag(RemoteTerminalTestTags.LOADING))
        assertNotNull(terminal.view())
    }

    /** The clipboard's text now, read on the main thread (the app has the focus). */
    private fun clipboardText(): String? {
        var text: String? = null
        instrumentation.runOnMainSync {
            text = context.getSystemService(ClipboardManager::class.java)?.primaryClip?.getItemAt(0)?.text?.toString()
        }
        return text
    }

    /** [session]'s status, as the app holds it. */
    private fun status(session: SessionRef): SessionStatus? = graph.client.state.value.session(session)?.status

    /** The agent terminal of [session] on its host now. */
    private fun agentTerminal(session: SessionRef): FakeEngineControl.AgentTerminal = pair!!.first.control.agentTerminal(session.sessionId)

    /** Waits until the host's agent terminal of [koecode] satisfies [condition] (as [what]). */
    private fun waitForHost(what: String, condition: (FakeEngineControl.AgentTerminal) -> Boolean) {
        var seen: FakeEngineControl.AgentTerminal? = null
        runCatching {
            pollUntil(what, UI_TIMEOUT_MS, 100) {
                seen = agentTerminal(koecode)
                condition(seen!!)
            }
        }.onFailure { throw AssertionError("Timed out waiting for $what; the host's terminal: $seen", it) }
    }

    /** The subscribers of a terminal that are not the hosts' other device: the app's connection. */
    private fun appSubscribers(terminal: FakeEngineControl.AgentTerminal): List<String> = terminal.subscribers.filter { it != FakeEngineControl.OTHER_DEVICE }

    private companion object {
        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
