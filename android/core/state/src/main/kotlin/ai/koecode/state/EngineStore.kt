// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.connection.Answer
import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionEvent
import ai.koecode.connection.ask
import ai.koecode.connection.call
import ai.koecode.connection.SessionState
import ai.koecode.connection.covers
import ai.koecode.connection.ConnectionReason
import ai.koecode.connection.engine.ConnectionEdit
import ai.koecode.connection.engine.ConnectionSnapshot
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.connection.engine.ConnectionPresentation
import ai.koecode.connection.engine.EngineConnection
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.connection.log
import ai.koecode.koewire.ChatHistoryParams
import ai.koecode.koewire.ChatWatchParams
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.ProjectListParams
import ai.koecode.koewire.RpcMethod
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionListParams
import ai.koecode.koewire.SessionSendParams
import ai.koecode.koewire.SessionSendResult
import ai.koecode.state.chat.WholeChats
import ai.koecode.state.chat.HistoryDirection
import ai.koecode.state.terminals.TerminalFeed
import ai.koecode.state.terminals.TerminalKey
import ai.koecode.state.terminals.TerminalRegistry
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.flow.updateAndGet
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * What an [EngineStore] follows of one host: its connection state, its open protocol session, and
 * what survives its reconnections. [EngineConnection] in the app ([asLink]); a fake in the tests.
 */
interface EngineLink {
    val engineId: String
    val presentation: ConnectionPresentation? get() = null

    /** The connection state, as the screens show it. */
    val state: StateFlow<ConnectionState>

    /** The open protocol session, null while not connected. */
    val session: StateFlow<ProtocolSession?>

    /** Every session opened, in order and none skipped, starting with the last one ([EngineConnection.opened]). */
    val opened: Flow<ProtocolSession>

    /** The host's memory across reconnections (`chat.watch`, the outbox of prompts). */
    val continuity: SessionContinuity
}

/** A [EngineConnection] as an [EngineLink]: equal links for the same connection. */
private data class EngineConnectionLink(private val connection: EngineConnection) : EngineLink {
    override val presentation get() = connection.presentation
    override val engineId: String get() = connection.engineId
    override val state: StateFlow<ConnectionState> get() = connection.state
    override val session: StateFlow<ProtocolSession?> get() = connection.session
    override val opened: Flow<ProtocolSession> get() = connection.opened
    override val continuity: SessionContinuity get() = connection.continuity
}

/** This connection as an [EngineLink]. */
fun EngineConnection.asLink(): EngineLink = EngineConnectionLink(this)

/** How a host's connection reads in the session list. */
enum class EngineStatus {
    /** Connecting for the first time since the app started. */
    Connecting,

    /** Open. */
    Connected,

    /** It was connected and is connecting again. */
    Reconnecting,

    /** The last attempt failed; it retries by itself. */
    Unreachable,

    /** The host cannot be spoken to (protocol, version): no retry until the user asks. */
    Incompatible,

    /** Not connecting (stopped by the app, or the host unpaired this device). */
    Disconnected,
}

/**
 * The state of one engine: follows its [link] and keeps [state] up to date
 * with KoeWire only.
 *
 * Each protocol session that opens:
 * - sets the host's capabilities and forgets the methods it was found to lack;
 * - loads `session.list` and `project.list` before reading its events, which wait in the session
 *   meanwhile (the lists replace what is held, so an event read before them would be lost; an event
 *   at or below a list's `seq` is then ignored by the reducers);
 * - reduces every event; a `session.patch` that skipped a `rev` (or named an unknown session) loads
 *   `session.list` again before the next event;
 * - after `Resynced(gap)`, loads both lists again and fills each loaded chat with `chat.history
 *   {after}` from its forward cursor;
 * - with both lists, loads again the domain lists a screen loaded ([load]): [EngineState.heldLists], and
 *   [STANDING_LISTS];
 * - subscribes again every terminal a screen follows ([openTerminal]), before reading its events.
 *
 * A host that drops keeps its sessions here: the screens show them with its [status].
 */
