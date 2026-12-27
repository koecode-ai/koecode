// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.tasks

import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.common.EngineViewModel
import ai.koecode.android.feature.common.HeldListLoader
import ai.koecode.android.feature.common.Loadable
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskPriority
import ai.koecode.koewire.TaskCreateParams
import ai.koecode.koewire.TaskDeleteParams
import ai.koecode.koewire.TaskGetParams
import ai.koecode.koewire.TaskReorderParams
import ai.koecode.koewire.TaskUpdateParams
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.CreationId
import ai.koecode.state.SessionRef
import ai.koecode.state.tasks.AreaFilter
import ai.koecode.state.tasks.FinishedWish
import ai.koecode.state.tasks.TaskList
import ai.koecode.state.tasks.TaskScopeRef
import ai.koecode.state.tasks.WishedTaskList
import ai.koecode.state.tasks.isWhole
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

/** The texts the detail edits, committed together when it closes. */
data class TaskTexts(val title: String, val notes: String, val resolution: String) {
    companion object {
        /** What the detail shows of [task] when it opens: its escaped newlines (`\\n`) as lines. */
        fun of(task: Task) = TaskTexts(task.title, task.notes.orEmpty().unescapedNewlines(), task.resolution.orEmpty().unescapedNewlines())
    }
}

/**
 * The project's tasks as one session sees them: the [board] for the filter and
 * the column on screen, the task open in the [detail], and the actions on them. The list is loaded by a
 * [HeldListLoader] (a failure shows on the board, with «Reintentar»); from then on the engine's events keep it.
 * Every change goes to the engine, and the board changes with its event: nothing is shown before.
 */
