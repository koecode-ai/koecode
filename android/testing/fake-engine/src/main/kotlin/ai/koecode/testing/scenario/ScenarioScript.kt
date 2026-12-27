// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.scenario

import ai.koecode.koewire.ChatAssistant
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ChatPermission
import ai.koecode.koewire.ChatPermissionOutcome
import ai.koecode.koewire.ChatStatus
import ai.koecode.koewire.ChatStatusCode
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.ChatUser
import ai.koecode.koewire.ChatUserDelivery
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PermissionAnswerParamsDecision
import ai.koecode.koewire.Project
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.ToolDetail
import ai.koecode.testing.fixtures.KoeWireFixtures
import java.util.UUID

/** One step of a host's answer to an action: a session or a chat item changes, a session comes or goes. */
sealed interface Beat {
    /** The session [sessionId] becomes [change] of itself (nothing when it is gone or nothing changes). */
    class SessionChange(val sessionId: String, val change: (Session) -> Session) : Beat

    /** The chat item [id] of [sessionId], new or changed: [fill] of the one held (an empty one of [kind] when new). */
    class Item(val sessionId: String, val id: String, val kind: ChatItemKind, val fill: (ChatItem) -> ChatItem) : Beat

    class SessionAdded(val session: Session) : Beat

    class SessionRemoved(val sessionId: String) : Beat
}

/** What a [Beat] did, for the host to tell in its protocol. */
sealed interface Applied {
    data class SessionChanged(val before: Session, val after: Session) : Applied

    data class ItemChanged(val before: ChatItem?, val after: ChatItem) : Applied

    data class SessionAdded(val session: Session) : Applied

    data class SessionRemoved(val session: Session) : Applied
}

/** An action the script refuses, with the reason a KoeWire engine gives (`not_found`, `conflict`, `invalid_params`). */
class ScenarioException(val reason: Reason, message: String) : Exception(message) {
    enum class Reason { NotFound, Conflict, InvalidParams }
}

/**
 * The script the fake engine plays: a [Scenario]'s state, changed only by [apply], and the
 * [Beat]s each action of the app gives. The fake engine tells every [Applied] in KoeWire ([ai.koecode.testing.engine.EngineScenario]).
 *
 * - `send`: the prompt is echoed (received, then delivered), the session works, the agent answers in
 *   markdown, and the session is idle again.
 * - `answerPermission`: the session stops waiting and works (told before the call's result, as the engine does, so
 *   its alert is withdrawn even if the client closes the connection right after), the permission item gets its
 *   outcome; allowed, the tool runs and succeeds; then an answer and idle.
 * - `answerQuestion`: one answer per question, in order; after the last the agent answers with the
 *   chosen labels and the session is idle.
 * - `cancel` (a `cancelled` status line, idle), `dismiss` (no unread answer), `close` (stopped), `start`
 *   (running), `clear` (a `session_started` line), `delete` (removed), `create` (a new idle session).
 *
 * Not thread-safe: the host calls it under its own lock.
 */
class ScenarioScript(val scenario: Scenario, private val clock: () -> Long = System::currentTimeMillis) {
    private val projects = LinkedHashMap<String, Project>()
    private val sessions = LinkedHashMap<String, Session>()
    private val chats = HashMap<String, LinkedHashMap<String, Tracked>>()
    private var changes = 0L
    private var counter = 0L

    /** An item and the change count when it last changed (`chat.history {after}`). */
    class Tracked(val item: ChatItem, val change: Long)

    init {
        scenario.projects.forEach { projects[it.id] = it }
        scenario.sessions.forEach { sessions[it.id] = it }
        for ((sessionId, items) in scenario.chats) {
            val chat = chat(sessionId)
            items.forEach { chat[it.id] = Tracked(it, ++changes) }
        }
    }

    // --- State ---------------------------------------------------------------------------------------

    val projectList: List<Project> get() = projects.values.toList()

    val sessionList: List<Session> get() = sessions.values.toList()

    fun session(sessionId: String): Session? = sessions[sessionId.lowercase()]

