// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.tasks

import ai.koecode.android.feature.common.Loadable
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskPriority
import ai.koecode.koewire.TaskStatus
import ai.koecode.state.ClientState
import ai.koecode.state.EngineAction
import ai.koecode.state.HeldList
import ai.koecode.state.SessionRef
import ai.koecode.state.tasks.AreaFilter
import ai.koecode.state.tasks.TaskList
import ai.koecode.state.tasks.TaskScopeRef
import ai.koecode.state.tasks.isFinished

/** The board's columns, in order (the iPhone's: Pendiente, En curso, Finalizado). */
enum class TaskColumn(val status: TaskStatus) {
    Pending(TaskStatus.Pending),
    InProgress(TaskStatus.InProgress),
    Done(TaskStatus.Done),
    ;

    /** Where a swipe moves a task: the next column; none from the last. */
    val next: TaskColumn? get() = entries.getOrNull(ordinal + 1)

    companion object {
        /**
         * The column of [status]: a task an engine of before says the user verified is finished; a status this
         * version does not know shows as pending.
         */
        fun of(status: TaskStatus): TaskColumn = if (status.isFinished) Done else entries.firstOrNull { it.status == status } ?: Pending
    }
}

/**
 * The project's task board as one session sees it (the iPhone's `TaskBoardView`): the list of its project, the
 * area chips, each column's tasks in order (a phone shows one, [column]; a wide screen all three), and the counts.
 */
data class TaskBoard(
    val engineId: String,
    /** The session's project list; null when the session has no project (or is not known yet). */
    val scope: TaskScopeRef?,
    /** The session's `task_area`: where new tasks go under «Todas». */
    val sessionArea: String?,
    /** The project's list: loaded (its events keep it current), still loading, or failed (with «Reintentar»). */
    val list: Loadable<TaskList>,
    /** The engine is connected and offers the task actions. */
    val canEdit: Boolean,
    val areas: List<String>,
    val filter: AreaFilter,
    /** The column a phone shows. */
    val column: TaskColumn,
    /** Each column's tasks, in the board's order. */
    val columns: Map<TaskColumn, List<Task>>,
    /** How many finished tasks pass the filter and are not loaded: «Ver más» brings them. */
    val moreFinished: Int,
) {
    /** The tasks of [column]. */
    val tasks: List<Task> get() = columns.getValue(column)

    /** How many tasks each column has, with those not loaded. */
    val counts: Map<TaskColumn, Int> get() = columns.mapValues { (column, tasks) -> if (column == TaskColumn.Done) tasks.size + moreFinished else tasks.size }

    /** The area a task created now gets: the one filtered, none under «General», the session's under «Todas». */
    val newTaskArea: String?
        get() = when (filter) {
            AreaFilter.All -> sessionArea
            AreaFilter.General -> null
            is AreaFilter.Area -> filter.name
        }

    companion object {
        /** The board of [ref]'s project; [failed]: the lists whose last load failed. */
        fun of(state: ClientState, ref: SessionRef, filter: AreaFilter, column: TaskColumn, failed: Set<HeldList<*, *>> = emptySet()): TaskBoard {
            val engine = state.engine(ref.engineId)
            val session = state.session(ref)
            val scope = session?.projectId?.let(TaskScopeRef::project)
            val list = scope?.let { state.held(ref.engineId, it) }
            val shown = list?.tasks.orEmpty().filter { filter.shows(it.area) }
            return TaskBoard(
                engineId = ref.engineId,
                scope = scope,
                sessionArea = session?.taskArea,
                list = Loadable.of(list, failed.contains<HeldList<*, *>?>(scope)),
                canEdit = engine?.canDo(EngineAction.UpdateTask) == true,
                areas = list?.areas(engine?.state?.sessions?.values.orEmpty().filter { it.projectId == session?.projectId }.map { it.taskArea }).orEmpty(),
                filter = filter,
                column = column,
                columns = TaskColumn.entries.associateWith { c -> ordered(c, shown.filter { TaskColumn.of(it.status) == c }) },
                moreFinished = list?.moreFinished(filter) ?: 0,
            )
        }

        /**
         * The pending order after the pending task [moved] is dropped on the pending card [before]: every pending
         * task of [tasks] (all the areas, as the engine reorders the whole list) in the board's order, with [moved]
         * right above [before]; null when that changes nothing or either is not pending.
         */
        fun reorderedPending(tasks: List<Task>, moved: String, before: String): List<String>? {
            val pending = ordered(TaskColumn.Pending, tasks.filter { TaskColumn.of(it.status) == TaskColumn.Pending }).map { it.id }
            if (moved == before || moved !in pending || before !in pending) return null
            val order = pending - moved
            val reordered = order.toMutableList().apply { add(order.indexOf(before), moved) }
            return reordered.takeIf { it != pending }
        }

        /**
         * Pending tasks by priority (P1, P2, then none), the list's order within each; the finished ones, the last
         * finished first; the others as listed.
         */
        fun ordered(column: TaskColumn, tasks: List<Task>): List<Task> = when (column) {
            TaskColumn.Pending -> tasks.sortedBy { rank(it.priority) }
            TaskColumn.InProgress -> tasks
            TaskColumn.Done -> tasks.sortedByDescending { it.completedAt ?: it.createdAt }
        }

        private fun rank(priority: TaskPriority): Int = when (priority) {
            TaskPriority.High -> 0
            TaskPriority.Medium -> 1
            else -> 2
        }

        /** The filter a session starts with: its area, or every area. */
        fun initialFilter(sessionArea: String?): AreaFilter =
            sessionArea?.takeIf { it.isNotBlank() }?.let(AreaFilter::Area) ?: AreaFilter.All
    }
}
