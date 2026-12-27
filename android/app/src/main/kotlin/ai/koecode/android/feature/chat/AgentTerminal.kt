// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.problem
import ai.koecode.android.common.refusal
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.terminal.EmulatorScreen
import ai.koecode.android.feature.terminal.ImagePasteProblem
import ai.koecode.android.feature.terminal.RemoteTerminal
import ai.koecode.android.feature.terminal.TerminalBackground
import ai.koecode.android.feature.terminal.TerminalFollower
import ai.koecode.android.feature.terminal.TerminalForeground
import ai.koecode.android.feature.terminal.TerminalInput
import ai.koecode.android.feature.terminal.TerminalScreen
import ai.koecode.android.feature.voice.VoiceViewModel
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.frameBytes
import ai.koecode.koewire.PromptImage
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.TerminalPasteImagesParams
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.terminals.TerminalKey
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.RemoteTerminalTestTags
import ai.koecode.ui.LoadingState
import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.withContext

/**
 * The Terminal buttons pressed whose terminal has not opened since: that terminal's first subscription takes it to this
 * device (`drive`). Only a gesture's intent, used once: what each session shows is the engine's word
 * ([ai.koecode.state.EngineState.showsAgentTerminal]). The app has one ([ai.koecode.android.AppGraph.agentTerminalTakes]),
 * shared by the chat's view model, where the button is, and its terminals'.
 */
class AgentTerminalTakes {
    private val takes = mutableSetOf<SessionRef>()

    /** The Terminal button on [ref]: its terminal, the next time it opens, is brought to this device. */
    fun take(ref: SessionRef) {
        takes += ref
    }

    /** The Chat button on [ref], or its start failed: a take its terminal did not open for is dropped. */
    fun drop(ref: SessionRef) {
        takes -= ref
    }

    /** Whether [ref]'s terminal, opening now, takes the terminal: once per press. */
    fun opensTaking(ref: SessionRef): Boolean = takes.remove(ref)
}

/**
 * What the user types and pastes in each agent's terminal ([TerminalInput]). The app has one
 * ([ai.koecode.android.AppGraph.agentTerminalInputs]), so images on their way, and what was typed behind them, still
 * arrive once their terminal left the screen. [scope] is the app's, on the main thread.
 */
class AgentTerminalInputs(
    private val scope: CoroutineScope,
    private val calls: EngineCalls,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    private val worker: CoroutineDispatcher = Dispatchers.Default,
) {
    private val inputs = mutableMapOf<SessionRef, TerminalInput>()

    private val _problems = Channel<ImagePasteProblem>(Channel.BUFFERED)

    /** Each paste of images that failed. */
    val problems: Flow<ImagePasteProblem> = _problems.receiveAsFlow()

    fun of(ref: SessionRef): TerminalInput = inputs.getOrPut(ref) {
        TerminalInput(scope, write = { calls.typeInTerminal(ref.engineId, ref.sessionId, TerminalKey.AGENT, it) }, onProblem = { _problems.trySend(it) })
    }

    /**
     * The user pasted [count] images, which [load] reads, now, in [ref]'s terminal: its engine saves them and pastes
     * their paths (`terminal.paste_images`).
     */
    fun pasteImages(ref: SessionRef, count: Int, load: suspend () -> List<PromptImage>) {
        val images = if (count > MAX_IMAGES) null else scope.async { runCatching { load() } }
        val input = of(ref)
        input.pasteImages {
            try {
                if (images == null) ImagePasteProblem.Text(R.string.chat_image_limit) else send(ref, input, images.await().getOrNull())
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // Whatever it was, the images did not get there: the user is told and the keys are free again.
                logger.log("terminal_paste_failed", mapOf("engine_id" to ref.engineId, "session_id" to ref.sessionId, "error" to e.toString()))
                ImagePasteProblem.Action(ActionProblem.Failed())
            }
        }
    }

    private suspend fun send(ref: SessionRef, input: TerminalInput, images: List<PromptImage>?): ImagePasteProblem? {
        if (images == null) return ImagePasteProblem.Text(R.string.chat_image_refused)
        val params = TerminalPasteImagesParams(ref.sessionId, TerminalKey.AGENT, images)
        val fitting = try {
            withContext(worker) { images.fitting(calls.frameLimit(ref.engineId)) { params.copy(images = it).frameBytes() } }
        } catch (_: IllegalArgumentException) {
            return ImagePasteProblem.Text(R.string.chat_image_too_large)
        }
        // It moved to another device since the paste: images would take it from there. Nothing is typed in it either.
        if (calls.isTerminalElsewhere(ref.engineId, ref.sessionId, TerminalKey.AGENT)) {
            input.openedElsewhere()
            return null
        }
        val result = calls.request(ref.engineId, RpcMethods.TerminalPasteImages, params.copy(images = fitting))
        // An engine from before the call: what to do, not that it failed.
        if (result.refusal?.code == RpcErrorCode.UnknownMethod) return ImagePasteProblem.Text(R.string.engine_remedy_update_engine)
        return result.problem?.let(ImagePasteProblem::Action)
    }
}

