// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.connection.CallException
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.koewire.FileEntry
import ai.koecode.koewire.FileReadKind
import ai.koecode.koewire.FilesListParams
import ai.koecode.koewire.FilesListResult
import ai.koecode.koewire.FilesReadParams
import ai.koecode.koewire.FilesReadResult
import ai.koecode.koewire.GitFileStatus
import ai.koecode.koewire.GitStatusParams
import ai.koecode.koewire.GitStatusResult
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionRef
import ai.koecode.ui.theme.KcColors
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** A folder with its git colours, the viewer's kinds, and when it loads. */
@OptIn(ExperimentalCoroutinesApi::class)
class FilesViewModelTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val ref = SessionRef("e1", "s1")
    private val root = "/home/dev/s1"
    private val calls = FakeEngineCalls().apply {
        answer(RpcMethods.FilesList, FilesListResult(listOf(FileEntry("src", true), FileEntry("a.kt", false), FileEntry("b.kt", false), FileEntry("c.kt", false))))
        answer(RpcMethods.GitStatus, GitStatusResult(mapOf("$root/a.kt" to GitFileStatus.Modified, "$root/c.kt" to GitFileStatus.Untracked, "$root/src" to GitFileStatus.Added)))
    }

    private fun client(
        status: EngineStatus = EngineStatus.Connected,
        fullPath: String = root,
    ) = ClientState(
        listOf(TestFixtures.engine("e1", status = status, sessions = listOf(TestFixtures.session("s1").copy(fullPath = fullPath)))),
    )

    private fun viewModel(path: String? = null, file: Boolean = false, state: ClientState = client()) =
        FilesViewModel(MutableStateFlow(state), calls, ref, path, file, work = dispatcher)

    private fun read(result: FilesReadResult): ReadFile {
        calls.answer(RpcMethods.FilesRead, result)
        return ((viewModel("$root/x", file = true).page.value.content as Loadable.Loaded).value as FilesContent.File).file
    }

    private val FilesPage.folder: FilesContent.Folder? get() = content.loaded as? FilesContent.Folder

    @Test
    fun `the session's folder lists its entries with the files' git states`() {
        val page = viewModel().page.value
        assertEquals(listOf("files.list", "git.status"), calls.names())
        assertEquals(FilesListParams(sessionId = "s1", path = root), calls.calls[0].second)
        assertEquals(GitStatusParams(sessionId = "s1"), calls.calls[1].second)
        assertEquals("s1" to root, page.title to page.path)
        assertEquals(
            listOf(
                FileItem("src", "$root/src", isDir = true),
                FileItem("a.kt", "$root/a.kt", isDir = false, status = GitFileStatus.Modified),
                FileItem("b.kt", "$root/b.kt", isDir = false),
                FileItem("c.kt", "$root/c.kt", isDir = false, status = GitFileStatus.Untracked),
            ),
            page.folder!!.items,
        )
    }

    @Test
    fun `a folder below is named by its path`() {
        val page = viewModel("$root/src").page.value
        assertEquals("src", page.title)
        assertEquals("$root/src/a.kt", page.folder!!.items[1].path)
    }

    @Test
    fun `the session's folder waits for the session to be known`() {
        val state = MutableStateFlow(ClientState(listOf(TestFixtures.engine("e1"))))
        val vm = FilesViewModel(state, calls, ref, null, false, work = dispatcher)
        assertEquals(Loadable.Loading, vm.page.value.content)
        assertTrue(calls.calls.isEmpty())

        state.value = client()
        assertEquals(listOf("files.list", "git.status"), calls.names())
        assertTrue(vm.page.value.folder != null)
    }

    @Test
    fun `an unanswered git status still shows the folder`() {
        calls.answers.remove(RpcMethods.GitStatus.name)
        assertEquals(4, viewModel().page.value.folder!!.items.size)
    }

    @Test
    fun `a file is read for the viewer, by its kind`() {
        val text = read(FilesReadResult(kind = FileReadKind.Text, content = "uno\r\ndos larga\ntres\n")) as ReadFile.Text
        assertEquals(listOf("uno", "dos larga", "tres"), text.lines)
        assertEquals(9, text.longest)
        assertEquals(FilesReadParams(sessionId = "s1", path = "$root/x"), calls.calls.last().second)

        val png = byteArrayOf(1, 2, 3)
        val image = read(FilesReadResult(kind = FileReadKind.Image, data = png, bytes = 3)) as ReadFile.Image
        assertArrayEquals(png, image.data)
        assertEquals(3L, image.bytes)

        assertEquals(ReadFile.Binary(512), read(FilesReadResult(kind = FileReadKind.Binary, bytes = 512)))
        assertEquals(ReadFile.TooLarge(6_000_000), read(FilesReadResult(kind = FileReadKind.TooLarge, bytes = 6_000_000)))
        assertEquals(ReadFile.Unreadable, read(FilesReadResult(kind = FileReadKind.Unreadable)))
        assertEquals("a kind this version does not know", ReadFile.Unreadable, read(FilesReadResult(kind = FileReadKind.Unknown("socket"))))
        assertEquals("a text without its text", ReadFile.Unreadable, read(FilesReadResult(kind = FileReadKind.Text)))
    }

    @Test
    fun `a file that turns out to be a folder opens as one`() {
        calls.answer(RpcMethods.FilesRead, FilesReadResult(kind = FileReadKind.Directory))
        val page = viewModel("$root/src", file = true).page.value
        assertEquals(listOf("files.read", "files.list", "git.status"), calls.names())
        assertTrue(page.folder != null)
    }

    @Test
    fun `an engine that does not answer offers to rescan`() {
        calls.answers[RpcMethods.FilesList.name] = { ActionResult.Failed(CallException.Timeout("files.list", 15_000)) }
        val viewModel = viewModel()
        assertEquals(Loadable.Failed, viewModel.page.value.content)

        calls.answer(RpcMethods.FilesList, FilesListResult(emptyList()))
        viewModel.rescan()
        assertEquals(Loadable.Loaded(FilesContent.Folder(emptyList())), viewModel.page.value.content)
    }

    @Test
    fun `it waits for the engine, and a session without a folder cannot be browsed`() {
        val state = MutableStateFlow(client(status = EngineStatus.Reconnecting))
        val viewModel = FilesViewModel(state, calls, ref, null, false, work = dispatcher)
        assertEquals(Loadable.Loading, viewModel.page.value.content)
        assertEquals(emptyList<String>(), calls.names())
        state.value = client()
        assertTrue(viewModel.page.value.folder != null)

        calls.calls.clear()
        state.value = client(status = EngineStatus.Reconnecting)
        state.value = client()
        assertEquals("loaded: a reconnection does not ask again", emptyList<String>(), calls.names())

        val noFolder = viewModel(state = client(fullPath = ""))
        assertEquals(Loadable.Failed, noFolder.page.value.content)
        assertEquals(emptyList<String>(), calls.names())
    }

    @Test
    fun `paths and names`() {
        assertEquals("/a", FileItem.child("/", "a"))
        assertEquals("/r/a", FileItem.child("/r", "a"))
        assertEquals("koecode", nameOf("/home/dev/koecode/"))
        assertEquals("/", nameOf("/"))
    }

    @Test
    fun `the iPad's git colours`() {
        assertEquals(KcColors.StatusOnline, statusColor(GitFileStatus.Untracked))
        assertEquals(KcColors.StatusOnline, statusColor(GitFileStatus.Added))
        assertEquals(KcColors.StatusPending, statusColor(GitFileStatus.Modified))
        assertEquals(KcColors.StatusError, statusColor(GitFileStatus.Deleted))
        assertEquals(KcColors.StatusError, statusColor(GitFileStatus.Conflicted))
        assertEquals(KcColors.Blue, statusColor(GitFileStatus.Renamed))
        assertNull(statusColor(GitFileStatus.Ignored))
        assertNull(statusColor(null))
    }
}
