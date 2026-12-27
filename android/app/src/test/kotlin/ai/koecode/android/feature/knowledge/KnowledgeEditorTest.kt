// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.knowledge

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.SaveError
import ai.koecode.connection.CallException
import ai.koecode.koewire.KnowledgeAuthor
import ai.koecode.koewire.KnowledgeDeleteParams
import ai.koecode.koewire.KnowledgeDeleteResult
import ai.koecode.koewire.KnowledgeGetResult
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.koewire.KnowledgeSaveParams
import ai.koecode.koewire.KnowledgeSaveResult
import ai.koecode.koewire.KnowledgeScope
import ai.koecode.koewire.KnowledgeSetKindParams
import ai.koecode.koewire.KnowledgeSetKindResult
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.CreationId
import ai.koecode.state.EngineStatus
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.testing.fixtures.KoeWireFixtures
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** The knowledge editor: its draft rules, the editor's save and its errors, and the reader's kind and delete. */
@OptIn(ExperimentalCoroutinesApi::class)
class KnowledgeEditorTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val calls = FakeEngineCalls()
    private val project = KnowledgeScopeRef.project(TestFixtures.P1)

    private val stored = KoeWireFixtures.knowledgeEntry(
        "k1", "Probar", kind = KnowledgeKind.Procedure, description = "Cuándo", tags = listOf("a", "b"), slug = "probar",
        author = KnowledgeAuthor.Session, authorSession = "koecode", reviewed = false,
    )

    private fun client(status: EngineStatus = EngineStatus.Connected) =
        MutableStateFlow(ClientState(listOf(TestFixtures.engine("e1", status = status))))

    private val ids = CreationId()

    private fun refused(code: RpcErrorCode, method: String = "knowledge.save"): ActionResult<Nothing> =
        ActionResult.Failed(CallException.Remote(method, RpcError(code, "x")))

    private fun editing(state: MutableStateFlow<ClientState> = client()): KnowledgeEditorViewModel {
        calls.answer(RpcMethods.KnowledgeGet, KnowledgeGetResult(stored, "Cuerpo", emptyList()))
        return KnowledgeEditorViewModel(state, calls, "e1", project, "k1")
    }

    // --- The draft --------------------------------------------------------------------------------------

    @Test
    fun `a new entry needs a title, a description and a body, and sends all of them`() {
        var draft = KnowledgeDraft.newOf(KnowledgeKind.Note)
        assertTrue(draft.isNew)
        assertFalse(draft.hasChanges)
        assertFalse(draft.canSave)
        draft = draft.edit(draft.fields.copy(title = " Título ", description = "Cuándo"))
        assertTrue(draft.hasChanges)
        assertFalse("no body yet", draft.canSave)
        draft = draft.edit(draft.fields.copy(body = "Texto", tags = " x, ,y "))
        assertTrue(draft.canSave)
        assertEquals(
            KnowledgeSaveParams(
                scope = KnowledgeScope.Project, projectId = TestFixtures.P1, kind = KnowledgeKind.Note,
                title = "Título", description = "Cuándo", tags = listOf("x", "y"), body = "Texto",
            ),
            draft.saveParams(project, ids).copy(id = null),
        )
        val id = draft.saveParams(project, ids).id
        assertNotNull(id)
        assertEquals("saved again after an answer that did not arrive", id, draft.saveParams(project, ids).id)
        assertNotEquals("changed, another one", id, draft.edit(draft.fields.copy(body = "Otro")).saveParams(project, ids).id)
    }

    @Test
    fun `a stored entry saves only with a change, and sends the slug and body only when they changed`() {
        val draft = KnowledgeDraft.of(KnowledgeEntryRead(stored, "Cuerpo", emptyList()))
        assertEquals("a, b", draft.fields.tags)
        assertFalse(draft.canSave)
        val retitled = draft.edit(draft.fields.copy(title = "Probar bien"))
        assertTrue(retitled.canSave)
        val params = retitled.saveParams(KnowledgeScopeRef.GLOBAL, ids)
        assertEquals("k1", params.entryId)
        assertNull(params.slug)
        assertNull(params.body)
        val moved = retitled.edit(retitled.fields.copy(slug = " otro ", body = "Nuevo"))
        assertEquals("otro", moved.saveParams(project, ids).slug)
        assertEquals("Nuevo", moved.saveParams(project, ids).body)
        assertFalse("a blank title cannot be saved", draft.edit(draft.fields.copy(title = " ")).canSave)
    }

    @Test
    fun `save errors are told apart`() {
        assertNull(knowledgeSaveError(ActionResult.Done(Unit)))
        assertEquals(SaveError.Refused, knowledgeSaveError(refused(RpcErrorCode.Conflict)))
        assertEquals(SaveError.Gone, knowledgeSaveError(refused(RpcErrorCode.NotFound)))
        assertEquals(SaveError.Other(ActionProblem.NotConnected), knowledgeSaveError(ActionResult.NotConnected))
    }

    // --- The editor -------------------------------------------------------------------------------------

    @Test
    fun `a new entry is created in its scope and the editor closes`() {
        val vm = KnowledgeEditorViewModel(client(), calls, "e1", KnowledgeScopeRef.GLOBAL, null, KnowledgeKind.Note)
        val draft = vm.page.value.draft.loaded!!
        assertEquals(KnowledgeKind.Note, draft.fields.kind)
        vm.save()
        assertTrue("nothing sent without the fields", calls.calls.isEmpty())
        vm.edit(draft.fields.copy(title = "T", description = "D", body = "B"))
        calls.answer(RpcMethods.KnowledgeSave, KnowledgeSaveResult(stored))
        vm.save()
        val sent = calls.calls.single().second as KnowledgeSaveParams
        assertEquals(KnowledgeScope.Global, sent.scope)
        assertNull(sent.entryId)
        assertTrue(vm.page.value.saved)
    }

    @Test
    fun `a stored entry is read once the engine can answer, and a failed save keeps the text and says why`() {
        val state = client(EngineStatus.Reconnecting)
        val vm = editing(state)
        assertEquals(Loadable.Loading, vm.page.value.draft)
        state.value = client().value
        val draft = vm.page.value.draft.loaded!!
        assertEquals("Probar", draft.fields.title)

        vm.edit(draft.fields.copy(slug = "taken", body = "Escrito"))
        assertTrue(vm.page.value.hasChanges)
        calls.answers[RpcMethods.KnowledgeSave.name] = { refused(RpcErrorCode.Conflict) }
        vm.save()
        assertEquals(SaveError.Refused, vm.page.value.error)
        assertFalse(vm.page.value.saved)
        assertEquals("Escrito", vm.page.value.draft.loaded!!.fields.body)

        calls.answers[RpcMethods.KnowledgeSave.name] = { refused(RpcErrorCode.NotFound) }
        vm.save()
        assertEquals(SaveError.Gone, vm.page.value.error)
        assertEquals("Escrito", vm.page.value.draft.loaded!!.fields.body)
    }

    @Test
    fun `an entry gone before it is read shows as gone`() {
        calls.answers[RpcMethods.KnowledgeGet.name] = { refused(RpcErrorCode.NotFound, "knowledge.get") }
        val vm = KnowledgeEditorViewModel(client(), calls, "e1", project, "k1")
        assertEquals(Loadable.Loaded(null), vm.page.value.draft)
    }

    // --- The reader's kind and delete -------------------------------------------------------------------

    @Test
    fun `the reader converts the entry and deletes it, closing once deleted`() {
        calls.answer(RpcMethods.KnowledgeGet, KnowledgeGetResult(stored, "Cuerpo", emptyList()))
        calls.answer(RpcMethods.KnowledgeSetKind, KnowledgeSetKindResult(stored.copy(kind = KnowledgeKind.Note)))
        val reader = KnowledgeEntryViewModel(client(), calls, "e1", project, "k1")
        reader.setKind(KnowledgeKind.Note)
        assertEquals(
            KnowledgeSetKindParams(scope = KnowledgeScope.Project, projectId = TestFixtures.P1, entryId = "k1", kind = KnowledgeKind.Note),
            calls.calls.last().second,
        )
        assertFalse(reader.page.value.working)

        reader.delete()
        assertFalse("a refused delete stays", reader.page.value.deleted)
        calls.answer(RpcMethods.KnowledgeDelete, KnowledgeDeleteResult())
        reader.delete()
        assertEquals(KnowledgeDeleteParams(scope = KnowledgeScope.Project, projectId = TestFixtures.P1, entryId = "k1"), calls.calls.last().second)
        assertTrue(reader.page.value.deleted)
    }
}
