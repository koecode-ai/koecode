// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.processes

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.web.LinkDestination
import ai.koecode.android.web.WebPages
import ai.koecode.connection.CallException
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.ProcessDefineParams
import ai.koecode.koewire.ProcessDefineResult
import ai.koecode.koewire.ProcessRemoveParams
import ai.koecode.koewire.ProcessRestartParams
import ai.koecode.koewire.ProcessStartParams
import ai.koecode.koewire.ProcessStopParams
import ai.koecode.koewire.ProjectProcessState
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.processes.ProcessScopeRef
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.launchIn
import kotlinx.coroutines.flow.onEach
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** The project's processes, their actions and the editor, against a fake engine. */
@OptIn(ExperimentalCoroutinesApi::class)
class ProcessesViewModelTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val calls = FakeEngineCalls()
    private val scope = ProcessScopeRef(TestFixtures.P1)

    private val web = TestFixtures.process("w", ProjectProcessState.Idle, name = "Web", url = "http://localhost:4200/app?x=1")
    private val tests = TestFixtures.process("t", ProjectProcessState.Running, name = "Tests")

    private fun viewModel(state: ClientState = TestFixtures.processesClient(held = listOf(web, tests))) = viewModel(MutableStateFlow(state))

    private fun viewModel(state: MutableStateFlow<ClientState>) = ProcessesViewModel(state, calls, "e1", TestFixtures.P1)

    private fun refused(method: String, message: String, detail: Text? = null) =
        ActionResult.Failed(CallException.Remote(method, RpcError(RpcErrorCode.Conflict, message, detail = detail)))

    private val folderMissing = Text(
        code = "process_error_folder_missing",
        args = mapOf("folder" to KoeValue.Str("/nope")),
        text = "The folder /nope does not exist.",
    )

    /** The params of every call to [method], in order. */
    private fun sent(method: String): List<KoeValueConvertible> = calls.calls.filter { it.first == method }.map { it.second }

    // --- The list ---------------------------------------------------------------------------------------

    @Test
    fun `the list is loaded once the engine can answer, and then comes from the state`() {
        val state = MutableStateFlow(TestFixtures.processesClient(status = EngineStatus.Reconnecting))
        val vm = viewModel(state)
        assertEquals(Loadable.Loading, vm.page.value.content)
        assertFalse(vm.page.value.canAct)
        assertTrue("nothing asked while not connected", calls.loaded.isEmpty())

        state.value = TestFixtures.processesClient()
        assertEquals(listOf(scope), calls.loaded)
        assertTrue(vm.page.value.canAct)

        state.value = TestFixtures.processesClient(held = listOf(web, tests))
        assertEquals(Loadable.Loaded(listOf(web, tests)), vm.page.value.content)
        assertEquals(tests, vm.page.value.process("t"))
        assertEquals("loaded once", 1, calls.loaded.size)
    }

    @Test
    fun `a list that did not load shows the error until Reintentar, and a host without processes loads nothing`() {
        calls.listResult = ActionResult.Failed(CallException.Timeout("process.list", 1))
        val vm = viewModel(TestFixtures.processesClient())
        assertEquals(Loadable.Failed, vm.page.value.content)
        calls.listResult = ActionResult.Done(Unit)
        vm.retry()
        assertEquals(Loadable.Loading, vm.page.value.content)
        assertEquals(listOf(scope, scope), calls.loaded)

        calls.loaded.clear()
        viewModel(TestFixtures.processesClient(status = EngineStatus.Disconnected))
        assertTrue(calls.loaded.isEmpty())
    }

    @Test
    fun `a process's screen shows the list's failure with Reintentar, not a spinner forever, and closes once it is gone`() {
        calls.listResult = ActionResult.Failed(CallException.Timeout("process.list", 1))
        val state = MutableStateFlow(TestFixtures.processesClient())
        val vm = viewModel(state)
        assertEquals("the list failed: its process cannot load either", Loadable.Failed, vm.page.value.shown("t"))
        calls.listResult = ActionResult.Done(Unit)
        vm.retry()
        assertEquals(Loadable.Loading, vm.page.value.shown("t"))
        state.value = TestFixtures.processesClient(held = listOf(web, tests))
        assertEquals(Loadable.Loaded(tests), vm.page.value.shown("t"))
        state.value = TestFixtures.processesClient(held = listOf(web))
        assertEquals("removed: the screen closes", Loadable.Loaded(null), vm.page.value.shown("t"))
    }

    // --- The actions ------------------------------------------------------------------------------------

    @Test
    fun `a restart the engine refuses is told to whoever asked for it`() {
        calls.answers[RpcMethods.ProcessRestart.name] = { refused("process.restart", "not running") }
        val vm = viewModel()
        var failed = 0
        vm.restart(tests, onFailure = { failed++ })
        assertEquals(1, failed)
        calls.answers[RpcMethods.ProcessRestart.name] = { ActionResult.Done(it) }
        vm.restart(tests, onFailure = { failed++ })
        assertEquals(1, failed)
    }

    @Test
    fun `each action goes to the engine and the list waits for its event`() {
        listOf(RpcMethods.ProcessStart, RpcMethods.ProcessStop, RpcMethods.ProcessRestart, RpcMethods.ProcessRemove).forEach {
            calls.answers[it.name] = { ActionResult.Done(object : KoeValueConvertible { override fun toValue() = error("unused") }) }
        }
        val vm = viewModel()
        vm.start(web)
        vm.stop(tests)
        vm.restart(tests)
        vm.remove(web)
        // The quick button: a live process stops, the rest start.
        vm.toggle(tests)
        vm.toggle(web)
        assertEquals(
            listOf(
                "process.start" to ProcessStartParams(projectId = TestFixtures.P1, processId = "w"),
                "process.stop" to ProcessStopParams(projectId = TestFixtures.P1, processId = "t"),
                "process.restart" to ProcessRestartParams(projectId = TestFixtures.P1, processId = "t"),
                "process.remove" to ProcessRemoveParams(projectId = TestFixtures.P1, processId = "w"),
                "process.stop" to ProcessStopParams(projectId = TestFixtures.P1, processId = "t"),
                "process.start" to ProcessStartParams(projectId = TestFixtures.P1, processId = "w"),
            ),
            calls.calls,
        )
        assertEquals("the list is the state's, untouched by the results", listOf(web, tests), vm.page.value.processes)
        assertNull(vm.actionError.value)
    }

    @Test
    fun `an action the engine refuses shows its text, and one that did not reach it the snackbar`() = runTest(dispatcher) {
        calls.answers["process.start"] = { refused("process.start", "the folder /nope does not exist") }
        val vm = viewModel()
        val problems = mutableListOf<ActionProblem>()
        vm.problems.onEach { problems += it }.launchIn(backgroundScope)

        vm.start(web)
        assertEquals(EngineRefusal.Message("the folder /nope does not exist"), vm.actionError.value)
        assertTrue(problems.isEmpty())
        vm.dismissActionError()
        assertNull(vm.actionError.value)

        // With a detail, the detail (shown translated), not the message.
        calls.answers["process.start"] = { refused("process.start", "failed_precondition", folderMissing) }
        vm.start(web)
        assertEquals(EngineRefusal.Detail(folderMissing), vm.actionError.value)
        vm.dismissActionError()

        // Neither a detail nor a message: the snackbar, as before.
        calls.answers["process.start"] = { refused("process.start", " ") }
        vm.start(web)
        assertNull(vm.actionError.value)
        assertEquals(listOf(ActionProblem.Failed()), problems)
        problems.clear()

        vm.stop(tests)
        assertEquals(listOf(ActionProblem.NotConnected), problems)
        assertNull(vm.actionError.value)
    }

    @Test
    fun `Abrir en el navegador opens a localhost URL as it is in the engine's own preview`() {
        val vm = viewModel()
        assertEquals("http://localhost:4200/app?x=1", vm.browserUrl(web))
        // A process is no session's: the engine's own page, which changes no session's web view.
        assertEquals(LinkDestination.Preview(WebPages.enginePage("e1"), "http://localhost:4200/app?x=1"), vm.link(web))
        assertNull("no URL, no item", vm.browserUrl(tests))
        assertNull(vm.link(tests))
    }

    @Test
    fun `Abrir en el navegador opens any other URL in the system browser`() {
        val vm = viewModel()
        val docs = web.copy(url = "https://koecode.ai/docs")
        assertEquals(LinkDestination.Browser("https://koecode.ai/docs"), vm.link(docs))
    }

    // --- The editor -------------------------------------------------------------------------------------

    @Test
    fun `a new process gets the client's id and closes only when process define went`() {
        val vm = viewModel()
        vm.add()
        val draft = vm.editor.value!!.draft
        assertTrue(draft.isNew)
        assertTrue("a lower-case UUID", Regex("[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}").matches(draft.id))

        // Not connected: it stays open and says so.
        vm.change(draft.copy(name = " Docs ", command = " npm run docs ", folder = "  ", url = " http://localhost:3000 "))
        vm.save()
        assertEquals(ProcessDraftError.Problem(ActionProblem.NotConnected), vm.editor.value?.error)
        assertFalse(vm.editor.value!!.saving)

        // The engine refuses it: its text.
        calls.answers["process.define"] = { refused("process.define", "another process of the project is called Docs") }
        vm.save()
        assertEquals(ProcessDraftError.Problem(ActionProblem.Failed(EngineRefusal.Message("another process of the project is called Docs"))), vm.editor.value?.error)

        // With a detail: the detail.
        calls.answers["process.define"] = { refused("process.define", "failed_precondition", folderMissing) }
        vm.save()
        assertEquals(ProcessDraftError.Problem(ActionProblem.Failed(EngineRefusal.Detail(folderMissing))), vm.editor.value?.error)

        // Editing clears the error; then it goes and the editor closes.
        vm.change(vm.editor.value!!.draft.copy(name = "Docs"))
        assertNull(vm.editor.value?.error)
        calls.answer(RpcMethods.ProcessDefine, ProcessDefineResult(TestFixtures.process("x", ProjectProcessState.Idle, name = "Docs"), created = true))
        vm.save()
        assertNull(vm.editor.value)
        assertEquals(
            ProcessDefineParams(projectId = TestFixtures.P1, processId = draft.id, name = "Docs", command = "npm run docs", folder = null, url = "http://localhost:3000"),
            sent("process.define").last(),
        )
    }

    @Test
    fun `while it saves the fields do not change, so nothing typed is lost when it closes`() = runTest(dispatcher) {
        val vm = viewModel()
        vm.add()
        val draft = vm.editor.value!!.draft.copy(name = "Docs", command = "npm run docs")
        vm.change(draft)
        val held = CompletableDeferred<Unit>()
        calls.before = { method, _ -> if (method == RpcMethods.ProcessDefine.name) held.await() }
        calls.answer(RpcMethods.ProcessDefine, ProcessDefineResult(TestFixtures.process("x", ProjectProcessState.Idle, name = "Docs"), created = true))
        vm.save()
        assertTrue(vm.editor.value!!.saving)
        vm.change(draft.copy(url = "http://localhost:3000"))
        assertEquals(draft, vm.editor.value!!.draft)
        held.complete(Unit)
        assertNull(vm.editor.value)
    }

    @Test
    fun `the editor checks as the iPhone before asking the engine`() {
        val vm = viewModel()
        vm.add()
        vm.save()
        assertEquals(ProcessDraftError.NameRequired, vm.editor.value?.error)
        vm.change(vm.editor.value!!.draft.copy(name = "web", command = "npm start"))
        vm.save()
        assertEquals(ProcessDraftError.NameTaken("web"), vm.editor.value?.error)
        assertTrue("nothing sent", sent("process.define").isEmpty())

        // Editing a process keeps its id and may keep its own name.
        vm.edit(web)
        val draft = vm.editor.value!!.draft
        assertEquals(ProcessDraft(id = "w", isNew = false, name = "Web", command = "npm run web", url = "http://localhost:4200/app?x=1"), draft)
        calls.answer(RpcMethods.ProcessDefine, ProcessDefineResult(web, created = false))
        vm.change(draft.copy(command = "npm run dev"))
        vm.save()
        assertNull(vm.editor.value)
        assertEquals("w", (sent("process.define").single() as ProcessDefineParams).processId)

        vm.add()
        vm.closeEditor()
        assertNull(vm.editor.value)
    }
}