    /** [sessionId]'s chat, oldest first, with each item's change count. */
    fun chatOf(sessionId: String): List<Tracked> = chats[sessionId.lowercase()]?.values?.sortedBy { it.item.ts }.orEmpty()

    /** The change count of the last item that changed (0 before any). */
    val lastChange: Long get() = changes

    private fun chat(sessionId: String) = chats.getOrPut(sessionId) { LinkedHashMap() }

    /** [beat] done; null when it changed nothing. */
    fun apply(beat: Beat): Applied? = when (beat) {
        is Beat.SessionChange -> {
            val before = sessions[beat.sessionId]
            val after = before?.let { beat.change(it).stoppedIfStopped().copy(id = it.id, rev = it.rev) }
            if (before == null || after == before) {
                null
            } else {
                val next = after!!.copy(rev = before.rev + 1)
                sessions[before.id] = next
                Applied.SessionChanged(before, next)
            }
        }
        is Beat.Item -> {
            val chat = chat(beat.sessionId)
            val held = chat[beat.id]?.item
            val empty = held ?: ChatItem(id = beat.id, sessionId = beat.sessionId, rev = 0, ts = clock(), kind = beat.kind)
            val item = beat.fill(empty).copy(id = beat.id, sessionId = beat.sessionId, rev = (held?.rev ?: 0) + 1, ts = empty.ts, kind = beat.kind)
            chat[beat.id] = Tracked(item, ++changes)
            Applied.ItemChanged(held, item)
        }
        is Beat.SessionAdded -> {
            sessions[beat.session.id] = beat.session
            Applied.SessionAdded(beat.session)
        }
        is Beat.SessionRemoved -> sessions.remove(beat.sessionId)?.let {
            chats.remove(it.id)
            Applied.SessionRemoved(it)
        }
    }

    // --- Actions -------------------------------------------------------------------------------------

    /** `session.send`: the echo, a turn and its answer. A [messageId] already in the chat gives nothing (a resend). */
    fun send(sessionId: String, messageId: String, text: String): List<Beat> {
        val session = require(sessionId)
        if (chats[session.id]?.containsKey(messageId) == true) return emptyList()
        val id = session.id
        return listOf(
            Beat.Item(id, messageId, ChatItemKind.User) { it.copy(user = ChatUser(text = text, voice = false, delivery = ChatUserDelivery.Received)) },
            Beat.Item(id, messageId, ChatItemKind.User) { it.copy(user = it.user!!.copy(delivery = ChatUserDelivery.Delivered)) },
            Beat.SessionChange(id) { it.copy(status = SessionStatus.Running, activity = SessionActivity.Working, awaitingReplySince = null) },
            assistant(id, "Recibido: **${text.trim()}**. Hecho."),
            Beat.SessionChange(id) { it.copy(activity = SessionActivity.Idle, currentTool = null) },
        )
    }

