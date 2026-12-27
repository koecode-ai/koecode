// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.terminal

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.web.LinkDestination
import ai.koecode.android.web.linkDestination
import ai.koecode.koewire.PromptImage
import ai.koecode.koewire.TerminalClosedReason
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.terminals.TerminalDevice
import ai.koecode.state.terminals.TerminalFeed
import ai.koecode.state.terminals.TerminalFrame
import ai.koecode.state.terminals.TerminalOpenOn
import androidx.annotation.StringRes
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** A remote terminal as its screen shows it ([RemoteTerminal]): the process's and the agent's. */
data class RemoteTerminalState(
    /** The engine's buffer is painted (a spinner until then, as the iPhone). */
    val ready: Boolean = false,
    /** What was followed ended and nothing follows it: its last screen, without input. */
    val ended: Boolean = false,
    /** The engine would not open the terminal (`terminal.subscribe` refused, or the engine is not paired). */
    val failed: Boolean = false,
    /** `terminal.closed` ended what was followed: the screen goes back. */
    val leave: Boolean = false,
    /**
     * The terminal is open on another device: the screen shows where, and «Abrir aquí», instead of it (a terminal with
     * no chat to fall back to: a process's; the agent's page follows its session's state, [TerminalFollower]'s
     * `onElsewhere`).
     */
    val openElsewhere: OpenElsewhere? = null,
)

/** Why the images were not pasted, for a short notice. */
sealed interface ImagePasteProblem {
    data class Text(@StringRes val id: Int) : ImagePasteProblem

    data class Action(val problem: ActionProblem) : ImagePasteProblem
}

/** The terminal is open on another device; [device] null when the engine does not say which. */
data class OpenElsewhere(val device: TerminalDevice?)

/**
 * One remote terminal followed on a screen (the iPhone's `RemoteTerminalView`), the
 * part every terminal shares (the process's and the agent's): [subscribe] once the view measured itself,
 * its frames painted on [screen] in order, what the user types back as `terminal.in`, and the driver.
 *
 * - **Size.** The view's size goes to the engine [resizeDelayMs] after it stops changing; the feed sends it
 *   only while this device drives.
 * - **Open on one device** (`terminal.driver`, engine/docs/protocol.md «Terminals: open on one device»). Only the user's
 *   gesture brings the terminal here ([take]: the Terminal button before the view opens, «Abrir aquí» on it): the
 *   feed's first subscription with `drive`, or `terminal.drive` with the view's size. Opening the view, or a
 *   reconnection, takes nothing. Open on another device, its owner's `onElsewhere` says so (the agent's page follows
 *   its session's `agent_terminal_open_on` instead, which takes it to its chat); without one,
 *   [RemoteTerminalState.openElsewhere], and the screen shows where with «Abrir aquí» instead of the terminal;
 *   nothing is typed and a tap takes nothing. Open on no device, the screen shows it, and typing opens it here. Its
 *   own relayout is only a resize, and nothing is ever taken in answer to the engine: taking it whenever another
 *   device let it go made the size bounce.
 * - **Buffer.** On opening and after each [TerminalFrame.Resubscribed] (a new connection, or output the
 *   screen did not take in time), the engine sends its whole buffer: the screen is wiped first, and the
 *   emulator's answers to the queries in it are not sent (they were answered when they were live). Later
 *   answers go only while this device drives: its emulator is the one at the terminal's real size.
 * - **Images** pasted here go to the engine ([pasteImages]), which saves them on its computer and pastes their paths, in
 *   order with what is typed ([input]).
 * - **End.** `terminal.closed` stops following it and tells [onClosed]; a refused `terminal.subscribe` is
 *   [RemoteTerminalState.failed], and opens again when engine [engineId] of [client] is connected again.
 * - **Links.** A link tapped in it goes where [link] says: a `localhost` one to the preview of its [session] (the
 *   engine's own page for a process's terminal), as the agent wrote it; anything else to the system browser.
 *
 * Its owner says what the end means ([update]), opens it again ([open]) and closes it when it leaves ([close]).
 * Main thread only, as [screen], of type [S]: the app's [EmulatorScreen], a recording one in the tests.
 */
