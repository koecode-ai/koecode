// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskAreaCount
import ai.koecode.koewire.TaskPriority
import ai.koecode.koewire.TaskScope
import ai.koecode.koewire.TaskStatus
import ai.koecode.koewire.TaskCreateResult
import ai.koecode.koewire.TaskDeleteResult
import ai.koecode.koewire.TaskGetResult
import ai.koecode.koewire.TaskListResult
import ai.koecode.koewire.TaskRemoved
import ai.koecode.koewire.TaskReorderResult
import ai.koecode.koewire.TaskReordered
import ai.koecode.koewire.TaskUpdateResult
import ai.koecode.koewire.TaskUpsert
import ai.koecode.koewire.params
import ai.koecode.testing.engine.FakeEngine
import ai.koecode.testing.engine.FakeEngine.RpcAnswer
import ai.koecode.testing.engine.FakeRpcError
import java.util.UUID

/**
 * The tasks of a [FakeEngine], kept in memory, with the semantics the schema gives
 * `task.list` / `create` / `update` / `delete` / `reorder` (protocol/schema/koewire/rpc/task.*.json): each change is
 * also told as its event (`task.upsert`, `.removed`, `.reordered`), and a list carries the `seq` it is
 * current at. [seed] gives a scope its tasks.
 */
class FakeTasks(
    private val engine: FakeEngine,
    /** Milliseconds since 1970, for `created_at` and the status dates. */
    private val wallClock: () -> Long = System::currentTimeMillis,
) {
    /** A scope: its kind and its project or session id. */
    data class Scope(val kind: TaskScope, val id: String)

    // Changes and their events under one lock: a list's `seq` covers exactly the changes in it.
    private val lock = Any()
    private val lists = LinkedHashMap<Scope, MutableList<Task>>()

    /** The `task_area` of the scope's sessions, which `task.list` also counts among its areas. */
    @Volatile var sessionAreas: (Scope) -> List<String> = { emptyList() }

    /** How many tasks a page has (the engine's default). */
    @Volatile var pageSize: Int = 100

    init {
        engine.onRpc(RpcMethods.TaskList.name) { _, rpc ->
            val p = rpc.params(RpcMethods.TaskList)
            synchronized(lock) {
                val scope = Scope(p.scope, p.scopeId)
                val all = lists[scope].orEmpty()
                val shown = if (p.area != null) all.filter { it.area.equals(p.area, ignoreCase = true) } else all
                val whole = TaskListResult(tasks = shown.toList(), areas = areas(scope))
                RpcAnswer.Result(page(whole, p.cursor, p.limit?.toInt() ?: pageSize))
            }
        }
        engine.handle(RpcMethods.TaskGet) { p ->
            synchronized(lock) {
                val (scope, index) = find(p.scope?.let { Scope(it, p.scopeId.orEmpty()) }, p.taskId)
                    ?: throw FakeRpcError(RpcErrorCode.NotFound, "no task ${p.taskId}")
                TaskGetResult(scope = scope.kind, scopeId = scope.id, task = lists.getValue(scope)[index])
            }
        }
        engine.handle(RpcMethods.TaskCreate) { p ->
            synchronized(lock) {
                val scope = Scope(p.scope, p.scopeId)
                val task = Task(
                    id = UUID.randomUUID().toString(),
                    title = requiredTitle(p.title),
                    status = TaskStatus.Pending,
                    priority = p.priority ?: TaskPriority.None,
                    createdAt = wallClock(),
                    notes = p.notes?.trim()?.ifEmpty { null },
                    area = spelling(scope, p.area),
                )
                lists.getOrPut(scope) { mutableListOf() } += task
                engine.emit(TaskUpsert(scope = scope.kind, scopeId = scope.id, task = task, finished = finishedByArea(lists.getValue(scope))))
                TaskCreateResult(task = task)
            }
        }
        engine.handle(RpcMethods.TaskUpdate) { p ->
            synchronized(lock) {
                val (scope, index) = find(p.scope?.let { Scope(it, p.scopeId.orEmpty()) }, p.taskId)
                    ?: throw FakeRpcError(RpcErrorCode.NotFound, "no task ${p.taskId}")
                val list = lists.getValue(scope)
                var task = list[index]
                p.title?.let { task = task.copy(title = requiredTitle(it)) }
                p.status?.let { task = withStatus(task, it) }
                p.priority?.let { task = task.copy(priority = it) }
                p.notes?.let { task = task.copy(notes = it.trim().ifEmpty { null }) }
                p.resolution?.let { task = task.copy(resolution = it.trim().ifEmpty { null }) }
                p.area?.let { task = task.copy(area = spelling(scope, it)) }
                list[index] = task
                engine.emit(TaskUpsert(scope = scope.kind, scopeId = scope.id, task = task, finished = finishedByArea(lists.getValue(scope))))
                TaskUpdateResult(scope = scope.kind, scopeId = scope.id, task = task)
            }
        }
        engine.handle(RpcMethods.TaskDelete) { p ->
            synchronized(lock) {
                val scope = p.scope?.let { Scope(it, p.scopeId.orEmpty()) }
                    ?: p.taskIds.firstNotNullOfOrNull { id -> find(null, id)?.first }
                    ?: throw FakeRpcError(RpcErrorCode.NotFound, "none of the tasks exists")
                val list = lists[scope].orEmpty().toMutableList()
                val deleted = p.taskIds.filter { id -> list.any { it.id == id } }
                if (deleted.isEmpty()) throw FakeRpcError(RpcErrorCode.NotFound, "none of the tasks exists")
                lists[scope] = list.filterNot { it.id in deleted }.toMutableList()
                engine.emit(TaskRemoved(scope = scope.kind, scopeId = scope.id, taskIds = deleted, finished = finishedByArea(lists.getValue(scope))))
                TaskDeleteResult(scope = scope.kind, scopeId = scope.id, taskIds = deleted)
            }
        }
        engine.handle(RpcMethods.TaskReorder) { p ->
            synchronized(lock) {
                val scope = Scope(p.scope, p.scopeId)
                val list = lists[scope] ?: return@synchronized TaskReorderResult(reordered = false)
                val places = list.withIndex().filter { (_, task) -> task.id in p.taskIds }.map { it.index }
                val valid = p.taskIds.toSet().size == p.taskIds.size &&
                    places.size == p.taskIds.size && places.all { list[it].status == TaskStatus.Pending }
                if (!valid) return@synchronized TaskReorderResult(reordered = false)
                val moved = p.taskIds.map { id -> list.first { it.id == id } }
                places.forEachIndexed { i, place -> list[place] = moved[i] }
                engine.emit(TaskReordered(scope = scope.kind, scopeId = scope.id, taskIds = list.filterNot(::isFinished).map { it.id }))
                TaskReorderResult(reordered = true)
            }
        }
    }

    /** Gives [scope] these tasks, replacing its list (no event: the clients load it). */
    fun seed(scope: Scope, tasks: List<Task>) = synchronized(lock) { lists[scope] = tasks.toMutableList() }

    /** [whole] by pages, as the engine: the open ones first, then the last finished, without their long texts. */
    private fun page(whole: TaskListResult, cursor: String?, limit: Int): TaskListResult {
        val (finished, open) = whole.tasks.partition(::isFinished)
        val ordered = open + finished.sortedByDescending { it.completedAt ?: it.createdAt }
        val from = cursor?.toInt() ?: 0
        val end = minOf(from + limit, ordered.size)
        return whole.copy(
            tasks = ordered.subList(from, end).map { task ->
                task.copy(notes = null, resolution = null, hasNotes = task.notes?.let { true }, resolutionExcerpt = task.resolution?.take(280))
            },
            cursor = end.takeIf { it < ordered.size }?.toString(),
            finished = finishedByArea(whole.tasks),
        )
    }

    /** How many finished tasks each area has. */
    private fun finishedByArea(tasks: List<Task>): List<TaskAreaCount> =
        tasks.filter(::isFinished).groupBy { it.area?.lowercase() }.map { (_, same) -> TaskAreaCount(area = same.first().area, count = same.size.toLong()) }

    private fun isFinished(task: Task): Boolean = task.status == TaskStatus.Done || task.status == TaskStatus.Verified

    private fun areas(scope: Scope): List<String> =
        (lists[scope].orEmpty().mapNotNull { it.area } + sessionAreas(scope))
            .distinctBy { it.lowercase() }
            .sortedWith(String.CASE_INSENSITIVE_ORDER)

    /** [area] trimmed, with the spelling the scope already uses; blank is general (null). */
    private fun spelling(scope: Scope, area: String?): String? {
        val trimmed = area?.trim().orEmpty()
        if (trimmed.isEmpty()) return null
        return areas(scope).firstOrNull { it.equals(trimmed, ignoreCase = true) } ?: trimmed
    }

    private fun find(scope: Scope?, taskId: String): Pair<Scope, Int>? {
        val candidates = if (scope != null) listOf(scope) else lists.keys.toList()
        for (candidate in candidates) {
            val index = lists[candidate]?.indexOfFirst { it.id == taskId } ?: -1
            if (index >= 0) return candidate to index
        }
        return null
    }

    /** The status with its dates (task.update): `done` sets `completed_at`, an open one clears it. */
    private fun withStatus(task: Task, status: TaskStatus): Task {
        val now = wallClock()
        return when (status) {
            // `verified`, from a client of before, is taken as `done`.
            TaskStatus.Done, TaskStatus.Verified -> task.copy(status = TaskStatus.Done, completedAt = task.completedAt ?: now)
            else -> task.copy(status = status, completedAt = null, verifiedAt = null)
        }
    }

    private fun requiredTitle(title: String): String =
        title.trim().ifEmpty { throw FakeRpcError(RpcErrorCode.InvalidParams, "empty title") }
}