/**
 * The terminals of the agents shown in a chat (slot `agent`, the iPhone's `RemoteTerminalView(slot: "agent")`):
 * one [TerminalFollower] per session, like the process's, so their size, driver, buffer and typing are the
 * same. A terminal's end (`terminal.closed`: the agent stopped) is
 * [ai.koecode.android.feature.terminal.RemoteTerminalState.leave]. Whether the page shows it is the session's
 * `agent_terminal_open_on` ([ai.koecode.state.EngineState.showsAgentTerminal]), never where the terminal's frames say it
 * is open: the follower shows no «Abierta en» of its own. It opens taking the terminal only after the Terminal button
 * ([AgentTerminalTakes.take]).
 *
 * A terminal is followed while it is on screen ([AgentTerminal]): [of] opens it, [close] stops following it
 * (`terminal.unsubscribe`). Being the chat's view model, it outlives a configuration change; the chat's end
 * closes all of them ([onCleared]).
 */
class AgentTerminals<S : TerminalScreen>(
    private val client: StateFlow<ClientState>,
    private val calls: EngineCalls,
    private val screenOf: (TerminalScreen.Input) -> S,
    private val takes: AgentTerminalTakes,
    private val inputs: AgentTerminalInputs,
    private val resizeDelayMs: Long = TerminalFollower.RESIZE_DELAY_MS,
) : ViewModel() {
    /** A followed terminal and the scope it runs in, ended when it closes. */
    private class Followed<S : TerminalScreen>(val terminal: TerminalFollower<S>, val scope: CoroutineScope)

    private val followed = mutableMapOf<SessionRef, Followed<S>>()

    /** [ref]'s agent terminal, followed until [close]: the one already on screen, or a new one. */
    fun of(ref: SessionRef): TerminalFollower<S> = followed.getOrPut(ref) {
        val scope = CoroutineScope(viewModelScope.coroutineContext + SupervisorJob(viewModelScope.coroutineContext[Job]))
        lateinit var terminal: TerminalFollower<S>
        terminal = TerminalFollower(
            scope = scope,
            client = client,
            engineId = ref.engineId,
            screenOf = screenOf,
            session = ref,
            subscribe = { cols, rows, take -> calls.openTerminal(ref.engineId, ref.sessionId, TerminalKey.AGENT, cols, rows, take) },
            // Open on another device, the session's own state takes the page to its chat.
            onElsewhere = {},
            onClosed = { terminal.update { it.copy(leave = true) } },
            input = inputs.of(ref),
            pasteImages = { count, load -> inputs.pasteImages(ref, count, load) },
            resizeDelayMs = resizeDelayMs,
        )
        if (takes.opensTaking(ref)) terminal.take()
        Followed(terminal, scope)
    }.terminal

    /** [ref]'s terminal leaves the screen: it is no longer followed. */
    fun close(ref: SessionRef) {
        val closed = followed.remove(ref) ?: return
        closed.terminal.close()
        closed.scope.cancel()
    }

    override fun onCleared() = followed.keys.toList().forEach(::close)
}

/**
 * The agent's terminal in a chat page (the iPhone's `sessionPage` with the terminal on): the shared
 * [RemoteTerminal], with «Cargando terminal…» until it is painted, and the chat bar in its voice form under it
 * ([ChatBar] without a field) while the keyboard is hidden; with the keyboard up, the key row sits on it. What the
 * user says floats over the terminal's text ([FloatingSpoken]), above the key row and the bar, never on them. The
 * page's padding keeps the keyboard from covering the cursor: the view shrinks, and the terminal with it. While the
 * stopped session the user opened it for starts ([ChatPageModel.terminalStarting]), only «Cargando terminal…»:
 * nothing is subscribed until it runs. [onStop] stops the turn from the bar's ■; [onClosed] when the terminal ended.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun AgentTerminal(
    page: ChatPageModel,
    terminals: AgentTerminals<EmulatorScreen>,
    voice: VoiceViewModel?,
    onStop: () -> Unit,
    onClosed: () -> Unit,
) {
    Column(Modifier.fillMaxSize().testTag(ChatTestTags.terminal(page.ref))) {
        val loading = stringResource(R.string.loading_terminal)
        val terminalModifier = Modifier.weight(1f).fillMaxWidth()
        if (page.terminalStarting) {
            Box(terminalModifier.background(TerminalBackground)) {
                LoadingState(loading, Modifier.testTag(RemoteTerminalTestTags.LOADING), color = TerminalForeground)
            }
        } else {
            FollowedTerminal(page.ref, page.online, terminals, voice, loading, onClosed, terminalModifier)
        }
        if (voice != null && !WindowInsets.isImeVisible) {
            ChatBar(ref = page.ref, voice = voice, canCancel = page.canCancel, onStop = onStop)
        }
    }
}

/** [ref]'s agent terminal, followed while it is on screen. */
@Composable
private fun FollowedTerminal(
    ref: SessionRef,
    online: Boolean,
    terminals: AgentTerminals<EmulatorScreen>,
    voice: VoiceViewModel?,
    loading: String,
    onClosed: () -> Unit,
    modifier: Modifier,
) {
    val terminal = remember(ref) { terminals.of(ref) }
    // Kept through a configuration change (the activity comes back to it); closed when it leaves the screen.
    val activity = LocalActivity.current
    DisposableEffect(ref) { onDispose { if (activity?.isChangingConfigurations != true) terminals.close(ref) } }
    RemoteTerminal(
        terminal = terminal,
        online = online,
        onLeave = onClosed,
        loadingText = loading,
        modifier = modifier,
        overlay = {
            if (voice != null) {
                FloatingSpoken(
                    voice.spokenIn(ref),
                    voice.level,
                    Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp),
                )
            }
        },
    )
}