    /**
     * `permission.answer` of the permission [sessionId] waits on ([requestId] must be it). On a question
     * only `deny` answers, as the engine's: it cancels the question.
     */
    fun answerPermission(sessionId: String, requestId: String, decision: PermissionAnswerParamsDecision): List<Beat> {
        val session = require(sessionId)
        val pending = session.pendingPermission ?: throw ScenarioException(ScenarioException.Reason.Conflict, "no permission waits in ${session.name}")
        if (requestId != pending.requestId) {
            throw ScenarioException(ScenarioException.Reason.Conflict, "the request waiting is ${pending.requestId}, not $requestId")
        }
        val id = session.id
        if (pending.question != null) {
            if (decision != PermissionAnswerParamsDecision.Deny) {
                throw ScenarioException(ScenarioException.Reason.Conflict, "${session.name} waits on a question: question.answer")
            }
            return listOf(
                Beat.SessionChange(id) { it.copy(pendingPermission = null, activity = SessionActivity.Working) },
                assistant(id, "De acuerdo, sigo sin esa respuesta."),
                Beat.SessionChange(id) { it.copy(activity = SessionActivity.Idle, currentTool = null) },
            )
        }
        val toolUse = pending.toolUseId ?: "tool-${++counter}"
        val outcome = when (decision) {
            PermissionAnswerParamsDecision.Allow -> ChatPermissionOutcome.Allowed
            PermissionAnswerParamsDecision.AllowAlways -> ChatPermissionOutcome.AllowedAlways
            else -> ChatPermissionOutcome.Denied
        }
        val allowed = outcome != ChatPermissionOutcome.Denied
        val beats = mutableListOf<Beat>(
            // First, so it is told before the call's result (BeatPlayer plays the first beat at once).
            Beat.SessionChange(id) {
                it.copy(pendingPermission = null, activity = SessionActivity.Working, currentTool = if (allowed) pending.tool else null)
            },
            Beat.Item(id, PERMISSION_PREFIX + toolUse, ChatItemKind.Permission) {
                val held = it.permission ?: ChatPermission(requestId = pending.requestId, tool = pending.tool, message = pending.message, toolUseId = pending.toolUseId)
                it.copy(permission = held.copy(outcome = outcome))
            },
        )
        if (allowed) {
            // The command: the scenarios' permissions are a permission_message, whose English is the command itself.
            val command = pending.message.text
            val input = mapOf("command" to KoeValue.Str(command))
            beats += Beat.Item(id, toolUse, ChatItemKind.Tool) {
                it.copy(tool = ChatTool(toolUseId = toolUse, name = pending.tool, input = input, state = ChatToolState.Running))
            }
            beats += Beat.Item(id, toolUse, ChatItemKind.Tool) {
                it.copy(tool = it.tool!!.copy(state = ChatToolState.Succeeded, detail = ToolDetail(primaryInfo = command, resultInfo = "ok")))
            }
            beats += assistant(id, "Hecho: `$command`.")
        } else {
            beats += assistant(id, "De acuerdo, no lo ejecuto.")
        }
        beats += Beat.SessionChange(id) { it.copy(activity = SessionActivity.Idle, currentTool = null) }
        return beats
    }

    /** `question.answer`: [optionIndex] for part [questionIndex], which must be the current one, of the question [requestId]. */
    fun answerQuestion(sessionId: String, requestId: String, questionIndex: Long, optionIndex: Long): List<Beat> {
        val session = require(sessionId)
        val pending = session.pendingPermission
        val question = pending?.question ?: throw ScenarioException(ScenarioException.Reason.Conflict, "no question waits in ${session.name}")
        if (requestId != pending.requestId) {
            throw ScenarioException(ScenarioException.Reason.Conflict, "the question waiting is ${pending.requestId}, not $requestId")
        }
        if (questionIndex != question.currentIndex) {
            throw ScenarioException(ScenarioException.Reason.Conflict, "question $questionIndex is not the current one (${question.currentIndex})")
        }
        val item = question.questions.getOrNull(questionIndex.toInt())
            ?: throw ScenarioException(ScenarioException.Reason.Conflict, "no question $questionIndex")
        if (optionIndex !in item.options.indices.map { it.toLong() }) {
            throw ScenarioException(ScenarioException.Reason.InvalidParams, "question $questionIndex has no option $optionIndex")
        }
        val id = session.id
        val answers = question.answers + optionIndex
        if (answers.size < question.questions.size) {
            return listOf(
                Beat.SessionChange(id) {
                    it.copy(pendingPermission = pending.copy(question = question.copy(currentIndex = questionIndex + 1, answers = answers)))
                },
            )
        }
        val labels = question.questions.zip(answers) { q, a -> q.options[a.toInt()].label }
        return listOf(
            Beat.SessionChange(id) { it.copy(pendingPermission = null, activity = SessionActivity.Working) },
            assistant(id, "Elegido: ${labels.joinToString(", ")}."),
            Beat.SessionChange(id) { it.copy(activity = SessionActivity.Idle, currentTool = null) },
        )
    }

