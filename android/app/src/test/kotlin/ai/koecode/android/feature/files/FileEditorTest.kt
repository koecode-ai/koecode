// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.feature.common.SaveError
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.connection.CallException
import ai.koecode.koewire.FileReadKind
import ai.koecode.koewire.FilesReadResult
import ai.koecode.koewire.FilesWriteParams
import ai.koecode.koewire.FilesWriteResult
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** Editing a text file: what can be edited, saving, a file changed on the engine, and failed saves. */
@OptIn(ExperimentalCoroutinesApi::class)
class FileEditorTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val ref = SessionRef("e1", "s1")
    private val path = "/home/dev/s1/notas.txt"

    /** What the engine has: files.read answers it, files.write replaces it. */
    private var onEngine = "uno\n"
    private val calls = FakeEngineCalls().apply {
        answers[RpcMethods.FilesRead.name] = { ActionResult.Done(FilesReadResult(kind = FileReadKind.Text, content = onEngine, version = version(onEngine))) }
        answers[RpcMethods.FilesWrite.name] = { params ->
            params as FilesWriteParams
            if (params.ifVersion != null && params.ifVersion != version(onEngine)) {
                refused(RpcErrorCode.Conflict, Text(code = "file_changed", text = "changed"))
            } else {
                onEngine = params.content
                ActionResult.Done(FilesWriteResult(version(onEngine)))
            }
        }
    }

    private fun version(content: String) = "v:$content"

    private val client = ClientState(
        listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s1").copy(fullPath = "/home/dev/s1")))),
    )

    private fun viewModel() = FilesViewModel(MutableStateFlow(client), calls, ref, path, file = true, work = dispatcher)

    private fun refused(code: RpcErrorCode, detail: Text? = null) = ActionResult.Failed(CallException.Remote("files.write", RpcError(code, "no", detail)))

    private val FilesPage.shown: FilesContent.File get() = content.loaded as FilesContent.File

    @Test
    fun `only a text file that fits the editor offers Edit`() {
        assertTrue(FilesContent.File.text("a\nb").editable)
        assertFalse(FilesContent.File.text("x".repeat(FileDraft.EDIT_LIMIT + 1)).editable)
        assertFalse(FilesContent.File(ReadFile.Image(byteArrayOf(1), 1)).editable)
        assertFalse(FilesContent.File(ReadFile.Binary(10)).editable)
        assertFalse(FilesContent.File(ReadFile.TooLarge(6_000_000)).editable)
        assertFalse(FilesContent.File(ReadFile.Unreadable).editable)

        assertTrue(viewModel().page.value.canEdit)
        calls.answer(RpcMethods.FilesRead, FilesReadResult(kind = FileReadKind.Binary, bytes = 4))
        val binary = viewModel()
        binary.edit()
        assertFalse(binary.page.value.canEdit)
        assertNull(binary.page.value.editor)
    }

    @Test
    fun `the editor keeps the whole text, even a line the viewer cuts`() {
        onEngine = "x".repeat(ReadFile.Text.MAX_COLUMNS + 10)
        val vm = viewModel()
        vm.edit()
        assertEquals(onEngine, vm.page.value.editor!!.draft.text)
    }

    @Test
    fun `a draft knows its changes`() {
        val draft = FileDraft("uno\n")
        assertFalse(draft.hasChanges)
        assertTrue(draft.copy(text = "dos\n").hasChanges)
    }

    @Test
    fun `save writes the text and the viewer shows it`() {
        val vm = viewModel()
        vm.edit()
        assertFalse("nothing changed yet", vm.page.value.editor!!.canSave)
        vm.type("uno\ndos\n")
        assertTrue(vm.page.value.editor!!.canSave)
        calls.calls.clear()

        vm.save()
        assertEquals(
            listOf(RpcMethods.FilesWrite.name to FilesWriteParams(sessionId = "s1", path = path, content = "uno\ndos\n", ifVersion = version("uno\n"))),
            calls.calls,
        )
        val page = vm.page.value
        assertNull(page.editor)
        assertEquals(listOf("uno", "dos"), (page.shown.file as ReadFile.Text).lines)
        assertEquals("uno\ndos\n", page.shown.text)

        // Editing again starts from what was saved.
        vm.edit()
        assertEquals(FileDraft("uno\ndos\n", version = version("uno\ndos\n")), vm.page.value.editor!!.draft)
    }

    @Test
    fun `a file changed on the engine is not overwritten without confirming`() {
        val vm = viewModel()
        vm.edit()
        vm.type("mío\n")
        onEngine = "del agente\n"
        calls.calls.clear()

        vm.save()
        assertTrue(vm.page.value.editor!!.confirmOverwrite)
        assertNull(vm.page.value.editor!!.error)
        assertFalse(vm.page.value.editor!!.canSave)
        vm.save()
        assertEquals("a second Save asks nothing", listOf("files.write"), calls.names())
        assertEquals("del agente\n", onEngine)

        vm.keepEditing()
        assertEquals("mío\n", vm.page.value.editor!!.draft.text)
        assertFalse(vm.page.value.editor!!.confirmOverwrite)
        assertEquals("del agente\n", onEngine)

        vm.save()
        assertTrue(vm.page.value.editor!!.confirmOverwrite)
        calls.calls.clear()
        vm.overwrite()
        assertEquals("confirmed: written over whatever it has", null, (calls.calls.single().second as FilesWriteParams).ifVersion)
        assertEquals("mío\n", onEngine)
        assertNull(vm.page.value.editor)
    }

    @Test
    fun `a failed save keeps the text and says why`() {
        val vm = viewModel()
        vm.edit()
        vm.type("nuevo\n")

        calls.answers[RpcMethods.FilesWrite.name] = { refused(RpcErrorCode.InvalidParams) }
        vm.save()
        assertEquals(SaveError.Refused, vm.page.value.editor!!.error)
        assertEquals("nuevo\n", vm.page.value.editor!!.draft.text)
        assertFalse(vm.page.value.editor!!.saving)

        calls.answers[RpcMethods.FilesWrite.name] = { refused(RpcErrorCode.NotFound) }
        vm.save()
        assertEquals(SaveError.Gone, vm.page.value.editor!!.error)

        calls.answers[RpcMethods.FilesWrite.name] = { refused(RpcErrorCode.Internal) }
        vm.save()
        assertTrue(vm.page.value.editor!!.error is SaveError.Other)
        assertEquals("uno\n", onEngine)
    }

    @Test
    fun `a disconnected engine saves nothing and keeps the text`() {
        val vm = viewModel()
        vm.edit()
        vm.type("sin conexión\n")
        calls.answers.remove(RpcMethods.FilesWrite.name)

        vm.save()
        assertEquals("uno\n", onEngine)
        assertEquals(SaveError.Other(ActionProblem.NotConnected), vm.page.value.editor!!.error)
        assertEquals("sin conexión\n", vm.page.value.editor!!.draft.text)
        assertFalse(vm.page.value.editor!!.confirmOverwrite)
    }

    @Test
    fun `leaving the editor shows the viewer as it was`() {
        val vm = viewModel()
        vm.edit()
        vm.type("descartado\n")
        vm.stopEditing()
        assertNull(vm.page.value.editor)
        assertEquals("uno\n", vm.page.value.shown.text)
    }
}
