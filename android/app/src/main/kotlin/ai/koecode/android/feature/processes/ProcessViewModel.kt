// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.processes

import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.terminal.RemoteTerminalState
import ai.koecode.android.feature.terminal.TerminalFollower
import ai.koecode.android.feature.terminal.TerminalScreen
import ai.koecode.koewire.ProjectProcess
import ai.koecode.state.ClientState
import ai.koecode.state.processes.ProcessScopeRef
import ai.koecode.state.terminals.TerminalKey
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

/**
 * The terminal of process [processId] (the iPhone's `ProcessRemoteTerminal`): a
 * [TerminalFollower] on slot `process` (size, driver, buffer and typing are the follower's), and what a
 * process's runs add to it.
 *
 * - **End** (`terminal.closed`). The run being watched ended: [RemoteTerminalState.leave]. A process that
 *   had already ended when the screen opened shows its last screen ([RemoteTerminalState.ended]), and so
 *   does a run ended by «Reiniciar» from this screen ([expectRestart]); when the process starts a new run,
 *   its terminal opens again and continues that screen after the engine's separator.
 *
 * The feed closes in [onCleared] (`terminal.unsubscribe`).
 */
class ProcessViewModel<S : TerminalScreen>(
    private val client: StateFlow<ClientState>,
    calls: EngineCalls,
    private val engineId: String,
    projectId: String,
    private val processId: String,
    screenOf: (TerminalScreen.Input) -> S,
    resizeDelayMs: Long = TerminalFollower.RESIZE_DELAY_MS,
) : ViewModel() {

    private val scope = ProcessScopeRef(projectId)

    /** The run the terminal was opened on (its `started_at`), and whether it was alive then. */
    private var run: Long? = null
    private var runWasAlive = false

    /** «Reiniciar» was asked here: the end of this run is not the end of the screen. */
    private var restartExpected = false

    /** The terminal on screen, the view model's so it survives the view. */
    val terminal = TerminalFollower(
        scope = viewModelScope,
        client = client,
        engineId = engineId,
        screenOf = screenOf,
        subscribe = { cols, rows, take -> calls.openTerminal(engineId, processId, TerminalKey.PROCESS, cols, rows, take) },
        onOpening = {
            val process = process(client.value)
            run = process?.startedAt
            runWasAlive = process?.phase?.isAlive == true
        },
        onClosed = { closed() },
        resizeDelayMs = resizeDelayMs,
    )

    init {
        viewModelScope.launch {
            // A new run (the process started again) opens the terminal again when the last one ended.
            client.map { process(it)?.startedAt }.distinctUntilChanged().collect { reopenOnNewRun() }
        }
    }

    /** «Reiniciar» from this screen: the run's end keeps the screen, and the new run continues it. */
    fun expectRestart() {
        restartExpected = true
    }

    /** The «Reiniciar» asked here did not go: the run's end is the screen's again. */
    fun restartFailed() {
        restartExpected = false
    }

    override fun onCleared() = terminal.close()

    private fun closed() {
        if (runWasAlive && !restartExpected) {
            terminal.update { it.copy(leave = true) }
            return
        }
        // A run ended by «Reiniciar» here is not the end: the key row stays, so the new run opens at the
        // view's size and not at a size without the row, resized 150 ms later.
        terminal.update { it.copy(ended = !restartExpected) }
        reopenOnNewRun()
    }

    /** With no terminal followed (its run ended, or it did not open), a new run of the process opens it. */
    private fun reopenOnNewRun() {
        if (terminal.following || !terminal.measured) return
        val state = terminal.state.value
        if (!state.ended && !state.failed && !restartExpected) return
        val startedAt = process(client.value)?.startedAt ?: return
        if (startedAt == run) return
        restartExpected = false
        terminal.screen.clear()
        terminal.open()
    }

    private fun process(state: ClientState): ProjectProcess? =
        state.held(engineId, scope)?.get(processId)
}