    /** `session.cancel`: the turn stops (a `cancelled` line), and nothing waits any more. */
    fun cancel(sessionId: String): List<Beat> {
        val id = require(sessionId).id
        return listOf(
            Beat.Item(id, nextId("st"), ChatItemKind.Status) { it.copy(status = ChatStatus(code = ChatStatusCode.Cancelled, text = CANCELLED_TEXT)) },
            Beat.SessionChange(id) { it.copy(activity = SessionActivity.Idle, currentTool = null, pendingPermission = null) },
        )
    }

    /** `session.dismiss`: the unread answer is read. */
    fun dismiss(sessionId: String): List<Beat> = listOf(Beat.SessionChange(require(sessionId).id) { it.copy(awaitingReplySince = null) })

    /**
     * `session.set_koe_footprint`: [koe] gives the session to Koe (`koe_footprint` `koe`), otherwise the user takes it
     * (`taken_by_user`). Only for a running session.
     */
    fun setKoeFootprint(sessionId: String, koe: Boolean): List<Beat> {
        val session = require(sessionId)
        if (session.status != SessionStatus.Running) throw ScenarioException(ScenarioException.Reason.Conflict, "${session.name} is not running")
        val footprint = if (koe) ai.koecode.koewire.SessionKoeFootprint.Koe else ai.koecode.koewire.SessionKoeFootprint.TakenByUser
        return listOf(Beat.SessionChange(session.id) { it.copy(koeFootprint = footprint, koeFootprintAt = System.currentTimeMillis()) })
    }

    /** `session.close`: the agent stops; the session stays. */
    fun close(sessionId: String): List<Beat> = listOf(Beat.SessionChange(require(sessionId).id) { it.copy(status = SessionStatus.Stopped) })

    /** `session.start`: the agent runs again. */
    fun start(sessionId: String): List<Beat> = listOf(Beat.SessionChange(require(sessionId).id) { it.copy(status = SessionStatus.Running) })

    /** `session.clear`: a new conversation (a `session_started` line). */
    fun clear(sessionId: String): List<Beat> {
        val id = require(sessionId).id
        return listOf(
            Beat.SessionChange(id) { it.copy(activity = SessionActivity.Idle, currentTool = null, pendingPermission = null, awaitingReplySince = null) },
            Beat.Item(id, nextId("st"), ChatItemKind.Status) { it.copy(status = ChatStatus(code = ChatStatusCode.SessionStarted)) },
        )
    }

    /** `session.delete`: the session goes. */
    fun delete(sessionId: String): List<Beat> = listOf(Beat.SessionRemoved(require(sessionId).id))

    /** `session.create`: a new idle agent session in [projectId]. */
    fun create(projectId: String, name: String?): Session {
        val project = projects[projectId.lowercase()] ?: throw ScenarioException(ScenarioException.Reason.NotFound, "no project $projectId")
        val path = project.rootDirectory ?: "~"
        return KoeWireFixtures.session(
            id = UUID.randomUUID().toString(),
            name = name?.takeIf { it.isNotBlank() } ?: project.name.lowercase(),
            projectId = project.id,
            path = path,
            fullPath = path,
            sortOrder = (sessions.values.maxOfOrNull { it.sortOrder } ?: -1) + 1,
        )
    }

    private fun require(sessionId: String): Session =
        sessions[sessionId.lowercase()] ?: throw ScenarioException(ScenarioException.Reason.NotFound, "no session $sessionId")

    private fun assistant(sessionId: String, text: String): Beat =
        Beat.Item(sessionId, nextId("a"), ChatItemKind.Assistant) { it.copy(assistant = ChatAssistant(text = text)) }

    private fun nextId(prefix: String) = "$prefix-${++counter}"

    companion object {
        const val PERMISSION_PREFIX = "perm-"

        /** The English fallback of a `cancelled` line, as engines write it (protocol/schema/koewire fixtures). */
        const val CANCELLED_TEXT = "Interrupted by the user"

        /** A stopped agent does nothing: no activity, tool, permission or subagents left. */
        fun Session.stoppedIfStopped(): Session = if (status != SessionStatus.Stopped) this else copy(
            activity = SessionActivity.Idle,
            turnOrigin = null,
            currentTool = null,
            pendingPermission = null,
            activeSubagentIds = emptyList(),
        )
    }
}
