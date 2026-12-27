// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.android.held
import ai.koecode.connection.CallException
import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.Capability
import ai.koecode.koewire.FileRangeKind
import ai.koecode.koewire.FileReadKind
import ai.koecode.koewire.FilesChanged
import ai.koecode.koewire.FilesReadRangeParams
import ai.koecode.koewire.FilesReadRangeResult
import ai.koecode.koewire.FilesReadResult
import ai.koecode.koewire.FilesUnwatchParams
import ai.koecode.koewire.FilesWatchResult
import ai.koecode.koewire.FilesWriteParams
import ai.koecode.koewire.FilesWriteResult
import ai.koecode.koewire.Frame
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionRef
import androidx.lifecycle.ViewModelStore
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

/** The file on screen kept up to date: its watch, what it reads and when, and what is typed left alone. */
@OptIn(ExperimentalCoroutinesApi::class)
class FreshFileTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    @get:Rule
    val temp = TemporaryFolder()

    private val ref = SessionRef("e1", "s1")
    private val path = "/tmp/plan.md"

    /** What the engine has; null: no file. */
    private var disk: String? = "uno"
    private val calls = FakeEngineCalls().apply {
        answer(RpcMethods.FilesWatch, FilesWatchResult())
        answers[RpcMethods.FilesRead.name] = { ActionResult.Done(read()) }
        answers[RpcMethods.FilesWrite.name] = { params ->
            params as FilesWriteParams
            if (params.ifVersion != null && params.ifVersion != disk?.let(::version)) {
                refused(RpcErrorCode.Conflict, Text(code = "file_changed", text = "changed"))
            } else {
                disk = params.content
                ActionResult.Done(FilesWriteResult(version(params.content)))
            }
        }
    }

    private fun version(content: String) = "v:$content"

    private fun read(): FilesReadResult =
        disk?.let { FilesReadResult(kind = FileReadKind.Text, content = it, version = version(it)) } ?: FilesReadResult(kind = FileReadKind.Unreadable)

    private fun refused(code: RpcErrorCode, detail: Text? = null) = ActionResult.Failed(CallException.Remote("files", RpcError(code, "no", detail)))

    private fun client(connection: Int = 1, status: EngineStatus = EngineStatus.Connected, watches: Boolean = true): ClientState {
        val engine = TestFixtures.engine(
            "e1",
            status = status,
            sessions = listOf(TestFixtures.session("s1").copy(fullPath = "/home/dev/s1")),
            capabilities = if (watches) setOf(Capability.FilesWatch) else emptySet(),
        )
        return ClientState(listOf(engine.copy(state = engine.state.copy(connections = connection))))
    }

    private val state = MutableStateFlow(client())
    private val store = ViewModelStore()

    private fun viewModel(copies: ViewerCopies? = null) =
        store.held { FilesViewModel(state, calls, ref, path, file = true, work = dispatcher, copies = copies, io = dispatcher) }

    /** Another program changes the file, and the engine says so. */
    private fun change(text: String?) {
        disk = text
        tell()
    }

    private fun tell(ended: Boolean? = null, of: String = path) {
        calls.events.tryEmit(SessionEvent.Stream(Frame(FilesChanged(sessionId = "s1", path = of, ended = ended))))
    }

    private fun count(method: String) = calls.names().count { it == method }
    private val watch = RpcMethods.FilesWatch.name
    private val reads = RpcMethods.FilesRead.name

    private val FilesViewModel.shown: FilesContent.File get() = page.value.content.loaded as FilesContent.File
    private val FilesViewModel.editor: FileEditor get() = page.value.editor!!

    @Test
    fun `it is watched and then read, and shows each change, also deleted and back`() {
        val vm = viewModel()
        assertEquals(listOf(watch, reads), calls.names())
        change("dos")
        assertEquals("dos", vm.shown.text)
        tell(of = "/tmp/otro.md")
        assertEquals("another file's is not its", 2, count(reads))
        change(null)
        assertEquals(ReadFile.Unreadable, vm.shown.file)
        change("tres")
        assertEquals("tres", vm.shown.text)
        assertEquals(1, count(watch))
    }

    @Test
    fun `leaving drops the watch, once its answer is here`() {
        viewModel()
        store.clear()
        assertEquals(listOf(RpcMethods.FilesUnwatch.name to FilesUnwatchParams(sessionId = "s1", path = path)), calls.posted)

        calls.posted.clear()
        val gate = CompletableDeferred<Unit>()
        calls.before = { method, _ -> if (method == watch) gate.await() }
        viewModel()
        store.clear()
        assertTrue(calls.posted.isEmpty())
        gate.complete(Unit)
        assertEquals(listOf(RpcMethods.FilesUnwatch.name), calls.posted.map { it.first })
    }

    @Test
    fun `a change told while it is read is read after it`() {
        val vm = viewModel()
        val gate = CompletableDeferred<Unit>()
        calls.before = { method, _ -> if (method == reads) gate.await() }
        change("dos")
        change("tres")
        change("cuatro")
        assertEquals("one at a time", 2, count(reads))
        gate.complete(Unit)
        assertEquals("cuatro", vm.shown.text)
        assertEquals(3, count(reads))
    }

    @Test
    fun `what is typed and its version stay, and a save over another version asks`() {
        val vm = viewModel()
        vm.edit()
        vm.type("mío")
        change("del agente")
        assertEquals(FileDraft("uno", "mío", version("uno")), vm.editor.draft)
        assertEquals("the viewer under it has the new one", "del agente", vm.shown.text)

        vm.save()
        assertTrue(vm.editor.confirmOverwrite)
        assertEquals("mío", vm.editor.draft.text)
        vm.keepEditing()
        vm.stopEditing()
        assertEquals("del agente", vm.shown.text)

        vm.edit()
        change("otra vez")
        assertEquals("an editor without changes follows it", FileDraft("otra vez", version = version("otra vez")), vm.editor.draft)
        change(null)
        assertNull("and leaves with its text", vm.page.value.editor)
    }

    @Test
    fun `a read asked before a save does not bring the old text back`() {
        val vm = viewModel()
        vm.edit()
        vm.type("mío")
        val gate = CompletableDeferred<Unit>()
        var first = true
        calls.before = { method, _ ->
            if (method == reads && first) {
                gate.await()
                calls.answers[reads] = {
                    calls.answers[reads] = { ActionResult.Done(read()) }
                    ActionResult.Done(FilesReadResult(kind = FileReadKind.Text, content = "vieja", version = version("vieja")))
                }
            }
            if (method == reads) first = false
        }
        tell()
        vm.save()
        assertEquals("mío", vm.shown.text)
        gate.complete(Unit)
        assertEquals("mío", vm.shown.text)
    }

    @Test
    fun `discarded while it is saved, the next save waits for that one`() {
        val vm = viewModel()
        vm.edit()
        vm.type("primera")
        val gate = CompletableDeferred<Unit>()
        calls.before = { method, _ -> if (method == RpcMethods.FilesWrite.name) gate.await() }
        vm.save()
        vm.stopEditing()
        vm.edit()
        vm.type("segunda")
        vm.save()
        assertEquals(1, count(RpcMethods.FilesWrite.name))
        gate.complete(Unit)
        assertEquals("primera", disk)
        assertTrue("it was typed over the text from before", vm.editor.confirmOverwrite)
        assertEquals("segunda", vm.editor.draft.text)
    }

    @Test
    fun `a watch that is over is asked again without an unwatch, and the file read`() {
        val vm = viewModel()
        calls.calls.clear()
        disk = "dos"
        tell(ended = true)
        assertEquals(listOf(watch, reads), calls.names())
        assertEquals("dos", vm.shown.text)
        assertTrue(calls.posted.isEmpty())
    }

    @Test
    fun `refused then, it is asked once the file can be read`() {
        val vm = viewModel()
        calls.answers[watch] = { refused(RpcErrorCode.NotFound) }
        disk = null
        tell(ended = true)
        assertEquals(ReadFile.Unreadable, vm.shown.file)

        calls.answer(RpcMethods.FilesWatch, FilesWatchResult())
        disk = "vuelve"
        vm.rescan()
        assertEquals("vuelve", vm.shown.text)
        change("y sigue")
        assertEquals("y sigue", vm.shown.text)
        store.clear()
        assertEquals(1, calls.posted.size)
    }

    @Test
    fun `the end of a watch that comes before the answer to the next one is not lost`() {
        val vm = viewModel()
        val gate = CompletableDeferred<Unit>()
        calls.before = { method, _ -> if (method == watch) gate.await() }
        tell(ended = true)
        tell(ended = true)
        assertEquals(2, count(watch))
        gate.complete(Unit)
        assertEquals(3, count(watch))
        change("dos")
        assertEquals("dos", vm.shown.text)
    }

    @Test
    fun `each connection watches it again and reads it, one whose drop was not seen too`() {
        val vm = viewModel()
        state.value = client(status = EngineStatus.Reconnecting)
        disk = "dos"
        state.value = client(connection = 2)
        assertEquals("dos", vm.shown.text)
        assertEquals(2, count(watch))
        disk = "tres"
        state.value = client(connection = 3)
        assertEquals("tres", vm.shown.text)
        assertEquals(3, count(watch))
    }

    @Test
    fun `an engine without files_watch is not asked to, and is read as before`() {
        state.value = client(watches = false)
        val vm = viewModel()
        state.value = client(connection = 2, watches = false)
        assertEquals(listOf(reads), calls.names())
        store.clear()
        assertTrue(calls.posted.isEmpty())
        assertEquals("uno", vm.shown.text)
    }

    @Test
    fun `a copy is brought again only when the file is another`() {
        var bytes = byteArrayOf(1, 2, 3)
        var modified = 1_000L
        calls.answers[reads] = { ActionResult.Done(FilesReadResult(kind = FileReadKind.Binary, bytes = 3)) }
        calls.answers[RpcMethods.FilesReadRange.name] = { params ->
            params as FilesReadRangeParams
            val end = minOf(bytes.size.toLong(), params.offset + params.length).toInt()
            ActionResult.Done(FilesReadRangeResult(FileRangeKind.File, bytes.copyOfRange(params.offset.toInt(), end), bytes.size.toLong(), modified, end >= bytes.size))
        }
        val vm = store.held { FilesViewModel(state, calls, ref, "/tmp/plano.pdf", file = true, work = dispatcher, copies = ViewerCopies(temp.newFolder()), io = dispatcher) }
        val first = vm.page.value.preview!!.state as CopyState.Ready
        tell(of = "/tmp/plano.pdf")
        assertEquals("the same", first, vm.page.value.preview!!.state)

        bytes = byteArrayOf(4, 5, 6)
        modified = 2_000
        tell(of = "/tmp/plano.pdf")
        val second = vm.page.value.preview!!.state as CopyState.Ready
        assertArrayEquals(bytes, second.file.readBytes())
        assertTrue(!first.file.exists())
    }
}
