// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.testing.fixtures.KoeWireFixtures
import ai.koecode.koewire.ChatAssistant
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ChatPermission
import ai.koecode.koewire.ChatPermissionOutcome
import ai.koecode.koewire.ChatStatus
import ai.koecode.koewire.ChatStatusCode
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.ChatUpsert
import ai.koecode.koewire.ChatUser
import ai.koecode.koewire.ChatUserDelivery
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Message
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionChanges
import ai.koecode.koewire.SessionPatch
import ai.koecode.koewire.SessionRemoved
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.SessionUpsert
import ai.koecode.koewire.Text
import ai.koecode.koewire.ToolDetail

/** Small builders of KoeWire frames for the state tests. */
object KoeWire {
    const val S1 = "6f9619ff-8b86-d011-b42d-00c04fc964ff"
    const val S2 = "1b4e28ba-2fa1-11d2-883f-0016d3cca427"
    const val P1 = "c56a4180-65aa-42ec-a945-5fd21dec0538"

    private var nextSeq = 1000L

    /** A frame of [message] with the next `seq`. */
    fun event(message: Message, seq: Long = ++nextSeq): Frame = Frame(message, seq)

    fun session(
        id: String = S1,
        rev: Long = 1,
        name: String = "koecode",
        projectId: String? = P1,
        status: SessionStatus = SessionStatus.Running,
        activity: SessionActivity = SessionActivity.Idle,
        sortOrder: Long = 0,
    ) = KoeWireFixtures.session(id, rev, name, projectId, status, activity, sortOrder = sortOrder)

    fun project(id: String = P1, rev: Long = 1, name: String = "KoeCode") = KoeWireFixtures.project(id, rev, name)

    fun upsert(session: Session) = event(SessionUpsert(session))

    fun patch(
        rev: Long,
        changes: SessionChanges,
        unset: List<String>? = null,
        sessionId: String = S1,
        seq: Long = ++nextSeq,
    ) = event(SessionPatch(sessionId = sessionId, rev = rev, changes = changes, unset = unset), seq)

    fun removed(sessionId: String) = event(SessionRemoved(sessionId))

    fun item(
        id: String,
        rev: Long,
        ts: Long,
        kind: ChatItemKind,
        sessionId: String = S1,
        user: ChatUser? = null,
        assistant: ChatAssistant? = null,
        tool: ChatTool? = null,
        permission: ChatPermission? = null,
        status: ChatStatus? = null,
    ) = ChatItem(
        id = id,
        sessionId = sessionId,
        rev = rev,
        ts = ts,
        kind = kind,
        user = user,
        assistant = assistant,
        tool = tool,
        permission = permission,
        status = status,
    )

    fun chat(item: ChatItem) = event(ChatUpsert(item))

    fun userItem(id: String, ts: Long, text: String, delivery: ChatUserDelivery = ChatUserDelivery.Received, rev: Long = 1) =
        item(id, rev, ts, ChatItemKind.User, user = ChatUser(text = text, voice = false, delivery = delivery))

    fun assistantItem(id: String, ts: Long, text: String, rev: Long = 1) =
        item(id, rev, ts, ChatItemKind.Assistant, assistant = ChatAssistant(text))

    fun toolItem(id: String, ts: Long, state: ChatToolState, rev: Long, detail: ToolDetail? = null) = item(
        id,
        rev,
        ts,
        ChatItemKind.Tool,
        tool = ChatTool(
            toolUseId = id,
            name = "Bash",
            input = mapOf("command" to KoeValue.Str("go test ./...")),
            state = state,
            detail = detail,
        ),
    )

    fun permissionItem(toolUseId: String, ts: Long, rev: Long, outcome: ChatPermissionOutcome? = null) = item(
        "perm-$toolUseId",
        rev,
        ts,
        ChatItemKind.Permission,
        permission = ChatPermission(
            tool = "Bash",
            message = Text(code = "permission_run", args = mapOf("command" to KoeValue.Str("rm -rf build/")), text = "Run: rm -rf build/"),
            requestId = KoeWireFixtures.requestId(toolUseId),
            toolUseId = toolUseId,
            outcome = outcome,
        ),
    )

    fun statusItem(id: String, ts: Long, code: ChatStatusCode) =
        item(id, 1, ts, ChatItemKind.Status, status = ChatStatus(code))

    fun permission(toolUseId: String = "toolu_01ABC") =
        KoeWireFixtures.permission(tool = "Bash", toolUseId = toolUseId, words = "rm -rf build/", allowAlways = true)
}

/** Every frame of [frames], in order: what the store does one event at a time. */
fun EngineState.reduceAll(frames: Iterable<Frame>): EngineState = frames.fold(this) { state, frame -> state.reduce(frame) }