class TerminalFollower<S : TerminalScreen>(
    private val scope: CoroutineScope,
    private val client: StateFlow<ClientState>,
    private val engineId: String,
    screenOf: (TerminalScreen.Input) -> S,
    /** The session whose terminal it is (the agent's); null for a process's. */
    private val session: SessionRef? = null,
    /** Subscribes the terminal at the view's size, [take] with the user's gesture; null when the engine is not paired. */
    private val subscribe: (cols: Int, rows: Int, take: Boolean) -> TerminalFeed?,
    /**
     * The terminal is open on another device: its owner shows something else instead (the agent's session, its chat).
     * Null: the screen shows where it is open, with «Abrir aquí».
     */
    private val onElsewhere: (() -> Unit)? = null,
    /** Just before each [open]: the owner notes what it opens on. */
    private val onOpening: () -> Unit = {},
    /** `terminal.closed`: the terminal is no longer followed. */
    private val onClosed: (TerminalClosedReason) -> Unit = {},
    /** The terminal's, which outlives this screen; null for one that takes no images (a process's), typed in directly. */
    private val input: TerminalInput? = null,
    /** Pastes the images [load] reads in the terminal, through its [input]. */
    private val pasteImages: ((count: Int, load: suspend () -> List<PromptImage>) -> Unit)? = null,
    private val resizeDelayMs: Long = RESIZE_DELAY_MS,
) {
    private val _state = MutableStateFlow(RemoteTerminalState())
    val state: StateFlow<RemoteTerminalState> = _state.asStateFlow()

    /** Images the user pasted are on their way to the terminal. */
    val pastingImages: StateFlow<Boolean> = input?.pastingImages ?: MutableStateFlow(false)

    private var feed: TerminalFeed? = null
    private var resizeJob: Job? = null

    /** The view's size in cells, null until it measured itself. */
    private var viewSize: Pair<Int, Int>? = null

    /** The user took the terminal before it was followed: the next [open] takes it. */
    private var takeNext = false

    /** The last `terminal.driver` said this device drives. */
    private var driving = false

    /** The next output is the engine's buffer, sent again whole. */
    private var awaitingBuffer = false

    /** While [screen] takes output: what it "types" meanwhile is the emulator answering a query. */
    private var painting = false

    /** The emulator's answers are dropped (the buffer is being painted). */
    private var muteAnswers = false

    /** The emulator this terminal paints on, its owner's so it survives the view. */
    val screen: S = screenOf(
        object : TerminalScreen.Input {
            override fun viewMeasured(cols: Int, rows: Int) = onViewMeasured(cols, rows)

            override fun typed(bytes: ByteArray) = onTyped(bytes)

            override val takesImages get() = pasteImages != null

            override fun pasted(count: Int, load: suspend () -> List<PromptImage>) = onPasted(count, load)
        },
    )

    /** The view measured itself: the terminal can open. */
    val measured: Boolean get() = viewSize != null

    /** A terminal is followed (opened, and not closed, ended or refused since). */
    val following: Boolean get() = feed != null

    init {
        scope.launch {
            // A terminal that did not open (refused, or no answer while the connection fell) is asked again
            // once the engine is back.
            client.map { it.engine(engineId)?.isConnected == true }.distinctUntilChanged().collect { isConnected ->
                // Fresh: a reconnection refused may have left the screen of the terminal followed before.
                if (isConnected && _state.value.failed && feed == null) {
                    screen.clear()
                    open()
                }
            }
        }
    }

    /** Opens the terminal at the view's size (nothing until it measured itself), on a fresh state. */
    fun open() {
        val (cols, rows) = viewSize ?: return
        onOpening()
        driving = false
        awaitingBuffer = true
        val take = takeNext
        takeNext = false
        val opened = subscribe(cols, rows, take)
        if (opened == null) {
            _state.value = RemoteTerminalState(failed = true)
            return
        }
        feed = opened
        _state.value = RemoteTerminalState()
        scope.launch { opened.frames.collect { frame -> if (feed === opened) apply(frame) } }
    }

    /** Where a link to [url] tapped in the terminal goes ([linkDestination]). */
    fun link(url: String): LinkDestination = linkDestination(url, engineId, session)

    /** The owner's part of the state: what the end means for its screen. */
    fun update(transform: (RemoteTerminalState) -> RemoteTerminalState) = _state.update(transform)

    /**
     * The user's gesture that brings the terminal to this device: before it is followed (the Terminal button), its
     * first subscription takes it; followed and open on another device («Abrir aquí»), `terminal.drive` at the view's
     * size.
     */
    fun take() {
        val feed = feed
        if (feed == null) {
            takeNext = true
            return
        }
        if (_state.value.openElsewhere == null) return
        val (cols, rows) = viewSize ?: return
        feed.drive(cols, rows)
    }

    /** The screen leaves: the terminal is no longer followed (`terminal.unsubscribe`). */
    fun close() {
        feed?.close()
        feed = null
    }

    // --- The screen ----------------------------------------------------------------------------------

    private fun onViewMeasured(cols: Int, rows: Int) {
        val first = viewSize == null
        viewSize = cols to rows
        if (first) {
            open()
            return
        }
        resizeJob?.cancel()
        resizeJob = scope.launch {
            delay(resizeDelayMs)
            feed?.resize(cols, rows)
        }
    }

    private fun onTyped(bytes: ByteArray) {
        val feed = feed ?: return
        // Open on another device: what is typed here goes nowhere (typing would take it).
        if (_state.value.openElsewhere != null) return
        if (painting) {
            if (!muteAnswers && driving) feed.type(bytes)
            return
        }
        input?.type(bytes) ?: feed.type(bytes)
    }

    private fun onPasted(count: Int, load: suspend () -> List<PromptImage>) {
        if (feed != null && _state.value.openElsewhere == null) pasteImages?.invoke(count, load)
    }

    // --- The feed ------------------------------------------------------------------------------------

    private fun apply(frame: TerminalFrame) {
        when (frame) {
            is TerminalFrame.Output -> paint(frame.bytes)
            is TerminalFrame.Driver -> driver(frame)
            TerminalFrame.Resubscribed -> {
                screen.clear()
                awaitingBuffer = true
                driving = false
            }
            is TerminalFrame.Closed -> {
                stopFollowing()
                onClosed(frame.reason)
            }
            is TerminalFrame.Failed -> {
                stopFollowing()
                _state.update { it.copy(failed = true) }
            }
        }
    }

    private fun paint(bytes: ByteArray) {
        muteAnswers = awaitingBuffer
        awaitingBuffer = false
        painting = true
        try {
            screen.append(bytes)
        } finally {
            painting = false
        }
        if (!_state.value.ready) _state.update { it.copy(ready = true) }
    }

    private fun driver(frame: TerminalFrame.Driver) {
        val size = viewSize
        if (frame.isMe) {
            driving = true
            screen.followView()
            // The view changed while the engine still had the size it subscribed or drove with.
            if (size != null && size != frame.cols to frame.rows) feed?.resize(size.first, size.second)
        } else {
            driving = false
            screen.pin(frame.cols, frame.rows)
        }
        val elsewhere = (frame.openOn as? TerminalOpenOn.Elsewhere)?.let { OpenElsewhere(it.device) }
        if (elsewhere != null) input?.openedElsewhere()
        val owner = onElsewhere
        if (elsewhere != null && owner != null) {
            owner()
            return
        }
        if (_state.value.openElsewhere != elsewhere) _state.update { it.copy(openElsewhere = elsewhere) }
    }

    /** The feed ended: closed (the engine needs no `terminal.unsubscribe` after `terminal.closed`). */
    private fun stopFollowing() {
        feed?.close()
        feed = null
        driving = false
        _state.update { it.copy(openElsewhere = null) }
        screen.followView()
    }

    companion object {
        /** The view's size goes to the engine once it stopped changing this long. */
        const val RESIZE_DELAY_MS = 150L
    }
}
