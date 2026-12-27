// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.processes

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.FakeTerminalFeed
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.RecordingScreen
import ai.koecode.android.TestFixtures
import ai.koecode.android.held
import ai.koecode.koewire.ProjectProcessState
import ai.koecode.koewire.TerminalClosedReason
import ai.koecode.state.processes.ProcessScopeRef
import ai.koecode.state.terminals.TerminalFrame
import ai.koecode.state.terminals.TerminalKey
import androidx.lifecycle.ViewModelStore
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * A process's terminal, against a fake feed and a recording screen: its key, and what the
 * end of a run means for its screen. What every terminal does is in TerminalFollowerTest.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class ProcessViewModelTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val calls = FakeEngineCalls()
    private val scope = ProcessScopeRef(TestFixtures.P1)

    private val running = TestFixtures.process("t", ProjectProcessState.Running, startedAt = 100)
    private val stopped = TestFixtures.process("w", ProjectProcessState.Stopped, startedAt = 50)
    private val client = MutableStateFlow(TestFixtures.processesClient(listOf(running, stopped)))

    private lateinit var recorded: RecordingScreen

    private fun viewModel(processId: String = running.id) =
        ProcessViewModel(client, calls, "e1", TestFixtures.P1, processId, { input -> RecordingScreen(input).also { recorded = it } })

    /** The view model's terminal, opened when its view measured [cols]×[rows]. */
    private fun ProcessViewModel<*>.measured(cols: Int = 80, rows: Int = 24): FakeTerminalFeed {
        recorded.input.viewMeasured(cols, rows)
        return calls.terminals.last()
    }

    @Test
    fun `opens the process's terminal once its view is measured, with that size`() {
        val viewModel = viewModel()
        assertTrue(calls.terminals.isEmpty())

        val feed = viewModel.measured(100, 30)

        assertEquals(TerminalKey(running.id, TerminalKey.PROCESS), feed.key)
        assertEquals(100 to 30, feed.openedSize)
        recorded.input.viewMeasured(90, 30)
        assertEquals("only once", 1, calls.terminals.size)
    }

    @Test
    fun `the end of the run it watched takes it back to the list`() {
        val viewModel = viewModel()
        val feed = viewModel.measured()
        feed.push(TerminalFrame.Output("buffer".toByteArray()))

        feed.push(TerminalFrame.Closed(TerminalClosedReason.Exited))

        assertTrue(viewModel.terminal.state.value.leave)
        assertTrue(feed.closed)
    }

    @Test
    fun `a process that had ended shows its last screen, and its next run continues it`() {
        val viewModel = viewModel(stopped.id)
        val feed = viewModel.measured()
        feed.push(TerminalFrame.Output("last screen".toByteArray()))
        feed.push(TerminalFrame.Closed(TerminalClosedReason.Exited))

        assertFalse(viewModel.terminal.state.value.leave)
        assertTrue(viewModel.terminal.state.value.ended)
        assertTrue(feed.closed)

        client.update { TestFixtures.processesClient(listOf(running, stopped.copy(state = ProjectProcessState.Running, startedAt = 60))) }

        assertEquals(2, calls.terminals.size)
        val next = calls.terminals.last()
        assertEquals(TerminalKey(stopped.id, TerminalKey.PROCESS), next.key)
        assertEquals("clear", recorded.log.last())
        assertFalse(viewModel.terminal.state.value.ended)
        next.push(TerminalFrame.Output("last screen ── Restarted ── new".toByteArray()))
        assertTrue(viewModel.terminal.state.value.ready)
    }

    @Test
    fun `restarted from its screen, the terminal stays for the new run`() {
        val viewModel = viewModel()
        val feed = viewModel.measured()
        feed.push(TerminalFrame.Output("first run".toByteArray()))

        viewModel.expectRestart()
        feed.push(TerminalFrame.Closed(TerminalClosedReason.Exited))
        assertFalse(viewModel.terminal.state.value.leave)
        assertFalse("not ended between the runs: the key row stays, the view keeps its size", viewModel.terminal.state.value.ended)
        client.update { TestFixtures.processesClient(listOf(running.copy(state = ProjectProcessState.Stopped), stopped)) }
        assertEquals("the same run stopped: nothing to open", 1, calls.terminals.size)

        client.update { TestFixtures.processesClient(listOf(running.copy(startedAt = 200), stopped)) }

        assertEquals(2, calls.terminals.size)
        calls.terminals.last().push(TerminalFrame.Closed(TerminalClosedReason.Exited))
        assertTrue("a later end leaves again", viewModel.terminal.state.value.leave)
    }

    @Test
    fun `the new run already known when the old one ends opens at once`() {
        val viewModel = viewModel()
        val feed = viewModel.measured()
        viewModel.expectRestart()
        client.update { TestFixtures.processesClient(listOf(running.copy(startedAt = 200), stopped)) }
        assertEquals("still following the old run", 1, calls.terminals.size)

        feed.push(TerminalFrame.Closed(TerminalClosedReason.Exited))

        assertEquals(2, calls.terminals.size)
    }

    @Test
    fun `a restart that did not go leaves the screen when the run ends, as without it`() {
        val viewModel = viewModel()
        val feed = viewModel.measured()
        viewModel.expectRestart()
        viewModel.restartFailed()

        feed.push(TerminalFrame.Closed(TerminalClosedReason.Exited))

        assertTrue(viewModel.terminal.state.value.leave)
    }

    @Test
    fun `leaving the screen closes the terminal`() {
        val store = ViewModelStore()
        val viewModel = store.held { viewModel() }
        val feed = viewModel.measured()

        store.clear()

        assertEquals(listOf("close"), feed.sent)
    }
}
