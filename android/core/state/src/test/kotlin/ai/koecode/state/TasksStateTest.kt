// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskAreaCount
import ai.koecode.koewire.TaskScope
import ai.koecode.koewire.TaskStatus
import ai.koecode.koewire.TaskCreateParams
import ai.koecode.koewire.TaskDeleteParams
import ai.koecode.koewire.TaskListResult
import ai.koecode.koewire.TaskRemoved
import ai.koecode.koewire.TaskReordered
import ai.koecode.koewire.TaskUpdateParams
import ai.koecode.koewire.TaskUpsert
import ai.koecode.state.tasks.TaskList
import ai.koecode.state.tasks.AreaFilter
import ai.koecode.state.tasks.FinishedWish
import ai.koecode.state.tasks.TaskScopeRef
import ai.koecode.state.tasks.WishedTaskList
import ai.koecode.testing.fixtures.KoeWireFixtures.task
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

/** The task lists in the state, their events, and the task actions. */
@OptIn(ExperimentalCoroutinesApi::class)
class TasksStateTest {
    private val scope = TaskScopeRef.project(KoeWire.P1)

    private fun upsert(task: Task, seq: Long) = KoeWire.event(TaskUpsert(TaskScope.Project, KoeWire.P1, task), seq)

    private fun StoreRig.list(): TaskList? = store.state.value.taskLists[TaskScopeRef.project(KoeWire.P1)]

    private fun TestScope.rig(): StoreRig {
        val host = FakeHost("engine-1").apply {
            seq = 10
            tasks = mapOf(KoeWire.P1 to TaskListResult(listOf(task("t1", area = "Web"), task("t2")), listOf("Web")))
        }
        return storeRig(host)
    }

    @Test
    fun `a list replaces in place, appends at the end, keeps one spelling per area and reorders`() {
        val list = TaskList.of(TaskListResult(listOf(task("t1"), task("t2")), listOf("web", "App")), 5)
        assertEquals(listOf("App", "web"), list.areas())
        val changed = list.upsert(task("t1", title = "Otra")).upsert(task("t3", area = "web")).upsert(task("t4", area = "docs"))
        assertEquals(listOf("t1", "t2", "t3", "t4"), changed.tasks.map { it.id })
        assertEquals("Otra", changed.tasks.first().title)
        assertEquals(listOf("App", "docs", "web"), changed.areas())
        assertEquals(listOf("t4", "t2", "t1", "t3"), changed.reorder(listOf("t4", "t2", "t1", "t3")).tasks.map { it.id })
        assertEquals(listOf("t1", "t3"), changed.remove(listOf("t2", "t4")).tasks.map { it.id })
    }

    @Test
    fun `the areas are the tasks' and the sessions', so an area goes with its last task`() {
        // As the engine counts them: «docs» and «web» have tasks, «app» is only a session's default.
        val list = TaskList.of(TaskListResult(listOf(task("t1", area = "docs"), task("t2", area = "Web"), task("t3", area = "web")), listOf("app", "docs", "Web")), 5)
        assertEquals(listOf("app"), list.sessionAreas)
        assertEquals(listOf("app", "docs", "Web"), list.areas())

        // Seen against the real engine: the last task of an area deleted by another client, and the chip stayed.
        val docsGone = list.remove(listOf("t1"))
        assertEquals(listOf("app", "Web"), docsGone.areas())
        assertEquals(listOf("app", "web"), docsGone.upsert(task("t2")).areas(), "one task of «web» left, its spelling now")
        assertEquals(listOf("app"), docsGone.upsert(task("t2")).upsert(task("t3", area = null)).areas(), "moved out of its area: gone")

        // A session this device knows keeps its area, with or without tasks; blanks are not areas.
        assertEquals(listOf("app", "DOCS", "Web"), docsGone.areas(listOf("DOCS", "web", null, " ")))
        assertEquals(listOf("app", "new", "Web"), docsGone.upsert(task("t4", area = "new")).areas())
    }

    @Test
    fun `events change a held list only when newer than it, and a list not held is not kept`() {
        val empty = EngineState("engine-1")
        assertEquals(empty, empty.reduce(upsert(task("t9"), seq = 50)), "no list held: nothing kept")

        val held = empty.withTaskList(scope, TaskListResult(listOf(task("t1"), task("t2")), emptyList()), 20)
        assertEquals(held, held.reduce(upsert(task("t1", title = "Vieja"), seq = 20)), "at the list's seq: already in it")
        val state = held.reduceAll(
            listOf(
                upsert(task("t3"), seq = 21),
                KoeWire.event(TaskReordered(TaskScope.Project, KoeWire.P1, listOf("t3", "t2", "t1")), 22),
                KoeWire.event(TaskRemoved(TaskScope.Project, KoeWire.P1, listOf("t2")), 23),
            ),
        )
        assertEquals(listOf("t3", "t1"), state.taskLists.getValue(scope).tasks.map { it.id })
        val other = state.reduce(KoeWire.event(TaskUpsert(TaskScope.Session, KoeWire.S1, task("s1")), 24))
        assertEquals(state, other, "another scope's event is not kept")
    }

