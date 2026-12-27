// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.fixtures

import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.KnowledgeAuthor
import ai.koecode.koewire.KnowledgeEntry
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.PermissionOption
import ai.koecode.koewire.PermissionOptionKind
import ai.koecode.koewire.Project
import ai.koecode.koewire.ProjectProcess
import ai.koecode.koewire.ProjectProcessState
import ai.koecode.koewire.ProviderCapability
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionKind
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskPriority
import ai.koecode.koewire.TaskStatus
import ai.koecode.koewire.Text
import ai.koecode.koewire.TurnOrigin

/**
 * Builders of KoeWire objects for the tests of every module (core:connection, core:state, the app) and the
 * fake engine's scenarios: one way to build a session, a project, a task, a knowledge entry or a process,
 * so a change of the schema is fixed once. Each module's own builders give their defaults and call these.
 */
object KoeWireFixtures {
    /** An agent session, in folder `~/<name>` unless [path] says, with what a test usually varies as parameters. */
    fun session(
        id: String,
        rev: Long = 1,
        name: String = id,
        projectId: String? = null,
        status: SessionStatus = SessionStatus.Running,
        activity: SessionActivity = SessionActivity.Idle,
        pending: PendingPermission? = null,
        awaitingSince: Long? = null,
        sortOrder: Long = 0,
        turnOrigin: TurnOrigin? = null,
        path: String = "~/$name",
        fullPath: String = "/home/dev/$name",
    ) = Session(
        id = id,
        rev = rev,
        name = name,
        kind = SessionKind.Agent,
        provider = AgentProvider.ClaudeCode,
        providerCapabilities = listOf(ProviderCapability.PtyTerminal, ProviderCapability.AgentTerminal, ProviderCapability.AskUserQuestion),
        projectId = projectId,
        path = path,
        fullPath = fullPath,
        sortOrder = sortOrder,
        isOrchestrator = false,
        status = status,
        activity = activity,
        activeSubagentIds = emptyList(),
        pendingPermission = pending,
        awaitingReplySince = awaitingSince,
        holdingPeerMessage = false,
        turnOrigin = turnOrigin,
    )

    /** The request the fixtures give the call [toolUseId]. */
    fun requestId(toolUseId: String): String = "r-$toolUseId"

    /** A prompt the agent waits on, its message [words] as the engine sends a CLI's own (`permission_message`). */
    fun permission(tool: String, toolUseId: String?, words: String, allowAlways: Boolean) =
        PendingPermission(requestId = requestId(toolUseId ?: tool), toolUseId = toolUseId, tool = tool, message = permissionMessage(words), allowAlways = allowAlways, options = permissionOptions(allowAlways))

    /** The options of a permission: allow, always when [allowAlways], and reject. */
    fun permissionOptions(allowAlways: Boolean): List<PermissionOption> = listOfNotNull(
        PermissionOption("allow_once", PermissionOptionKind.AllowOnce),
        PermissionOption("allow_always", PermissionOptionKind.AllowAlways).takeIf { allowAlways },
        PermissionOption("reject_once", PermissionOptionKind.RejectOnce),
    )

    /** `PendingPermission.message` with [words]: the code `permission_message`, whose English is the words. */
    fun permissionMessage(words: String) = Text(code = "permission_message", args = mapOf("message" to KoeValue.Str(words)), text = words)

    /** A project with a folder icon. */
    fun project(id: String, rev: Long = 1, name: String = id, color: String = "#E8743B") =
        Project(id = id, rev = rev, name = name, color = color, icon = "folder")

    /** A task, pending, with no priority and created at 0 unless told otherwise. */
    fun task(
        id: String,
        title: String = "Tarea $id",
        status: TaskStatus = TaskStatus.Pending,
        priority: TaskPriority = TaskPriority.None,
        area: String? = null,
        notes: String? = null,
        resolution: String? = null,
    ) = Task(id = id, title = title, status = status, priority = priority, createdAt = 0, notes = notes, resolution = resolution, area = area)

    /** A knowledge entry: a reviewed note by the user, created and changed at 0, unless told otherwise. */
    fun knowledgeEntry(
        id: String,
        title: String = "Entrada $id",
        kind: KnowledgeKind = KnowledgeKind.Note,
        description: String = "",
        tags: List<String> = emptyList(),
        slug: String = id,
        createdAt: Long = 0,
        updatedAt: Long = createdAt,
        author: KnowledgeAuthor = KnowledgeAuthor.User,
        authorSession: String? = null,
        reviewed: Boolean = true,
    ) = KnowledgeEntry(
        id = id, kind = kind, slug = slug, title = title, description = description, tags = tags,
        createdAt = createdAt, updatedAt = updatedAt, author = author, authorSession = authorSession, reviewed = reviewed,
    )

    /** A project's process, `idle` and created at 0 unless told otherwise; its command runs its [name]. */
    fun process(
        id: String,
        projectId: String,
        name: String = id,
        command: String = "npm run ${name.lowercase()}",
        state: ProjectProcessState = ProjectProcessState.Idle,
        rev: Long = 1,
        folder: String? = null,
        url: String? = null,
        startedAt: Long? = null,
        pid: Long? = null,
    ) = ProjectProcess(
        id = id, projectId = projectId, rev = rev, name = name, command = command, folder = folder, url = url, createdAt = 0,
        state = state, startedAt = startedAt, pid = pid,
    )
}
