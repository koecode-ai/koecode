// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.connection.SessionDiff
import ai.koecode.koewire.ChatAssistant
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ChatHistoryResult
import ai.koecode.koewire.ChatUpsert
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.ProjectListResult
import ai.koecode.koewire.QueueWaiting
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethod
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.KoeEnsureResult
import ai.koecode.koewire.SessionCreateResult
import ai.koecode.koewire.SessionListResult
import ai.koecode.koewire.SessionQueueChanged
import ai.koecode.koewire.SessionQueueResult
import ai.koecode.koewire.SessionRemoved
import ai.koecode.koewire.SessionSendResult
import ai.koecode.koewire.SessionOpenViewResult
import ai.koecode.koewire.SessionUpsert
import ai.koecode.koewire.SessionView
import ai.koecode.koewire.params
import ai.koecode.testing.engine.domain.FakeDomain
import ai.koecode.testing.scenario.Applied
import ai.koecode.testing.scenario.Beat
import ai.koecode.testing.scenario.BeatPlayer
import ai.koecode.testing.scenario.QueuedMessage
import ai.koecode.testing.scenario.Scenario
import ai.koecode.testing.scenario.ScenarioException
import ai.koecode.testing.scenario.ScenarioScript
import java.io.Closeable
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors

/**
 * A [Scenario] served by a [FakeEngine] in KoeWire: the state the app loads and the RPCs that
 * change it, played by a [ScenarioScript] whose beats a [BeatPlayer] tells in KoeWire.
 *
 * - `session.list` / `project.list`: the script's state with the engine's current `seq`, taken together;
 * - `chat.history`: pages of [pageSize] (or `limit`), oldest first. The cursor `c:<start>:<change>` goes
 *   back from `start` (`before`) and forward from the change count `change` (`after`: the items created
 *   or changed since);
 * - `session.send` (its item is the prompt, `item_id` = `message_id`), `permission.answer`,
 *   `question.answer`, `session.cancel` / `dismiss` / `close` / `start` / `clear` / `delete` / `create`:
 *   their beats, each told as `session.patch` (the changed fields, the next `rev`), `chat.upsert` (only
 *   to the connections watching that session: [FakeEngine] honours `chat.watch`), `session.upsert` or
 *   `session.removed`;
 * - `session.set_koe_footprint`: gives the session to Koe (`koe_footprint` `koe`) or takes it back (`taken_by_user`);
 * - the engine's alerts follow the sessions ([ai.koecode.testing.engine.domain.FakeAlerts.follow]);
 * - `session.queue`: the messages still waiting for the session ([Scenario.queues]); [deliverNext] hands it the
 *   next one: `session.queue_changed` with the rest (the new head waiting for the turn's end), its
 *   `queued_messages` one less (absent at none) and the message in its chat;
 * - a refused action gets `not_found`, `conflict` or `invalid_params`;
 * - every session that runs has its agent's terminal ([FakeEngine.agentTerminals], `slot: agent`), closed
 *   (`terminal.closed {exited}`) when the session stops or goes away; the device it is open on is the session's
 *   `agent_terminal_open_on`, patched as it changes (a take, `terminal.release`);
 * - `session.open_view`: a device that shows a session in the terminal (the view its user last chose there with Chat
 *   or Terminal, else the one it sends) gets its agent terminal, from whichever device had it (engine/docs/protocol.md,
 *   «Terminals: open on one device»).
 *
 * [reset] starts the scenario over (the emulator's tests, between runs).
 */
