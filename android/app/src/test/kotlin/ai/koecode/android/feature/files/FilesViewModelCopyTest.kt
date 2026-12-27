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
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import kotlin.random.Random

/** The viewer's copy of a file `files.read` does not give whole: when it downloads, cancelling, failing and leaving. */
@OptIn(ExperimentalCoroutinesApi::class)
class FilesViewModelCopyTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    @get:Rule
    val temp = TemporaryFolder()

    private val ref = SessionRef("e1", "s1")
    private val root = "/home/dev/s1"
    private val bytes = Random(7).nextBytes(1_300_000)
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

    /** The viewer of [name], which `files.read` gives as [read]. */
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

    /** The files left in the copies' folder. */
    private fun leftovers(): List<File> = copiesRoot.walk().filter(File::isFile).toList()

    private fun ranges() = calls.names().count { it == RpcMethods.FilesReadRange.name }

    @Test
    fun `a PDF downloads as soon as it opens, a range at a time, into a copy`() {
        val viewModel = viewModel("manual.pdf")
        val ready = viewModel.preview!!.state as CopyState.Ready
        assertEquals(FilePreview.Pdf, viewModel.preview!!.kind)
        assertEquals("manual.pdf", ready.file.name)
        assertArrayEquals(bytes, ready.file.readBytes())
        assertEquals(bytes.size.toLong(), ready.size)
        assertEquals(3, ranges())
        val first = calls.calls.first { it.first == RpcMethods.FilesReadRange.name }.second as FilesReadRangeParams
        assertEquals(FilesReadRangeParams(sessionId = "s1", path = "$root/manual.pdf", offset = 0, length = FileDownload.CHUNK), first)
    }

    @Test
    fun `an image too large for files read, a video and an audio download too`() {
        assertTrue(viewModel("foto.jpg", FilesReadResult(kind = FileReadKind.TooLarge, bytes = bytes.size.toLong())).preview!!.state is CopyState.Ready)
        assertTrue(viewModel("demo.mp4").preview!!.state is CopyState.Ready)
        assertTrue(viewModel("voz.m4a").preview!!.state is CopyState.Ready)
    }

    @Test
    fun `another type waits for Open with, then opens the same copy again without downloading`() = with(TestScope(dispatcher)) {
        val viewModel = viewModel("informe.docx")
        assertEquals(FileCopy(FilePreview.OpenWith, bytes.size.toLong()), viewModel.preview)
        assertEquals(0, ranges())

        val opened = mutableListOf<File>()
        backgroundScope.launch { viewModel.opens.collect { opened += it } }
        viewModel.openWith()
        val ready = viewModel.preview!!.state as CopyState.Ready
        assertEquals(listOf(ready.file), opened)
        assertEquals(3, ranges())

        viewModel.openWith()
        assertEquals(listOf(ready.file, ready.file), opened)
        assertEquals("no second download", 3, ranges())
    }

    @Test
    fun `a text too large to show goes to Open with`() {
        val viewModel = viewModel("server.log", FilesReadResult(kind = FileReadKind.TooLarge, bytes = 6_000_000))
        assertEquals(FileCopy(FilePreview.OpenWith, 6_000_000), viewModel.preview)
        assertEquals(0, ranges())
    }

    @Test
    fun `cancelling stops the download, deletes what was written, and Retry starts again`() {
        val gate = CompletableDeferred<Unit>()
        var asked = 0
        calls.before = { method, _ -> if (method == RpcMethods.FilesReadRange.name && ++asked > 1) gate.await() }
        val viewModel = viewModel("manual.pdf")
        val downloading = viewModel.preview!!.state as CopyState.Downloading
        assertEquals(FileDownload.CHUNK to bytes.size.toLong(), downloading.received to downloading.total)
        assertTrue(leftovers().isNotEmpty())

        viewModel.cancelDownload()
        dispatcher.scheduler.advanceUntilIdle()
        assertEquals(CopyState.NotDownloaded, viewModel.preview!!.state)
        assertEquals(emptyList<File>(), leftovers())
        val sent = ranges()
        gate.complete(Unit)
        assertEquals("nothing more is asked", sent, ranges())

        viewModel.retry()
        assertArrayEquals(bytes, (viewModel.preview!!.state as CopyState.Ready).file.readBytes())
    }

    @Test
    fun `leaving the viewer deletes the copy, also while it downloads`() {
        val store = ViewModelStore()
        val viewModel = viewModel("manual.pdf", store = store)
        assertTrue(viewModel.preview!!.state is CopyState.Ready)
        assertEquals(1, leftovers().size)
        store.clear()
        assertEquals(emptyList<File>(), leftovers())

        val gate = CompletableDeferred<Unit>()
        calls.before = { method, _ -> if (method == RpcMethods.FilesReadRange.name) gate.await() }
        val other = ViewModelStore()
        assertTrue(viewModel("demo.mp4", store = other).preview!!.state is CopyState.Downloading)
        other.clear()
        dispatcher.scheduler.advanceUntilIdle()
        assertEquals(emptyList<File>(), leftovers())
    }

    @Test
    fun `a failed download says why and leaves no copy`() {
        calls.answers[RpcMethods.FilesReadRange.name] = { ActionResult.NotConnected }
        val viewModel = viewModel("manual.pdf")
        assertEquals(CopyState.Failed(DownloadError.Disconnected), viewModel.preview!!.state)
        assertEquals(emptyList<File>(), leftovers())
    }

    @Test
    fun `an empty file is not asked to the engine`() {
        val viewModel = viewModel("vacio.pdf", FilesReadResult(kind = FileReadKind.Binary, bytes = 0))
        val ready = viewModel.preview!!.state as CopyState.Ready
        assertEquals(0L, ready.file.length())
        assertEquals(0, ranges())
    }

    @Test
    fun `rescanning deletes the copy before reading again`() {
        val viewModel = viewModel("manual.pdf")
        val first = (viewModel.preview!!.state as CopyState.Ready).file
        viewModel.rescan()
        val second = (viewModel.preview!!.state as CopyState.Ready).file
        assertTrue(first != second && !first.exists())
        assertEquals(listOf(second), leftovers())
    }
}
