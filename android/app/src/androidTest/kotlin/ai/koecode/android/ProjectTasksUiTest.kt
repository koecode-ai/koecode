// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.feature.tasks.TaskColumn
import ai.koecode.android.feature.tasks.column
import ai.koecode.android.feature.tasks.moveTo
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskStatus
import ai.koecode.state.EngineState
import ai.koecode.state.SessionRef
import ai.koecode.state.tasks.TaskScopeRef
import ai.koecode.testing.control.pollUntil
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.TasksTestTags
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeRight
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The project's tasks on the emulator, against the fake KoeWire engine playing
 * «demo» (its tasks: testing/fake-engine FakeDomain.DEMO_TASKS).
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class ProjectTasksUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val graph = context.appGraph

    @Test
    fun theBoardShowsTheProjectsTasksAndChangesThemOnTheEngine() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        ui.openPlace(ProjectPlace.Tasks)
        ui.waitForTag(TasksTestTags.BOARD)

        // It starts on koecode's area, «app»: only its pending task.
        ui.waitFor(hasText("Revisar el modo oscuro"))
        assertTrue(compose.onAllNodes(hasText("Publicar la guía")).fetchSemanticsNodes().isEmpty())

        // «Todas»: every pending task.
        compose.onNode(hasTestTag(TasksTestTags.area("all"))).performClick()
        ui.waitFor(hasText("Publicar la guía"))
        ui.waitFor(hasText("Ordenar el backlog"))

        // A new task, from the field at the bottom.
        compose.onNode(hasTestTag(TasksTestTags.NEW_TASK)).performTextInput("Probar en el emulador")
        compose.onNode(hasTestTag(TasksTestTags.NEW_TASK)).performImeAction()
        val created = engineTask(koecode) { it.title == "Probar en el emulador" }

        // Return keeps the keyboard open, so the new card can be below the visible rows.
        val column = hasScrollToIndexAction() and SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange)
        compose.onNode(hasAnyAncestor(hasTestTag(TasksTestTags.BOARD)) and column)
            .performScrollToNode(hasTestTag(TasksTestTags.card(created.id)))
        ui.waitFor(hasText("Probar en el emulador"))

        // Its menu: to «En curso»; the engine has it so and the board moves it.
        compose.onNode(hasTestTag(TasksTestTags.menu(created.id))).performClick()
        ui.tap(TasksTestTags.moveTo(TaskColumn.InProgress))
        ui.waitUntilGone(hasText("Probar en el emulador"))
        compose.onNode(hasTestTag(TasksTestTags.column(TaskColumn.InProgress))).performClick()
        ui.waitFor(hasText("Probar en el emulador"))
        assertEquals(TaskStatus.InProgress, engineTask(koecode) { it.id == created.id }.status)

        // A swipe: to «Finalizado», the next column (against the real engine a swiped card came back swiped in
        // the next column, and crashed on the last one: the cause is in TaskSwipeStateTest, as this test's clock
        // settles the card before the engine answers).
        swipeToNextColumn(koecode, created.id, "Probar en el emulador", TaskStatus.Done)
        compose.onNode(hasTestTag(TasksTestTags.column(TaskColumn.Done))).performClick()
        ui.waitFor(hasText("Probar en el emulador"))
        Thread.sleep(SETTLE_MS)
        compose.onNode(hasTestTag(TasksTestTags.card(created.id))).assertIsDisplayed()
        assertEquals(TaskStatus.Done, engineTask(koecode) { it.id == created.id }.status)

        // The finished task's resolution.
        ui.waitFor(hasText("El test pasa: faltaba cerrar el fichero."))

        // An area chip: only its tasks.
        compose.onNode(hasTestTag(TasksTestTags.column(TaskColumn.Pending))).performClick()
        compose.onNode(hasTestTag(TasksTestTags.area("web"))).performClick()
        ui.waitUntilGone(hasText("Revisar el modo oscuro"))
        ui.waitFor(hasText("Publicar la guía"))
    }

    @Test
    fun aCardDraggedOntoATabOrAPendingCardMovesThere() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        ui.openPlace(ProjectPlace.Tasks)
        ui.waitForTag(TasksTestTags.BOARD)
        compose.onNode(hasTestTag(TasksTestTags.area("all"))).performClick()
        ui.waitFor(hasText("Ordenar el backlog"))
        val backlog = engineTask(koecode) { it.title == "Ordenar el backlog" }
        val guide = engineTask(koecode) { it.title == "Publicar la guía" }

        // Above another pending card: the engine's order has it right above, and its status stays.
        ui.drag(TasksTestTags.card(backlog.id), TasksTestTags.card(guide.id))
        pollUntil("the backlog above the guide on the engine", UI_TIMEOUT_MS, 100) {
            val ids = app.projectItems(koecode, ::projectTasks).orEmpty().filter { it.status == TaskStatus.Pending }.map { it.id }
            ids.indexOf(backlog.id) == ids.indexOf(guide.id) - 1
        }
        assertEquals(TaskStatus.Pending, engineTask(koecode) { it.id == backlog.id }.status)

        // Onto the «En curso» tab: the task moves to that column.
        ui.drag(TasksTestTags.card(backlog.id), TasksTestTags.column(TaskColumn.InProgress))
        engineTask(koecode) { it.id == backlog.id && it.status == TaskStatus.InProgress }
        ui.waitUntilGone(hasText("Ordenar el backlog"))

        // A tap still opens the card's detail: its notes.
        compose.onNode(hasTestTag(TasksTestTags.card(guide.id))).performClick()
        ui.waitFor(hasText("La versión en inglés también."))
    }

    /** Swipes the card of task [id] (showing [title]) to the next column, until the engine has it with [status]. */
    private fun swipeToNextColumn(session: SessionRef, id: String, title: String, status: TaskStatus) {
        compose.onNode(hasTestTag(TasksTestTags.card(id))).performTouchInput { swipeRight() }
        ui.waitUntilGone(hasText(title))
        engineTask(session) { it.id == id && it.status == status }
    }

    /** The task of [session]'s project as the app holds it from the engine (its events), waiting for it. */
    private fun engineTask(session: SessionRef, matches: (Task) -> Boolean): Task =
        app.projectItem("the task on the engine", session, ::projectTasks, matches)

    /** The project's tasks in the engine's [state], in its order. */
    private fun projectTasks(state: EngineState, projectId: String): List<Task>? = state.taskLists[TaskScopeRef.project(projectId)]?.tasks

    companion object {
        /** Long enough for a card that came back swiped to have moved again. */
        private const val SETTLE_MS = 1_500L

        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
