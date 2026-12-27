// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.tasks

import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskAreaCount
import ai.koecode.koewire.TaskScope
import ai.koecode.koewire.TaskStatus
import ai.koecode.koewire.TaskListParams
import ai.koecode.koewire.TaskListResult
import ai.koecode.state.EngineState
import ai.koecode.state.HeldList
import ai.koecode.state.SeqList

/** Whose list: a project's (`scope_id` = the project) or a session's. */
data class TaskScopeRef(val scope: TaskScope, val id: String) : HeldList<TaskListParams, TaskListResult> {
    override val method get() = RpcMethods.TaskList

    /** `task.list` of the whole scope (the screens filter by area themselves). */
    override val params get() = TaskListParams(scope = scope, scopeId = id)

    override fun applyTo(state: EngineState, result: TaskListResult, asOfSeq: Long) = state.withTaskList(this, result, asOfSeq)

    override fun next(state: EngineState) = state.taskLists[this]?.takeUnless { it.meetsWish }?.cursor?.let { params.copy(cursor = it) }

    override fun add(state: EngineState, page: TaskListResult) = state.withTaskPage(this, page)

    companion object {
        fun project(projectId: String) = TaskScopeRef(TaskScope.Project, projectId)
    }
}

/**
 * The finished tasks a list is loaded with, the last finished first: [total] at least, and as many as it takes for
 * [shown] of them to pass [filter].
 */
data class FinishedWish(val total: Int = STEP, val filter: AreaFilter = AreaFilter.All, val shown: Int = 0) {
    companion object {
        /** How many finished tasks a board starts with, and how many «Ver más» adds. */
        const val STEP = 50
    }
}

/** [scope]'s list loaded again with the finished tasks of [wish], which it keeps the next times it is loaded. */
data class WishedTaskList(val scope: TaskScopeRef, val wish: FinishedWish) : HeldList<TaskListParams, TaskListResult> by scope {
    override fun applyTo(state: EngineState, result: TaskListResult, asOfSeq: Long) = state.withTaskList(scope, result, asOfSeq, wish)
}

/**
 * A scope's tasks as this device holds them: the engine's order, the areas the
 * scope uses, and the `seq` the list is current at. Immutable; events change it through the reducers.
 */
data class TaskList(
    val tasks: List<Task>,
    /**
     * The areas the list named that none of its tasks had: its sessions' defaults (`task_area`), which
     * the engine counts as areas too. The events say nothing of them, so they are kept as listed.
     */
    val sessionAreas: List<String>,
    /** The `seq` of the last `task.list`: events at or below it are already in it. */
    override val seq: Long,
    /** What asks for the tasks that follow, all of them finished once it is loaded; null when it has them all. */
    val cursor: String? = null,
    /** How many finished tasks the scope has in each area, those the list does not have included. */
    val finished: List<TaskAreaCount> = emptyList(),
    /** How many of them to load, each time the list is. */
    val wish: FinishedWish = FinishedWish(),
) : SeqList {
    /** Whether the list has the finished tasks of its [wish], or every task there is. */
    val meetsWish: Boolean
        get() = cursor == null || (finishedHeld(AreaFilter.All) >= wish.total && finishedHeld(wish.filter) >= wish.shown)

    /** How many finished tasks the list has that pass [filter]. */
    fun finishedHeld(filter: AreaFilter): Int = tasks.count { it.status.isFinished && filter.shows(it.area) }

    /** How many finished tasks pass [filter] and are not in the list. */
    fun moreFinished(filter: AreaFilter): Int =
        if (cursor == null) 0 else (finished.filter { filter.shows(it.area) }.sumOf { it.count }.toInt() - finishedHeld(filter)).coerceAtLeast(0)

    /** The task [taskId], if the list has it. */
    operator fun get(taskId: String): Task? = tasks.firstOrNull { it.id == taskId }

    /** Another page of the list: the tasks it does not have, behind its own (a page may repeat some). */
    fun add(page: TaskListResult): TaskList {
        val held = tasks.mapTo(HashSet()) { it.id }
        return copy(tasks = tasks + page.tasks.filter { it.id !in held }, sessionAreas = withoutAreasOf(page.tasks.map { it.area }, sessionAreas), cursor = page.cursor)
    }

    /** `task.upsert`: replaced in place, or appended at the end. */
    fun upsert(task: Task, finished: List<TaskAreaCount>? = null): TaskList {
        val index = tasks.indexOfFirst { it.id == task.id }
        val updated = if (index < 0) tasks + task else tasks.toMutableList().also { it[index] = task }
        return copy(tasks = updated, finished = finished ?: this.finished)
    }

    /** `task.removed`. */
    fun remove(taskIds: List<String>, finished: List<TaskAreaCount>? = null): TaskList {
        val gone = taskIds.toSet()
        return copy(tasks = tasks.filterNot { it.id in gone }, finished = finished ?: this.finished)
    }

    /**
     * `task.reordered`: the open tasks in their order; the ones it does not name go behind, as they were.
     */
    fun reorder(taskIds: List<String>): TaskList {
        val position = taskIds.withIndex().associate { (index, id) -> id to index }
        return copy(tasks = tasks.sortedBy { position[it.id] ?: Int.MAX_VALUE })
    }

    /**
     * The scope's areas as the engine and the iPhone count them: its tasks' areas (those of
     * the finished ones not in the list too), then its sessions' defaults ([sessionAreas] and [moreSessionAreas], the `task_area` of the sessions this device knows),
     * one spelling each (the first: a task's), sorted ignoring case. An area whose last task goes, and
     * that no session has, goes with it.
     */
    fun areas(moreSessionAreas: List<String?> = emptyList()): List<String> =
        areasOf(tasks.map { it.area } + finished.map { it.area } + sessionAreas + moreSessionAreas)

    companion object {
        fun of(result: TaskListResult, asOfSeq: Long, wish: FinishedWish = FinishedWish()): TaskList {
            val finished = result.finished.orEmpty()
            val taskAreas = result.tasks.map { it.area } + finished.map { it.area }
            return TaskList(result.tasks, withoutAreasOf(taskAreas, areasOf(result.areas)), asOfSeq, result.cursor, finished, wish)
        }

        /** [areas] but those of [tasks] (the areas of some tasks). */
        private fun withoutAreasOf(tasks: List<String?>, areas: List<String>): List<String> {
            val taskAreas = areasOf(tasks)
            return areas.filterNot { area -> taskAreas.any { it.equals(area, ignoreCase = true) } }
        }

        /** [areas] without blanks, one spelling per area (the engine's rule; the first one wins), sorted ignoring case. */
        private fun areasOf(areas: List<String?>): List<String> =
            areas.filterNotNull().filter { it.isNotBlank() }
                .distinctBy { it.lowercase() }
                .sortedWith(String.CASE_INSENSITIVE_ORDER)
    }
}

/** Whether a task with this status is over: the user may have verified it, on an engine of before. */
val TaskStatus.isFinished: Boolean get() = this == TaskStatus.Done || this == TaskStatus.Verified

/** Whether the task has notes, with them or without (a list may leave them out: [isWhole]). */
val Task.hasSomeNotes: Boolean get() = notes?.isNotBlank() ?: (hasNotes == true)

/** Whether the task has its notes and its resolution: a list may leave them out, and `task.get` gives them. */
val Task.isWhole: Boolean get() = !(hasSomeNotes && notes == null) && !(resolutionExcerpt != null && resolution == null)