class TasksViewModel(
    private val client: StateFlow<ClientState>,
    calls: EngineCalls,
    private val ref: SessionRef,
) : EngineViewModel(calls, ref.engineId) {

    private val lists = HeldListLoader(client, ref.engineId, viewModelScope, calls::loadList)

    private val filter = MutableStateFlow(TaskBoard.initialFilter(client.value.session(ref)?.taskArea))
    private val column = MutableStateFlow(TaskColumn.Pending)
    private val openTask = MutableStateFlow<String?>(null)
    private val _opened = MutableStateFlow<Loadable<TaskTexts>>(Loadable.Loading)

    /**
     * The texts the detail opened with. The list may leave the notes and the resolution out: then they are asked for
     * (`task.get`), and nothing can be written over them before they are here.
     */
    val opened: StateFlow<Loadable<TaskTexts>> = _opened.asStateFlow()

    val board: StateFlow<TaskBoard> = combine(client, filter, column, lists.failed) { state, f, c, failed -> TaskBoard.of(state, ref, f, c, failed) }
        .stateIn(viewModelScope, SharingStarted.Eagerly, TaskBoard.of(client.value, ref, filter.value, column.value))

    /** The task open in the detail, as the list has it now; null when none is open, or it was deleted. */
    val detail: StateFlow<Task?> = combine(client, openTask) { state, id ->
        val scope = state.session(ref)?.projectId?.let(TaskScopeRef::project) ?: return@combine null
        id?.let { state.held(ref.engineId, scope)?.get(it) }
    }.stateIn(viewModelScope, SharingStarted.Eagerly, null)

    private val _loadingMore = MutableStateFlow(false)

    /** More finished tasks are being loaded. */
    val loadingMore: StateFlow<Boolean> = _loadingMore.asStateFlow()

    /** The filter whose finished tasks could not be loaded: only the user asks for them again («Ver más»). */
    private var unfilled: AreaFilter? = null

    init {
        lists.follow(board.map { it.scope })
        viewModelScope.launch { board.collect(::fillFinished) }
    }

    /** «Reintentar» when the list did not load. */
    fun retry() {
        board.value.scope?.let(lists::retry)
    }

    fun select(filter: AreaFilter) {
        unfilled = null
        this.filter.value = filter
    }

    /** «Ver más»: the finished tasks that follow those the board shows. */
    fun showMore() {
        val board = board.value
        val list = (board.list as? Loadable.Loaded)?.value ?: return
        loadFinished(list, board.filter, list.finishedHeld(board.filter) + FinishedWish.STEP)
    }

    /** A filter whose finished tasks are further on than the loaded ones gets its first ones by itself. */
    private fun fillFinished(board: TaskBoard) {
        val list = (board.list as? Loadable.Loaded)?.value ?: return
        if (!board.canEdit || board.moreFinished == 0 || unfilled?.same(board.filter) == true) return
        if (list.finishedHeld(board.filter) < FinishedWish.STEP) loadFinished(list, board.filter, FinishedWish.STEP)
    }

    /** Loads the list again with [shown] finished tasks of [filter], and no fewer of the others than it has. */
    private fun loadFinished(list: TaskList, filter: AreaFilter, shown: Int) {
        val scope = board.value.scope ?: return
        if (_loadingMore.value) return
        _loadingMore.value = true
        val wish = FinishedWish(total = maxOf(FinishedWish.STEP, list.finishedHeld(AreaFilter.All)), filter = filter, shown = shown)
        act({ calls.loadList(engineId, WishedTaskList(scope, wish)) }) { result ->
            unfilled = filter.takeUnless { result is ActionResult.Done }
            report(result)
            _loadingMore.value = false
            fillFinished(board.value)
        }
    }

    fun select(column: TaskColumn) {
        this.column.value = column
    }

    fun open(task: Task) {
        openTask.value = task.id
        if (task.isWhole) _opened.value = Loadable.Loaded(TaskTexts.of(task)) else loadOpened()
    }

    /** Asks for the open task's texts; also «Reintentar». */
    fun loadOpened() {
        val id = openTask.value ?: return
        val scope = board.value.scope ?: return
        _opened.value = Loadable.Loading
        send(RpcMethods.TaskGet, TaskGetParams(scope = scope.scope, scopeId = scope.id, taskId = id)) { result ->
            if (openTask.value == id) {
                _opened.value = if (result is ActionResult.Done) Loadable.Loaded(TaskTexts.of(result.value.task)) else Loadable.Failed
            }
        }
    }

    fun closeDetail() {
        openTask.value = null
    }

    private val newTasks = CreationId()

    /** Adds a task titled [title] (trimmed; blank adds nothing) in the board's area; false when nothing was sent. */
    fun create(title: String): Boolean {
        val board = board.value
        val scope = board.scope ?: return false
        val trimmed = title.trim()
        if (trimmed.isEmpty()) return false
        // As the iPhone: the new task is pending, so the board shows that column.
        column.value = TaskColumn.Pending
        val id = newTasks.of(listOf(scope, trimmed, board.newTaskArea))
        send(RpcMethods.TaskCreate, TaskCreateParams(id = id, scope = scope.scope, scopeId = scope.id, title = trimmed, area = board.newTaskArea)) { result ->
            if (result is ActionResult.Done) newTasks.done() else report(result)
        }
        return true
    }

    fun move(task: Task, to: TaskColumn) {
        if (TaskColumn.of(task.status) != to) update(task) { it.copy(status = to.status) }
    }

    /**
     * A card dragged onto [to] (a column, its tab, or the pending card [before]): the task moves there and, from
     * one pending card onto another, goes right above it (the manual order exists only in that column, as on
     * the iPhone). [taskId]: the dragged card's task; one the list no longer has is ignored.
     */
    fun drop(taskId: String, to: TaskColumn, before: String? = null) {
        val board = board.value
        val list = (board.list as? Loadable.Loaded)?.value ?: return
        val scope = board.scope ?: return
        val task = list[taskId] ?: return
        move(task, to)
        val order = before?.let { TaskBoard.reorderedPending(list.tasks, taskId, it) } ?: return
        send(RpcMethods.TaskReorder, TaskReorderParams(scope = scope.scope, scopeId = scope.id, taskIds = order))
    }

    fun setPriority(task: Task, priority: TaskPriority) {
        if (task.priority != priority) update(task) { it.copy(priority = priority) }
    }

    /** Moves [task] to [area] (blank or null: general). */
    fun setArea(task: Task, area: String?) {
        val wanted = area?.trim().orEmpty()
        if (wanted != task.area.orEmpty()) update(task) { it.copy(area = wanted) }
    }

    /**
     * The detail closed with [texts]: the fields that differ from those it [opened] with (both trimmed) go; a blank
     * title is ignored. Compared with what the detail showed, not with the task as it is now: closing it untouched
     * sends nothing, and what the engine changed while it was open is not overwritten.
     */
    fun save(task: Task, opened: TaskTexts, texts: TaskTexts) {
        fun changed(now: String, then: String) = now.trim().takeIf { it != then.trim() }
        val title = changed(texts.title, opened.title)?.takeIf { it.isNotEmpty() }
        val notes = changed(texts.notes, opened.notes)
        val resolution = changed(texts.resolution, opened.resolution)
        if (title == null && notes == null && resolution == null) return
        update(task) { it.copy(title = title, notes = notes, resolution = resolution) }
    }

    fun delete(task: Task) {
        val scope = board.value.scope ?: return
        if (task.id == openTask.value) openTask.value = null
        send(RpcMethods.TaskDelete, TaskDeleteParams(scope = scope.scope, scopeId = scope.id, taskIds = listOf(task.id)))
    }

    /** Sends [change] applied to an update of [task] that names only it. */
    private fun update(task: Task, change: (TaskUpdateParams) -> TaskUpdateParams) {
        val scope = board.value.scope ?: return
        send(RpcMethods.TaskUpdate, change(TaskUpdateParams(scope = scope.scope, scopeId = scope.id, taskId = task.id)))
    }
}
