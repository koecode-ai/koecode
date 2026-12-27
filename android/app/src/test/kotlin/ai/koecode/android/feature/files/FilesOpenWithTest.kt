// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.held
import ai.koecode.koewire.FileRangeKind
import ai.koecode.koewire.FileReadKind
import ai.koecode.koewire.FilesReadRangeParams
import ai.koecode.koewire.FilesReadRangeResult
import ai.koecode.koewire.FilesReadResult
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import androidx.lifecycle.ViewModelStore
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import kotlin.random.Random

/** «Abrir con…» in the files' viewer, and the copy of an image `files.read` gave whole. */
@OptIn(ExperimentalCoroutinesApi::class)
class FilesOpenWithTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    @get:Rule
    val temp = TemporaryFolder()

    private val ref = SessionRef("e1", "s1")
    private val root = "/home/dev/s1"
    private val bytes = Random(11).nextBytes(700_000)
    private val calls = FakeEngineCalls().apply {
        answers[RpcMethods.FilesReadRange.name] = { params ->
            val range = params as FilesReadRangeParams
            val start = minOf(range.offset, bytes.size.toLong()).toInt()
            val end = minOf(bytes.size.toLong(), range.offset + range.length).toInt()
            ActionResult.Done(FilesReadRangeResult(FileRangeKind.File, bytes.copyOfRange(start, end), bytes.size.toLong(), 1_000, end >= bytes.size))
        }
    }
    private lateinit var copiesRoot: File
    private val copies by lazy { ViewerCopies(temp.newFolder("viewer").also { copiesRoot = it }) }

    private fun client() = ClientState(
        listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s1").copy(fullPath = root)))),
    )

    private fun viewModel(
        name: String,
        read: FilesReadResult = FilesReadResult(kind = FileReadKind.Binary, bytes = bytes.size.toLong()),
        state: ClientState = client(),
        store: ViewModelStore = ViewModelStore(),
    ): FilesViewModel {
        calls.answer(RpcMethods.FilesRead, read)
        return store.held { FilesViewModel(MutableStateFlow(state), calls, ref, "$root/$name", true, work = dispatcher, copies = copies, io = dispatcher) }
    }

    private val FilesViewModel.preview: FileCopy? get() = page.value.preview

    private fun leftovers(): List<File> = copiesRoot.walk().filter(File::isFile).toList()

    private fun ranges() = calls.names().count { it == RpcMethods.FilesReadRange.name }

    @Test
    fun `Open with tapped while the copy downloads opens it once it is ready`() = with(TestScope(dispatcher)) {
        val gate = CompletableDeferred<Unit>()
        calls.before = { method, _ -> if (method == RpcMethods.FilesReadRange.name) gate.await() }
        val viewModel = viewModel("informe.docx")
        val opened = mutableListOf<File>()
        backgroundScope.launch { viewModel.opens.collect { opened += it } }

        viewModel.openWith()
        assertTrue(viewModel.preview!!.state is CopyState.Downloading)
        viewModel.openWith()
        assertEquals("nothing opens before the copy is whole", emptyList<File>(), opened)
        gate.complete(Unit)

        val ready = viewModel.preview!!.state as CopyState.Ready
        assertArrayEquals(bytes, ready.file.readBytes())
        assertEquals(listOf(ready.file), opened)
        assertFalse(viewModel.preview!!.openWhenReady)
    }

    @Test
    fun `no app for the type is said until Open with is tapped again`() = with(TestScope(dispatcher)) {
        val viewModel = viewModel("plano.dwg")
        val opened = mutableListOf<File>()
        backgroundScope.launch { viewModel.opens.collect { opened += it } }
        viewModel.openWith()
        viewModel.noAppOpens()
        assertTrue(viewModel.preview!!.noApp)
        assertTrue(viewModel.preview!!.state is CopyState.Ready)

        viewModel.openWith()
        assertFalse(viewModel.preview!!.noApp)
        assertEquals(2, opened.size)
        assertEquals("the copy is not downloaded again", 2, ranges())
    }

    @Test
    fun `cancelling Open with deletes the copy and does not open it later`() = with(TestScope(dispatcher)) {
        val gate = CompletableDeferred<Unit>()
        calls.before = { method, _ -> if (method == RpcMethods.FilesReadRange.name) gate.await() }
        val viewModel = viewModel("hoja.xlsx")
        val opened = mutableListOf<File>()
        backgroundScope.launch { viewModel.opens.collect { opened += it } }
        viewModel.openWith()
        viewModel.cancelDownload()
        gate.complete(Unit)
        dispatcher.scheduler.advanceUntilIdle()
        assertEquals(CopyState.NotDownloaded, viewModel.preview!!.state)
        assertEquals(emptyList<File>(), opened)
        assertEquals(emptyList<File>(), leftovers())
    }

    @Test
    fun `leaving the viewer deletes the copy made for Open with`() {
        val store = ViewModelStore()
        val viewModel = viewModel("presentacion.key", store = store)
        viewModel.openWith()
        assertEquals(1, leftovers().size)
        store.clear()
        assertEquals(emptyList<File>(), leftovers())
    }

    @Test
    fun `an image files read gave whole is shown from its bytes, and Open with copies them without the engine`() = with(TestScope(dispatcher)) {
        val svg = "<svg xmlns=\"http://www.w3.org/2000/svg\"/>".toByteArray()
        val viewModel = viewModel("logo.svg", FilesReadResult(kind = FileReadKind.Image, data = svg, bytes = svg.size.toLong()))
        assertEquals(FileCopy(FilePreview.Image, svg.size.toLong()), viewModel.preview)
        assertEquals("not downloaded when it opens", emptyList<File>(), leftovers())

        val opened = mutableListOf<File>()
        backgroundScope.launch { viewModel.opens.collect { opened += it } }
        viewModel.openWith()
        val ready = viewModel.preview!!.state as CopyState.Ready
        assertArrayEquals(svg, ready.file.readBytes())
        assertEquals("logo.svg", ready.file.name)
        assertEquals(listOf(ready.file), opened)
        assertEquals(0, ranges())
    }

    @Test
    fun `a large image downloads and its copy is the image viewer's file`() {
        val viewModel = viewModel("foto.jpg", FilesReadResult(kind = FileReadKind.TooLarge, bytes = bytes.size.toLong()))
        assertEquals(FilePreview.Image, viewModel.preview!!.kind)
        assertArrayEquals(bytes, (viewModel.preview!!.state as CopyState.Ready).file.readBytes())
    }

    @Test
    fun `writing a copy that is already here fails without leaving it`() {
        val dir = temp.newFolder("ro")
        val target = File(dir, "missing/sub/x.png")
        val result = FileDownload.write(target, byteArrayOf(1))
        assertTrue(result is DownloadResult.Failed)
        assertFalse(target.exists())
        val ok = FileDownload.write(File(dir, "ok.png"), byteArrayOf(1, 2))
        assertEquals(2L, (ok as DownloadResult.Done).size)
    }
}
