// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.tasks

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.feature.common.Loadable
import ai.koecode.connection.CallException
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskAreaCount
import ai.koecode.koewire.TaskPriority
import ai.koecode.koewire.TaskStatus
import ai.koecode.koewire.TaskCreateParams
import ai.koecode.koewire.TaskCreateResult
import ai.koecode.koewire.TaskDeleteParams
import ai.koecode.koewire.TaskDeleteResult
import ai.koecode.koewire.TaskGetParams
import ai.koecode.koewire.TaskGetResult
import ai.koecode.koewire.TaskListResult
import ai.koecode.koewire.TaskReorderParams
import ai.koecode.koewire.TaskUpdateParams
import ai.koecode.koewire.TaskUpdateResult
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionRef
import ai.koecode.state.tasks.TaskList
import ai.koecode.state.tasks.AreaFilter
import ai.koecode.state.tasks.FinishedWish
import ai.koecode.state.tasks.TaskScopeRef
import ai.koecode.state.tasks.WishedTaskList
import ai.koecode.testing.fixtures.KoeWireFixtures.task
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.launchIn
import kotlinx.coroutines.flow.onEach
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** The board (iPhone parity) and what each action sends. */
@OptIn(ExperimentalCoroutinesApi::class)
class TasksViewModelTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val ref = SessionRef("e1", "s1")
    private val scope = TaskScopeRef.project(TestFixtures.P1)

    /** The engine: takes every change (the board waits for its events anyway). */
    private val calls = FakeEngineCalls().apply {
        answer(RpcMethods.TaskCreate, TaskCreateResult(task("new")))
        answer(RpcMethods.TaskUpdate, TaskUpdateResult(scope.scope, scope.id, task("a")))
        answer(RpcMethods.TaskDelete, TaskDeleteResult(scope.scope, scope.id, emptyList()))
    }

    /** What the board sent, in order. */
    private fun sent(): List<Any> = calls.calls.map { it.second }

    private val tasks = listOf(
        task("a"),
        task("b", priority = TaskPriority.Medium, area = "web"),
        task("c", priority = TaskPriority.High, area = "Web"),
        task("d", status = TaskStatus.InProgress, area = "app"),
        task("e", status = TaskStatus.Done),
        task("f", status = TaskStatus.Verified, area = "web"),
        task("g", status = TaskStatus.Verified),
    )

    private fun client(
        held: List<Task>? = tasks,
        status: EngineStatus = EngineStatus.Connected,
        taskArea: String? = null,
    ) = ClientState(
        listOf(
            TestFixtures.engine(
                "e1",
                status = status,
                sessions = listOf(TestFixtures.session("s1").copy(taskArea = taskArea)),
                taskLists = held?.let { mapOf(scope to TaskList.of(TaskListResult(it, listOf("app", "web")), 1)) }.orEmpty(),
            ),
        ),
    )

    @Test
    fun `the board starts on the session's area, sorts pending by priority and counts each column`() {
        val viewModel = TasksViewModel(MutableStateFlow(client(taskArea = "WEB")), calls, ref)
        val board = viewModel.board.value
        assertEquals(AreaFilter.Area("WEB"), board.filter)
        assertEquals("P1 before P2, the area matched ignoring case", listOf("c", "b"), board.tasks.map { it.id })
        assertEquals(mapOf(TaskColumn.Pending to 2, TaskColumn.InProgress to 0, TaskColumn.Done to 1), board.counts)

        viewModel.select(AreaFilter.All)
        assertEquals(listOf("c", "b", "a"), viewModel.board.value.tasks.map { it.id })
        viewModel.select(AreaFilter.General)
        viewModel.select(TaskColumn.Done)
        assertEquals("what the user verified on an engine of before is finished too", listOf("e", "g"), viewModel.board.value.tasks.map { it.id })
        assertEquals(listOf("app", "web"), viewModel.board.value.areas)
    }

    @Test
    fun `a list that did not load shows the failure with Reintentar instead of loading forever`() {
        calls.listResult = ActionResult.Failed(CallException.Timeout("task.list", 1))
        val state = MutableStateFlow(client(held = null))
        val viewModel = TasksViewModel(state, calls, ref)
        assertEquals(Loadable.Failed, viewModel.board.value.list)

        calls.listResult = ActionResult.Done(Unit)
        viewModel.retry()
        assertEquals(listOf(scope, scope), calls.loaded)
        assertEquals(Loadable.Loading, viewModel.board.value.list)
        state.value = client()
        assertTrue(viewModel.board.value.list is Loadable.Loaded)
    }

    @Test
    fun `an engine that is away gets no call, and a session without a project has no board`() {
        TasksViewModel(MutableStateFlow(client(held = null, status = EngineStatus.Disconnected)), calls, ref)
        assertTrue(calls.loaded.isEmpty())

        val noProject = ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s1", projectId = null)))))
        val viewModel = TasksViewModel(MutableStateFlow(noProject), calls, ref)
        assertNull(viewModel.board.value.scope)
        assertEquals(false, viewModel.create("x"))
    }

    @Test
    fun `a new task goes to the filtered area, or the session's under All, and shows the pending column`() {
        val viewModel = TasksViewModel(MutableStateFlow(client(taskArea = "app")), calls, ref)
        calls.calls.clear()
        viewModel.select(TaskColumn.Done)
        assertEquals(false, viewModel.create("   "))
        assertTrue(viewModel.create("  Desplegar  "))
        assertEquals(TaskColumn.Pending, viewModel.board.value.column)
        viewModel.select(AreaFilter.All)
        viewModel.create("Otra")
        viewModel.select(AreaFilter.General)
        viewModel.create("General")
        assertEquals(
            listOf<Any>(
                TaskCreateParams(scope = scope.scope, scopeId = scope.id, title = "Desplegar", area = "app"),
                TaskCreateParams(scope = scope.scope, scopeId = scope.id, title = "Otra", area = "app"),
                TaskCreateParams(scope = scope.scope, scopeId = scope.id, title = "General", area = null),
            ),
            sent().map { (it as TaskCreateParams).copy(id = null) },
        )
    }

    @Test
    fun `adding again a task whose answer was lost gives the same id, and once made, another`() {
        val viewModel = TasksViewModel(MutableStateFlow(client()), calls, ref)
        calls.calls.clear()
        calls.answers[RpcMethods.TaskCreate.name] = { ActionResult.Failed(CallException.Timeout("task.create", 1)) }
        viewModel.create("Desplegar")
        calls.answer(RpcMethods.TaskCreate, TaskCreateResult(task("new")))
        repeat(2) { viewModel.create("Desplegar") }
        val (lost, again, next) = sent().map { (it as TaskCreateParams).id }
        assertEquals(lost, again)
        assertTrue(lost != null && next != again)
    }

    @Test
    fun `moving, priority, area and the detail's texts send only what changed`() {
        val viewModel = TasksViewModel(MutableStateFlow(client()), calls, ref)
        calls.calls.clear()
        val a = tasks[0]
        val e = tasks[4]
        fun update(id: String) = TaskUpdateParams(scope = scope.scope, scopeId = scope.id, taskId = id)

        viewModel.move(a, TaskColumn.Pending) // already there: nothing
        viewModel.move(a, TaskColumn.InProgress)
        viewModel.move(e, TaskColumn.Done) // already there: nothing
        viewModel.move(tasks[5], TaskColumn.Done) // there too, however the engine says it
        viewModel.move(e, TaskColumn.Pending)
        viewModel.setPriority(a, TaskPriority.None) // unchanged
        viewModel.setPriority(a, TaskPriority.High)
        viewModel.setArea(a, " web ")
        viewModel.setArea(tasks[1], null)
        viewModel.save(a, TaskTexts.of(a), TaskTexts(title = " ", notes = "  requisito ", resolution = ""))
        viewModel.save(a, TaskTexts.of(a), TaskTexts(title = a.title, notes = "", resolution = ""))
        assertEquals(
            listOf<Any>(
                update("a").copy(status = TaskStatus.InProgress),
                update("e").copy(status = TaskStatus.Pending),
                update("a").copy(priority = TaskPriority.High),
                update("a").copy(area = "web"),
                update("b").copy(area = ""),
                update("a").copy(notes = "requisito"),
            ),
            sent(),
        )
    }

    @Test
    fun `the finished tasks not loaded are counted, and come with Ver más or with a filter that has few of them`() {
        val done = (0 until 60).map { task("d$it", status = TaskStatus.Done) }
        val finished = listOf(TaskAreaCount(count = 200), TaskAreaCount(area = "web", count = 70))
        val part = TaskList.of(TaskListResult(done, emptyList(), cursor = "next", finished = finished), 1)
        fun client(list: TaskList) = ClientState(
            listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s1")), taskLists = mapOf(scope to list))),
        )
        val viewModel = TasksViewModel(MutableStateFlow(client(part)), calls, ref)
        assertEquals(210, viewModel.board.value.moreFinished)
        assertEquals(270, viewModel.board.value.counts[TaskColumn.Done])
        assertEquals("an area only of finished tasks still to come", listOf("web"), viewModel.board.value.areas)
        assertTrue("enough to start with", calls.loaded.isEmpty())

        viewModel.showMore()
        assertEquals(listOf(WishedTaskList(scope, FinishedWish(total = 60, filter = AreaFilter.All, shown = 110))), calls.loaded)

        // None of «web» is loaded: its first ones are asked for, once when they do not come, and again by the user.
        calls.loaded.clear()
        calls.listResult = ActionResult.Failed(CallException.Timeout("task.list", 1))
        viewModel.select(AreaFilter.Area("Web"))
        val web = WishedTaskList(scope, FinishedWish(total = 60, filter = AreaFilter.Area("Web"), shown = 50))
        assertEquals(listOf(web), calls.loaded)
        assertEquals(70, viewModel.board.value.counts[TaskColumn.Done])
        viewModel.showMore()
        assertEquals(listOf(web, web), calls.loaded)
        assertEquals(false, viewModel.loadingMore.value)
    }

    @Test
    fun `a dragged card moves to the column it is dropped on, and above the pending card it is dropped on`() {
        // Pending, in the board's order: c (P1), b (P2), a, h (another area, hidden by the filter).
        val viewModel = TasksViewModel(MutableStateFlow(client(held = tasks + task("h", area = "app"), taskArea = "web")), calls, ref)
        calls.calls.clear()
        fun update(id: String) = TaskUpdateParams(scope = scope.scope, scopeId = scope.id, taskId = id)
        fun reorder(vararg ids: String) = TaskReorderParams(scope = scope.scope, scopeId = scope.id, taskIds = ids.toList())

        viewModel.drop("d", TaskColumn.Done) // a column or its tab
        viewModel.drop("a", TaskColumn.Pending, before = "c") // above another pending card: every area's order
        viewModel.drop("c", TaskColumn.Pending, before = "b") // already right above it: nothing
        viewModel.drop("b", TaskColumn.Pending, before = "b") // on itself: nothing
        viewModel.drop("e", TaskColumn.Pending, before = "c") // from another column: only its status, as the iPhone
        viewModel.drop("gone", TaskColumn.Done) // no longer in the list: nothing
        assertEquals(
            listOf<Any>(
                update("d").copy(status = TaskStatus.Done),
                reorder("a", "c", "b", "h"),
                update("e").copy(status = TaskStatus.Pending),
            ),
            sent(),
        )
    }

    @Test
    fun `opening and closing the detail sends nothing, even with escaped newlines or spaces at the end`() {
        val odd = task("o", notes = "uno\\ndos ", resolution = " hecho")
        val viewModel = TasksViewModel(MutableStateFlow(client(held = tasks + odd)), calls, ref)
        calls.calls.clear()
        val opened = TaskTexts.of(odd)
        assertEquals("the sheet shows the escaped newline as a line", "uno\ndos ", opened.notes)
        viewModel.save(odd, opened, opened)
        assertEquals(emptyList<Any>(), sent())
    }

    @Test
    fun `a task the list has without its texts asks for them when it opens, and says when they do not come`() {
        val light = task("l").copy(hasNotes = true, resolutionExcerpt = "Hecho")
        val viewModel = TasksViewModel(MutableStateFlow(client(held = tasks + light)), calls, ref)
        calls.calls.clear()
        viewModel.open(light)
        assertEquals(Loadable.Failed, viewModel.opened.value)
        calls.answer(RpcMethods.TaskGet, TaskGetResult(scope.scope, scope.id, task("l", notes = "todo", resolution = "Hecho entero")))
        viewModel.loadOpened()
        assertEquals(Loadable.Loaded(TaskTexts(light.title, "todo", "Hecho entero")), viewModel.opened.value)
        val get = TaskGetParams(scope = scope.scope, scopeId = scope.id, taskId = "l")
        assertEquals(listOf<Any>(get, get), sent())

        viewModel.open(tasks[0])
        assertEquals("with its texts in the list: nothing asked", 2, sent().size)
        assertEquals(Loadable.Loaded(TaskTexts.of(tasks[0])), viewModel.opened.value)
    }

    @Test
    fun `closing the detail does not overwrite what the engine changed while it was open`() {
        val viewModel = TasksViewModel(MutableStateFlow(client()), calls, ref)
        calls.calls.clear()
        val opened = TaskTexts.of(tasks[0].copy(notes = "antes"))
        // The engine changed the notes meanwhile; the person only touched the resolution.
        viewModel.save(tasks[0].copy(notes = "después"), opened, opened.copy(resolution = "hecha"))
        assertEquals(listOf<Any>(TaskUpdateParams(scope = scope.scope, scopeId = scope.id, taskId = "a", resolution = "hecha")), sent())
    }

    @Test
    fun `a change the engine refuses shows its reason`() = runTest(dispatcher) {
        val viewModel = TasksViewModel(MutableStateFlow(client()), calls, ref)
        val problems = mutableListOf<ActionProblem>()
        viewModel.problems.onEach { problems += it }.launchIn(backgroundScope)
        calls.answers[RpcMethods.TaskUpdate.name] = { ActionResult.Failed(CallException.Remote("task.update", RpcError(RpcErrorCode.NotFound, "task a does not exist"))) }
        viewModel.move(tasks[4], TaskColumn.Pending)
        assertEquals(listOf(ActionProblem.Failed(EngineRefusal.Message("task a does not exist"))), problems)
    }

    @Test
    fun `deleting closes the detail, and failures are reported`() = runTest(dispatcher) {
        val viewModel = TasksViewModel(MutableStateFlow(client()), calls, ref)
        calls.calls.clear()
        viewModel.open(tasks[0])
        assertEquals("a", viewModel.detail.value?.id)
        viewModel.delete(tasks[0])
        assertNull(viewModel.detail.value)

        assertEquals(listOf<Any>(TaskDeleteParams(scope = scope.scope, scopeId = scope.id, taskIds = listOf("a"))), sent())

        val problems = mutableListOf<ActionProblem>()
        viewModel.problems.onEach { problems += it }.launchIn(backgroundScope)
        calls.answers.clear()
        viewModel.move(tasks[4], TaskColumn.Pending)
        assertEquals(listOf(ActionProblem.NotConnected), problems)
    }
}
