// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.knowledge

import ai.koecode.android.common.refusal
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.common.EngineViewModel
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.usable
import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.KnowledgeEntry
import ai.koecode.koewire.KnowledgeDeleteParams
import ai.koecode.koewire.KnowledgeGetParams
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.koewire.KnowledgeMarkReviewedParams
import ai.koecode.koewire.KnowledgeRemoved
import ai.koecode.koewire.KnowledgeSetKindParams
import ai.koecode.koewire.KnowledgeUpsert
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineAction
import ai.koecode.state.knowledge.KnowledgeScopeRef
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/**
 * One knowledge entry, read (the iPhone's `KnowledgeEntryDetail`; its editor is
 * [KnowledgeEditorViewModel]): `knowledge.get` when the engine can answer (and on [retry]), kept current by the engine's
 * events: a `knowledge.upsert` of the entry shows at once and its body is read again when it changed;
 * `knowledge.removed` leaves it gone. After a reconnection or a gap, when events may have been missed, it is
 * read again quietly. «Marcar como revisada»
 * ([markReviewed]) sends `knowledge.mark_reviewed`, [setKind] `knowledge.set_kind` and [delete]
 * `knowledge.delete`; the change arrives with the event.
 */
class KnowledgeEntryViewModel(
    private val client: StateFlow<ClientState>,
    calls: EngineCalls,
    engineId: String,
    private val scope: KnowledgeScopeRef,
    private val entryId: String,
) : EngineViewModel(calls, engineId) {

    private val _page = MutableStateFlow(KnowledgeEntryPage(scope))
    val page: StateFlow<KnowledgeEntryPage> = _page.asStateFlow()

    private var reading: Job? = null

    init {
        viewModelScope.launch {
            client.usable(engineId, EngineAction.GetKnowledge).collect { usable -> if (usable) readAgain() }
        }
        viewModelScope.launch {
            calls.events(engineId).collect { event ->
                when (val message = (event as? SessionEvent.Event)?.frame?.message) {
                    is KnowledgeUpsert -> if (isThis(KnowledgeScopeRef.of(message.scope, message.projectId), message.entry.id)) changed(message.entry)
                    is KnowledgeRemoved -> if (isThis(KnowledgeScopeRef.of(message.scope, message.projectId), message.entryId)) gone()
                    else -> if (event is SessionEvent.Resynced && event.gap) readAgain()
                }
            }
        }
    }

    /** «Reintentar». */
    fun retry() = read()

    /** «Marcar como revisada»: one at a time; what went wrong shows in the snackbar. */
    fun markReviewed() {
        if (_page.value.marking) return
        _page.update { it.copy(marking = true) }
        send(RpcMethods.KnowledgeMarkReviewed, KnowledgeMarkReviewedParams(scope = scope.scope, projectId = scope.projectId, entryId = entryId)) { result ->
            _page.update { it.copy(marking = false) }
            report(result)
        }
    }

    /** «Convertir en nota / procedimiento»: the change arrives with the event; a refusal shows in the snackbar. */
    fun setKind(kind: KnowledgeKind) {
        if (_page.value.working) return
        _page.update { it.copy(working = true) }
        send(RpcMethods.KnowledgeSetKind, KnowledgeSetKindParams(scope = scope.scope, projectId = scope.projectId, entryId = entryId, kind = kind)) { result ->
            _page.update { it.copy(working = false) }
            report(result)
        }
    }

    /** «Borrar», once confirmed: done, the screen closes; a refusal shows in the snackbar. */
    fun delete() {
        if (_page.value.working) return
        _page.update { it.copy(working = true) }
        send(RpcMethods.KnowledgeDelete, KnowledgeDeleteParams(scope = scope.scope, projectId = scope.projectId, entryId = entryId)) { result ->
            _page.update { it.copy(working = false, deleted = result is ActionResult.Done) }
            report(result)
        }
    }

    /** The engine can answer (again), or events were missed: read what is not shown, quietly what is. */
    private fun readAgain() {
        when (val content = _page.value.content) {
            Loadable.Loading, Loadable.Failed -> read()
            is Loadable.Loaded -> if (content.value != null) read(quietly = true)
        }
    }

    private fun isThis(scope: KnowledgeScopeRef, id: String) = scope == this.scope && id == entryId

    /** The entry as the engine tells it now: shown at once; its body read again when it changed. */
    private fun changed(entry: KnowledgeEntry) {
        val loaded = _page.value.content.loaded ?: return
        _page.update { it.copy(content = Loadable.Loaded(loaded.copy(entry = entry))) }
        if (entry.updatedAt != loaded.entry.updatedAt) read(quietly = true)
    }

    private fun gone() {
        reading?.cancel()
        _page.update { it.copy(content = Loadable.Loaded(null)) }
    }

    /** `knowledge.get`; [quietly] keeps what is shown while it comes, and when it fails. */
    private fun read(quietly: Boolean = false) {
        reading?.cancel()
        if (!quietly) _page.update { it.copy(content = Loadable.Loading) }
        reading = viewModelScope.launch {
            val result = request(RpcMethods.KnowledgeGet, KnowledgeGetParams(scope = scope.scope, projectId = scope.projectId, entryId = entryId))
            val content = when {
                result is ActionResult.Done -> Loadable.Loaded(KnowledgeEntryRead(result.value.entry, result.value.body, result.value.files))
                result.isNotFound() -> Loadable.Loaded(null)
                quietly -> return@launch
                else -> Loadable.Failed
            }
            _page.update { it.copy(content = content) }
        }
    }

    private fun ActionResult<*>.isNotFound() =
        refusal?.code == RpcErrorCode.NotFound
}