    @Test
    fun `a loaded list has the engine's tasks and areas`() = runTest {
        val r = rig()
        assertEquals(ActionResult.Done(Unit), r.dispatcher.loadList("engine-1", scope))
        assertEquals(listOf("t1", "t2"), r.list()?.tasks?.map { it.id })
        assertEquals(listOf("Web"), r.list()?.areas())
    }

    @Test
    fun `a list in pages is held once it has them all, with what changed meanwhile after it`() = runTest {
        val r = rig()
        val areas = listOf("docs", "Web")
        r.host.tasks = mapOf(
            KoeWire.P1 to TaskListResult(listOf(task("t1"), task("t2")), areas, cursor = "a"),
            // t2 again: its place among the open tasks changed between the two pages.
            "${KoeWire.P1}#a" to TaskListResult(listOf(task("t2"), task("t3", area = "docs")), areas, cursor = "b"),
            "${KoeWire.P1}#b" to TaskListResult(listOf(task("t4", status = TaskStatus.Done)), areas),
        )
        val gate = CompletableDeferred<Unit>().also { r.host.gates[RpcMethods.TaskList.name] = it }
        val loading = async { r.dispatcher.loadList("engine-1", scope) }
        runCurrent()
        r.link.current.emit(KoeWire.event(TaskRemoved(TaskScope.Project, KoeWire.P1, listOf("t3")), 13))
        r.link.current.emit(KoeWire.event(TaskReordered(TaskScope.Project, KoeWire.P1, listOf("t2", "t1")), 14))
        runCurrent()
        assertNull(r.list(), "nothing shows before the last page")
        gate.complete(Unit)
        assertEquals(ActionResult.Done(Unit), loading.await())
        runCurrent()
        assertEquals(listOf("t2", "t1", "t4"), r.list()?.tasks?.map { it.id })
        assertEquals(listOf("Web"), r.list()?.areas())

        // With the next connection, every page again.
        r.link.drop()
        r.host.calls.clear()
        r.link.connect()
        runCurrent()
        assertEquals(3, r.host.calls(RpcMethods.TaskList.name).size)
        assertEquals(listOf("t1", "t2", "t3", "t4"), r.list()?.tasks?.map { it.id })
    }

    @Test
    fun `the finished tasks stop at what the list wishes, which it keeps the next times it is loaded`() = runTest {
        val r = rig()
        val finished = listOf(TaskAreaCount(area = "web", count = 180))
        // 60 tasks a page: the open one, and 180 finished.
        val all = listOf(task("t0")) + (1..180).map { task("t$it", status = TaskStatus.Done, area = "web") }
        r.host.tasks = all.chunked(60).mapIndexed { i, page ->
            val key = if (i == 0) KoeWire.P1 else "${KoeWire.P1}#$i"
            key to TaskListResult(page, listOf("web"), cursor = "${i + 1}".takeIf { (i + 1) * 60 < all.size }, finished = finished)
        }.toMap()
        r.dispatcher.loadList("engine-1", scope)
        assertEquals(60, r.list()?.tasks?.size)
        assertEquals(121, r.list()?.moreFinished(AreaFilter.Area("WEB")))
        assertEquals(0, r.list()?.moreFinished(AreaFilter.General))

        val wish = FinishedWish(total = 59, filter = AreaFilter.Area("web"), shown = 109)
        assertEquals(ActionResult.Done(Unit), r.dispatcher.loadList("engine-1", WishedTaskList(scope, wish)))
        assertEquals(120, r.list()?.tasks?.size)

        // An event says how many there are now, with one the list does not have among them.
        r.link.current.emit(KoeWire.event(TaskRemoved(TaskScope.Project, KoeWire.P1, listOf("t1", "t170"), listOf(TaskAreaCount(area = "web", count = 178))), 11))
        runCurrent()
        assertEquals(listOf(119, 60), listOf(r.list()?.tasks?.size, r.list()?.moreFinished(AreaFilter.All)))

        r.link.drop()
        r.host.calls.clear()
        r.link.connect()
        runCurrent()
        assertEquals(2, r.host.calls(RpcMethods.TaskList.name).size)
        assertEquals(wish, r.list()?.wish)
    }

    @Test
    fun `the task actions are requests with their params`() = runTest {
        val r = rig()
        val create = TaskCreateParams(scope = TaskScope.Project, scopeId = KoeWire.P1, title = "Nueva", area = "Web")
        val update = TaskUpdateParams(scope = TaskScope.Project, scopeId = KoeWire.P1, taskId = "t1", status = TaskStatus.Done, resolution = "Hecho")
        val delete = TaskDeleteParams(scope = TaskScope.Project, scopeId = KoeWire.P1, taskIds = listOf("t2"))
        assertTrue(r.dispatcher.request("engine-1", RpcMethods.TaskCreate, create) is ActionResult.Done)
        assertTrue(r.dispatcher.request("engine-1", RpcMethods.TaskUpdate, update) is ActionResult.Done)
        assertTrue(r.dispatcher.request("engine-1", RpcMethods.TaskDelete, delete) is ActionResult.Done)
        assertEquals(listOf("task.create", "task.update", "task.delete"), r.host.calls.map { it.method })
        assertEquals(create, r.host.calls[0].params(RpcMethods.TaskCreate))
        assertEquals(update, r.host.calls[1].params(RpcMethods.TaskUpdate))
        assertEquals(delete, r.host.calls[2].params(RpcMethods.TaskDelete))
    }
}