class EngineStore(
    val link: EngineLink,
    parentScope: CoroutineScope,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    /** At most this many `chat.history {after}` pages per chat when filling a gap. */
    private val maxGapPages: Int = 20,
    /** Output a terminal's screen has not taken yet, at most: past it the terminal is subscribed again. */
    terminalMaxBytes: Long = TERMINAL_MAX_BYTES,
) {
    val engineId: String = link.engineId

    private val scope = CoroutineScope(parentScope.coroutineContext + SupervisorJob(parentScope.coroutineContext[Job]))
    private val _state = MutableStateFlow(EngineState(engineId))
    private val source = link.presentation
    private val presentation = source ?: ConnectionPresentation().apply { accept(link.state.value) }
    val notice = presentation.notice
    val noticeChanges = presentation.changes
    val pathHistory = presentation.history
    val connectionSettings = presentation.settings.state

    fun editConnections(snapshot: ConnectionSnapshot, edit: ConnectionEdit) {
        scope.launch { presentation.settings.apply(snapshot, edit) }
    }
    private val _status = MutableStateFlow(statusOf(link.state.value, notice.value))
    private val reloads = Channel<Unit>(Channel.CONFLATED)

    /** Loading and reducing take turns: no event is applied while a list is in flight. */
    private val mutex = Mutex()

    /** A list could not be loaded: it is asked again with the next event or [reload]. */
    @Volatile private var reloadPending = false

    /** Which loaded chats are whole, and the watches asked for ([watchChats]). */
    private val wholeChats = WholeChats()

    /** The engine's state; every change is a new value. */
    val state: StateFlow<EngineState> = _state.asStateFlow()

    /** The connection, as the list shows it. */
    val status: StateFlow<EngineStatus> = _status.asStateFlow()

    private val _events = MutableSharedFlow<SessionEvent>(extraBufferCapacity = EVENT_BUFFER, onBufferOverflow = BufferOverflow.DROP_OLDEST)

    /**
     * Every event, resync and stream frame of the open session but the terminals', once applied to [state]: for the
     * screens that keep what is not state (`git.changed`, `files.changed`). Live only:
     * a late collector misses what came before.
     */
    val events: SharedFlow<SessionEvent> = _events.asSharedFlow()

    private val terminals = TerminalRegistry(engineId, scope, mutex, { link.session.value }, { state.value.sessions[it]?.agentTerminalOpenOn }, logger, terminalMaxBytes)

    /** The connection state underneath [status] (its error, the retry time). */
    val connection: StateFlow<ConnectionState> get() = link.state

    init {
        scope.launch {
            link.state.collect { state ->
                if (state !is ConnectionState.Connected) update { it.disconnected() }
                if (source == null) presentation.accept(state)
                _status.value = statusOf(state, notice.value)
            }
        }
        // Every session opened, in turn: one that closes is served until its events run out, and one that
        // came and went while another was being served still gets its turn. The continuity counts every
        // event received (the next session resyncs after them), so any event left unapplied would be lost.
        scope.launch { link.opened.collect { session -> serve(session) } }
    }

    /** Loads the sessions and the projects again (the user pulled to refresh). */
    fun reload() {
        reloads.trySend(Unit)
    }

    /**
     * Calls [method] on the open session. Throws [CallException.Disconnected] when the host is not
     * connected, and [CallException.Remote] with the host's error.
     */
    suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> call(method: RpcMethod<P, R>, params: P): R =
        ask(method, params).result

    private suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> ask(method: RpcMethod<P, R>, params: P): Answer<R> {
        val session = link.session.value ?: throw CallException.Disconnected(method.name, null)
        // ACP registration can take the full session startup minute, plus cleanup.
        return if (method.name == RpcMethods.AgentsAdd.name) session.ask(method, params, timeoutMs = 90_000L)
        else session.ask(method, params)
    }

    /**
     * Calls [method] like [call], between two events, and applies its result with [apply]: a list loaded
     * this way loses no event and applies none twice, because events wait while it
     * is in flight and those at or below its `as_of_seq` are ignored afterwards.
     */
    suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> load(
        method: RpcMethod<P, R>,
        params: P,
        apply: (EngineState, R, Long) -> EngineState,
    ): R = mutex.withLock {
        val (result, asOfSeq) = ask(method, params)
        update { apply(it, result, asOfSeq) }
        result
    }

    /** Loads [list] like [load] ([HeldList]), with all its pages: from then on its events keep it in [state]. */
    suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> load(list: HeldList<P, R>) = mutex.withLock {
        val answers = allPages(list) { ask(list.method, it) }
        update { list.applyTo(it, answers) }
    }

    /**
     * Sends a prompt through the host's outbox: over the open session, or queued for the next one
     * while the host is not connected. Waits for the answer (see [SessionContinuity.sendPrompt]).
     */
    suspend fun sendPrompt(params: SessionSendParams): SessionSendResult =
        link.continuity.sendPrompt(params, link.session.value)

    /**
     * Follows the terminal [slot] of [sessionId] (a project process's: [TerminalKey.PROCESS] and its id) with a
     * view of [cols]×[rows]: registered at once, then `terminal.subscribe` on the open session, and again on
     * each session that opens until [TerminalFeed.close]. Its frames come in order,
     * none dropped, the engine's buffer first; a second feed of the same terminal ends the first one. With [take], the
     * user's gesture, its first subscription brings the terminal to this device (`drive`).
     */
    fun openTerminal(sessionId: String, slot: String, cols: Int, rows: Int, take: Boolean = false): TerminalFeed =
        terminals.open(TerminalKey(sessionId, slot), cols, rows, take)

    /**
     * What the user typed in the terminal [slot] of [sessionId], also when no screen follows it any more. Nothing without
     * connection, nor while it is open on another device: typing would take it.
     */
    fun typeInTerminal(sessionId: String, slot: String, bytes: ByteArray) = terminals.type(TerminalKey(sessionId, slot), bytes)

    /** Whether the terminal [slot] of [sessionId] is open on another device: what is sent to it would take it from there. */
    fun isTerminalElsewhere(sessionId: String, slot: String): Boolean = terminals.isElsewhere(TerminalKey(sessionId, slot))

    /** Changes the state (the dispatcher's local changes and loaded pages). */
    fun update(transform: (EngineState) -> EngineState) {
        _state.update(transform)
    }

    /** Stops following the host (it left the registry). */
    fun close() {
        terminals.endAll()
        scope.cancel()
    }

    // --- One protocol session ----------------------------------------------------------------------

    @Volatile
    var maxFrameBytes = 1048576L
        private set

    private suspend fun serve(session: ProtocolSession) {
        maxFrameBytes = session.host.maxFrameBytes
        update {
            it.withCapabilities(session.host.capabilities).withTerminalDevice(session.host.terminalDevice)
                .copy(sessionsCurrent = false, connections = it.connections + 1)
        }
        // Loading now anyway: an older request is answered by this load.
        reloads.tryReceive()
        coroutineScope {
            mutex.withLock {
                loadLists(session)
                terminals.resubscribe(session)
                // A session that resyncs said the watch asked for last; a first one, or a later watch, is sent here.
                // Then what it covers and missed is filled.
                link.continuity.chatWatch?.let { watch ->
                    val generation = wholeChats.current
                    if (watch === session.watching || sendWatch(session, watch)) catchUp(session, watch, generation)
                }
            }
            val observer = launch {
                _state.collect { if (it.sessionsCurrent) link.continuity.outbox.observeSessions(session, it.sessions) }
            }
            val reloader = launch {
                for (request in reloads) mutex.withLock { loadLists(session) }
            }
            session.events.collect { event -> mutex.withLock { handle(session, event) } }
            observer.cancel()
            reloader.cancel()
        }
    }

    private suspend fun handle(session: ProtocolSession, event: SessionEvent) {
        when (event) {
            is SessionEvent.Event -> {
                val next = _state.updateAndGet { it.reduce(event.frame) }
                when {
                    reloadPending -> loadLists(session)
                    next.needsSessionList -> loadSessions(session)
                }
                for (list in next.staleLists) {
                    update { it.withReloading(list) }
                    loadHeld(session, list)
                }
            }
            is SessionEvent.Resynced -> if (event.gap) {
                logger.log("state_gap", "engine_id" to engineId, "last_seq" to event.lastSeq)
                loadLists(session)
                fillChats(session)
            }
            // A terminal's frames are its feed's alone: their number would push others out of [events].
            is SessionEvent.Stream -> if (terminals.deliver(session, event.frame)) return
        }
        _events.tryEmit(event)
    }

    /**
     * `session.list` and `project.list`, then the domain lists held; a failure leaves [reloadPending] for
     * the next event.
     */
    private suspend fun loadLists(session: ProtocolSession) {
        val sessions = loadSessions(session)
        val projects = loadProjects(session)
        val held = loadHeldLists(session)
        reloadPending = !(sessions && projects && held)
    }

    /**
     * Every list a screen loaded, of any kind, again, and the ones held from the start ([STANDING_LISTS]).
     */
    private suspend fun loadHeldLists(session: ProtocolSession): Boolean =
        (_state.value.heldLists + STANDING_LISTS).distinct().map { list -> loadHeld(session, list) }.all { it }

    /**
     * [list] again. The engine refusing it (its project or session removed: `not_found`) is not retried on
     * the next event, only on the next reload: it would refuse it again, and every event would wait for it.
     */
    private suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> loadHeld(session: ProtocolSession, list: HeldList<P, R>): Boolean =
        loading(list.method) {
            val answers = try {
                allPages(list) { session.ask(list.method, it) }
            } catch (e: CallException.Remote) {
                logger.log("state_list_refused", "engine_id" to engineId, "method" to list.method.name, "code" to e.error.code.rawValue)
                return@loading
            }
            update { list.applyTo(it, answers) }
        }

    /** What [ask] answers for [list]: itself, then each page that follows ([HeldList.next]). */
    private suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> allPages(list: HeldList<P, R>, ask: suspend (P) -> Answer<R>): List<Answer<R>> {
        val answers = mutableListOf(ask(list.params))
        var loaded = list.applyTo(_state.value, answers)
        while (true) {
            val page = ask(list.next(loaded) ?: return answers)
            answers += page
            loaded = list.add(loaded, page.result)
        }
    }

    /** [state] with the [answers] of [allPages] as this list, current at the first one's `as_of_seq`. */
    private fun <P : KoeValueConvertible, R : KoeValueConvertible> HeldList<P, R>.applyTo(state: EngineState, answers: List<Answer<R>>): EngineState =
        answers.drop(1).fold(applyTo(state, answers.first().result, answers.first().asOfSeq)) { loaded, page -> add(loaded, page.result) }

    private suspend fun loadSessions(session: ProtocolSession): Boolean = loading(RpcMethods.SessionList) {
        val (result, asOfSeq) = session.ask(RpcMethods.SessionList, SessionListParams())
        update { it.withSessionList(result, asOfSeq) }
    }

    private suspend fun loadProjects(session: ProtocolSession): Boolean = loading(RpcMethods.ProjectList) {
        val (result, asOfSeq) = session.ask(RpcMethods.ProjectList, ProjectListParams())
        update { it.withProjectList(result, asOfSeq) }
    }

    /**
     * Each chat loaded before the gap (of [sessionIds], all when null) gets what it missed: `chat.history {after}`
     * from its forward cursor, page after page while `has_more` (its newest page when it has no cursor yet). True
     * when every one was filled.
     */
    private suspend fun fillChats(session: ProtocolSession, sessionIds: Set<String>? = null): Boolean {
        val loaded = _state.value.chats.filterValues { it.loaded }.filterKeys { sessionIds == null || it in sessionIds }
        var filled = true
        for ((sessionId, chat) in loaded) {
            filled = filled and loading(RpcMethods.ChatHistory) {
                var cursor = chat.forwardCursor
                for (page in 0 until maxGapPages) {
                    val direction = if (cursor == null) HistoryDirection.Newest else HistoryDirection.After
                    val result = session.call(RpcMethods.ChatHistory, ChatHistoryParams(sessionId = sessionId, after = cursor))
                    update { it.withHistory(sessionId, direction, result) }
                    if (result.reset == true || direction == HistoryDirection.Newest || !result.hasMore || result.cursor == null) break
                    cursor = result.cursor
                }
            }
        }
        return filled
    }

    /**
     * Watches [watch]'s chats (`chat.watch`) on the open session, or remembers it for the next one
     * ([SessionContinuity.watchChats]), and fills what a chat loaded earlier missed while it was not watched (Koe's
     * while the user was on the list): off the caller's lock (paging a chat's history can take a while), in the order
     * of the calls, and only while that session is still the open one (the next one catches up when it opens). A
     * watch whose call failed is logged, and sent again by the next one ([SessionContinuity.watchUnsent]).
     */
    suspend fun watchChats(watch: ChatWatchParams) {
        val generation = wholeChats.sending(watch)
        val session = link.session.value?.takeIf { it.state.value == SessionState.Open }
        if (!sendWatch(session, watch) || session == null) return
        scope.launch(start = CoroutineStart.UNDISPATCHED) {
            mutex.withLock { if (link.session.value === session) catchUp(session, watch, generation) }
        }
    }

    /** [watch] asked for over [session], or remembered without one; false when the call failed (logged). */
    private suspend fun sendWatch(session: ProtocolSession?, watch: ChatWatchParams): Boolean = try {
        link.continuity.watchChats(watch, session)
        true
    } catch (e: CallException) {
        logger.log("chat_watch_failed", "engine_id" to engineId, "error" to e::class.simpleName, "message" to e.message)
        false
    }

    /** [watch]'s chats arrive live: each loaded one that may have missed something gets it (`chat.history {after}`). */
    private suspend fun catchUp(session: ProtocolSession, watch: ChatWatchParams, generation: Long) {
        val missed = wholeChats.missing(watch, _state.value.chats.filterValues { it.loaded }.keys)
        if (missed.isEmpty() || fillChats(session, missed)) wholeChats.filled(watch, generation)
    }

    /** Runs a loading call; false when it failed (logged). */
    private suspend fun loading(method: RpcMethod<*, *>, block: suspend () -> Unit): Boolean = try {
        block()
        true
    } catch (e: CallException) {
        logger.log("state_load_failed", "engine_id" to engineId, "method" to method.name, "error" to e::class.simpleName, "message" to e.message)
        false
    }

    companion object {
        /** Events kept for slow collectors of [events]; the oldest go first (a screen reloads anyway). */
        private const val EVENT_BUFFER = 256

        /** 8 MiB: hours of a chatty process, far more than a screen shows. */
        private const val TERMINAL_MAX_BYTES = 8L * 1024 * 1024

        internal fun statusOf(state: ConnectionState, notice: ConnectionNotice?): EngineStatus = when {
            state is ConnectionState.Connected -> EngineStatus.Connected
            notice is ConnectionNotice.Failed -> when (notice.reason) {
                ConnectionReason.Unreachable -> EngineStatus.Unreachable
                ConnectionReason.PairAgain -> EngineStatus.Disconnected
                ConnectionReason.UpdateApp, ConnectionReason.UpdateEngine -> EngineStatus.Incompatible
            }
            state is ConnectionState.Disconnected -> EngineStatus.Disconnected
            notice == ConnectionNotice.Reconnecting -> EngineStatus.Reconnecting
            else -> EngineStatus.Connecting
        }
    }
}