class EngineScenario(
    val engine: FakeEngine,
    private val scenario: Scenario,
    private val delayMs: Long = 0,
    private val pageSize: Int = 50,
    /** The project areas the engine serves, given the scenario's demo data (and again on [reset]). */
    private val domain: FakeDomain? = null,
) : Closeable {
    private val lock = Any()

    /** The script being played (its state). */
    @Volatile private var script = ScenarioScript(scenario)

    @Volatile private var player = BeatPlayer(script, lock, delayMs, ::tell)

    /** Where the sessions' agent terminals go, told as patches in order, off the terminals' lock. */
    private val owners: ExecutorService = Executors.newSingleThreadExecutor { r -> Thread(r, "scenario-terminal-owners").apply { isDaemon = true } }

    /** The view each device's user last chose for each session (device, session in lower case), under [lock]. */
    private val chosenViews = HashMap<Pair<String, String>, SessionView>()

    /** The messages still waiting for each session, in delivery order (under [lock]). */
    private var queues = scenario.queues.mapValues { it.value.toMutableList() }.toMutableMap()

    init {
        domain?.seed(scenario)
        synchronized(lock) {
            engine.agentTerminals.follow(script.sessionList)
            domain?.alerts?.follow(script.sessionList)
        }
        handle(RpcMethods.SessionList) { _ -> synchronized(lock) { SessionListResult(sessions = script.sessionList) } }
        handle(RpcMethods.ProjectList) { _ -> synchronized(lock) { ProjectListResult(projects = script.projectList) } }
        handle(RpcMethods.SessionQueue) { p ->
            synchronized(lock) {
                if (script.session(p.sessionId) == null) throw ScenarioException(ScenarioException.Reason.NotFound, "no session ${p.sessionId}")
                SessionQueueResult(entries = queues[p.sessionId.lowercase()].orEmpty().map { it.entry })
            }
        }
        handle(RpcMethods.ChatHistory) { p -> synchronized(lock) { history(p.sessionId, p.before, p.after, p.limit?.toInt() ?: pageSize) } }
        handle(RpcMethods.SessionSend) { p ->
            play { send(p.sessionId, p.messageId, p.text) }
            synchronized(lock) { engine.sessionSends += p }
            SessionSendResult(itemId = p.messageId)
        }
        action(RpcMethods.PermissionAnswer) { p -> answerPermission(p.sessionId, p.requestId, p.decision) }
        action(RpcMethods.QuestionAnswer) { p -> answerQuestion(p.sessionId, p.requestId, p.questionIndex, p.optionIndex) }
        action(RpcMethods.SessionCancel) { p -> cancel(p.sessionId) }
        action(RpcMethods.SessionDismiss) { p -> dismiss(p.sessionId) }
        action(RpcMethods.SessionClose) { p -> close(p.sessionId) }
        action(RpcMethods.SessionStart) { p -> start(p.sessionId) }
        action(RpcMethods.SessionClear) { p -> clear(p.sessionId) }
        action(RpcMethods.SessionDelete) { p -> delete(p.sessionId) }
        action(RpcMethods.SessionSetKoeFootprint) { p -> setKoeFootprint(p.sessionId, p.koe) }
        engine.agentTerminals.onOpenDevice = { sessionId, from, to ->
            owners.execute {
                synchronized(lock) {
                    // A take is the taker's Terminal; going to none, the chat of the device that had it.
                    if (to != null) chosenViews[to to sessionId.lowercase()] = SessionView.Terminal
                    else if (from != null) chosenViews[from to sessionId.lowercase()] = SessionView.Chat
                }
                setAgentTerminalOpenOn(sessionId, to)
            }
        }
        engine.onRpc(RpcMethods.SessionOpenView.name) { connection, rpc ->
            val p = rpc.params(RpcMethods.SessionOpenView)
            val device = connection.terminalDeviceId
            val opens = synchronized(lock) {
                val session = script.session(p.sessionId) ?: throw FakeRpcError(RpcErrorCode.NotFound, "no session ${p.sessionId}")
                device != null && (chosenViews[device to p.sessionId.lowercase()] ?: p.view) == SessionView.Terminal &&
                    session.agentTerminalOpenOn != device
            }
            if (opens && device != null) {
                engine.agentTerminals.openAway(p.sessionId, device, connection.terminalDevice)
                setAgentTerminalOpenOn(p.sessionId, device)
            }
            val here = device != null && synchronized(lock) { script.session(p.sessionId)?.agentTerminalOpenOn } == device
            FakeEngine.RpcAnswer.Result(SessionOpenViewResult(if (here) SessionView.Terminal else SessionView.Chat))
        }
        scenario.initialKoe?.let { koe ->
            handle(RpcMethods.KoeEnsure) { _ ->
                synchronized(lock) {
                    val existing = script.session(koe.id)
                    if (existing == null) script.apply(Beat.SessionAdded(koe))?.let(::tell)
                    KoeEnsureResult(session = existing ?: koe, created = existing == null)
                }
            }
        }
        handle(RpcMethods.SessionCreate) { p ->
            val session = synchronized(lock) { script.create(p.projectId, p.name) }
            play(listOf(Beat.SessionAdded(session)))
            SessionCreateResult(session = session)
        }
    }

    /** [sessionId]'s agent terminal is open on [device] now (null: none): its `session.patch`, when it changes. */
    private fun setAgentTerminalOpenOn(sessionId: String, device: String?) {
        val changes = synchronized(lock) { script.session(sessionId)?.agentTerminalOpenOn != device && script.session(sessionId) != null }
        if (changes) play(listOf(Beat.SessionChange(sessionId) { it.copy(agentTerminalOpenOn = device) }))
    }

    /** The script being played (its state, for the tests). */
    val current: ScenarioScript get() = script

    /** Starts the scenario over and drops the connections, so that clients load it again. */
    fun reset() {
        domain?.seed(scenario)
        synchronized(lock) {
            player.close()
            script = ScenarioScript(scenario)
            player = BeatPlayer(script, lock, delayMs, ::tell)
            queues = scenario.queues.mapValues { it.value.toMutableList() }.toMutableMap()
            chosenViews.clear()
        }
        engine.dropConnections()
        synchronized(lock) {
            engine.agentTerminals.follow(script.sessionList)
            domain?.alerts?.follow(script.sessionList)
        }
    }

    /**
     * Hands [sessionId] the next message waiting for it: `session.queue_changed` with the rest, then its
     * `queued_messages` and the delivered message in its chat. False when none waits.
     */
    fun deliverNext(sessionId: String): Boolean {
        val id = sessionId.lowercase()
        val beats = synchronized(lock) {
            val waiting = queues[id]
            if (waiting.isNullOrEmpty()) return false
            val next: QueuedMessage = waiting.removeAt(0)
            if (waiting.isNotEmpty()) waiting[0] = waiting[0].copy(entry = waiting[0].entry.copy(waiting = QueueWaiting.TurnEnd))
            engine.emit(SessionQueueChanged(sessionId = id, entries = waiting.map { it.entry }))
            val left = waiting.size.toLong().takeIf { it > 0 }
            listOf(
                Beat.SessionChange(id) { it.copy(queuedMessages = left) },
                Beat.Item(id, next.delivered.id, next.delivered.kind) { empty -> next.delivered.copy(ts = empty.ts) },
            )
        }
        play(beats)
        return true
    }

    override fun close() {
        owners.shutdownNow()
        player.close()
    }

    /** Plans an action on the script (under the lock) and plays its beats. */
    /** Reuse an item id to stream successive revisions at UI checkpoints. */
    fun reply(sessionId: String, itemId: String, text: String) {
        synchronized(lock) {
            checkNotNull(script.session(sessionId))
            script.apply(Beat.Item(sessionId, itemId, ChatItemKind.Assistant) {
                it.copy(assistant = ChatAssistant(text = text))
            })?.let(::tell)
        }
    }

    private fun play(plan: ScenarioScript.() -> List<Beat>) = play(synchronized(lock) { script.plan() })

    private fun play(beats: List<Beat>) = player.play(beats)

    // --- KoeWire ------------------------------------------------------------------------------------------

    /** Tells [applied] (under the scenario's lock); a session that stops or goes away closes its agent terminal after. */
    private fun tell(applied: Applied) {
        when (applied) {
            is Applied.SessionChanged -> engine.emit(SessionDiff(applied.before, applied.after).patch(applied.after.id, applied.after.rev))
            is Applied.ItemChanged -> engine.emit(ChatUpsert(item = applied.after))
            is Applied.SessionAdded -> engine.emit(SessionUpsert(session = applied.session))
            is Applied.SessionRemoved -> engine.emit(SessionRemoved(sessionId = applied.session.id))
        }
        engine.agentTerminals.apply(applied)
        // The engine decides the alerts from the sessions: a wait that begins or ends is told or withdrawn.
        domain?.alerts?.follow(script.sessionList)
    }

    private fun history(sessionId: String, before: String?, after: String?, limit: Int): ChatHistoryResult {
        if (script.session(sessionId) == null) throw ScenarioException(ScenarioException.Reason.NotFound, "no session $sessionId")
        val chat = script.chatOf(sessionId)
        val size = limit.coerceIn(1, 500)
        val mark = script.lastChange
        return when {
            after != null -> {
                val since = cursorChange(after)
                val changed = chat.filter { it.change > since }.sortedBy { it.change }
                val page = changed.take(size)
                ChatHistoryResult(
                    items = page.map { it.item }.sortedBy { it.ts },
                    hasMore = changed.size > page.size,
                    cursor = "c:0:${page.lastOrNull()?.change ?: since}",
                )
            }
            else -> {
                val end = before?.let { cursorStart(it).coerceIn(0, chat.size) } ?: chat.size
                val start = maxOf(0, end - size)
                val page = chat.subList(start, end)
                ChatHistoryResult(
                    items = page.map { it.item },
                    hasMore = start > 0,
                    cursor = if (page.isEmpty() && before != null) null else "c:$start:$mark",
                )
            }
        }
    }

    private fun cursorStart(cursor: String): Int = cursorPart(cursor, 1).toInt()

    private fun cursorChange(cursor: String): Long = cursorPart(cursor, 2)

    private fun cursorPart(cursor: String, index: Int): Long =
        cursor.split(':').getOrNull(index)?.toLongOrNull() ?: throw ScenarioException(ScenarioException.Reason.InvalidParams, "bad cursor $cursor")

    // --- Handlers ------------------------------------------------------------------------------------

    private fun <P : KoeValueConvertible> action(method: RpcMethod<P, *>, plan: ScenarioScript.(P) -> List<Beat>) {
        engine.onRpc(method.name) { _, rpc ->
            refusedAsRpcError {
                val params = rpc.params(method)
                play { plan(params) }
                FakeEngine.RpcAnswer.Result(emptyMap<String, KoeValue>())
            }
        }
    }

    private fun <P : KoeValueConvertible, R : KoeValueConvertible> handle(method: RpcMethod<P, R>, block: (P) -> R) =
        engine.handle(method) { p -> refusedAsRpcError { block(p) } }

    /** [block], with a refused action as the engine's error. */
    private fun <T> refusedAsRpcError(block: () -> T): T = try {
        block()
    } catch (e: ScenarioException) {
        val code = when (e.reason) {
            ScenarioException.Reason.NotFound -> RpcErrorCode.NotFound
            ScenarioException.Reason.Conflict -> RpcErrorCode.Conflict
            ScenarioException.Reason.InvalidParams -> RpcErrorCode.InvalidParams
        }
        throw FakeRpcError(code, e.message ?: code.rawValue)
    }
}
