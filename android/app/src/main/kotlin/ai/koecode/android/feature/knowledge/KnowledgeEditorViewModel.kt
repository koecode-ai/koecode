// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.knowledge

import ai.koecode.android.common.refusal
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.common.EngineViewModel
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.usable
import ai.koecode.koewire.KnowledgeGetParams
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.CreationId
import ai.koecode.state.EngineAction
import ai.koecode.state.knowledge.KnowledgeScopeRef
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/**
 * The editor of one knowledge entry (the iPhone's editor in `KnowledgeBrowserView`): a new [kind] entry in [scope]
 * when [entryId] is null, or the stored one, read once with `knowledge.get` when the engine can answer
 * (and on [retry]). What is typed lives here, so it survives a rotation. [save] sends `knowledge.save`;
 * a failed save keeps the text and says why ([KnowledgeEditorPage.error]); a done one sets
 * [KnowledgeEditorPage.saved] and the screen closes (the change comes back with `knowledge.upsert`).
 */
class KnowledgeEditorViewModel(
    private val client: StateFlow<ClientState>,
    calls: EngineCalls,
    engineId: String,
    private val scope: KnowledgeScopeRef,
    private val entryId: String?,
    kind: KnowledgeKind = KnowledgeKind.Procedure,
) : EngineViewModel(calls, engineId) {

    private val _page = MutableStateFlow(
        KnowledgeEditorPage(scope, draft = if (entryId == null) Loadable.Loaded(KnowledgeDraft.newOf(kind)) else Loadable.Loading),
    )
    val page: StateFlow<KnowledgeEditorPage> = _page.asStateFlow()

    init {
        if (entryId != null) {
            viewModelScope.launch {
                client.usable(engineId, EngineAction.GetKnowledge).first { it }
                read(entryId)
            }
        }
    }

    /** «Reintentar» when the entry did not load. */
    fun retry() {
        if (entryId != null && _page.value.draft == Loadable.Failed) read(entryId)
    }

    /** The fields as typed now. */
    fun edit(fields: KnowledgeFields) {
        _page.update { page ->
            val draft = page.draft.loaded ?: return@update page
            page.copy(draft = Loadable.Loaded(draft.edit(fields)))
        }
    }

    private val newEntries = CreationId()

    /** «Guardar»: one at a time, only what can be saved. */
    fun save() {
        val page = _page.value
        val draft = page.draft.loaded ?: return
        if (!page.canSave) return
        _page.update { it.copy(saving = true, error = null) }
        viewModelScope.launch {
            val result = request(RpcMethods.KnowledgeSave, draft.saveParams(scope, newEntries))
            _page.update { it.copy(saving = false, error = knowledgeSaveError(result), saved = result is ActionResult.Done) }
        }
    }

    private fun read(id: String) {
        _page.update { it.copy(draft = Loadable.Loading) }
        viewModelScope.launch {
            val result = request(RpcMethods.KnowledgeGet, KnowledgeGetParams(scope = scope.scope, projectId = scope.projectId, entryId = id))
            val draft = when {
                result is ActionResult.Done -> Loadable.Loaded(KnowledgeDraft.of(KnowledgeEntryRead(result.value.entry, result.value.body, result.value.files)))
                result.refusal?.code == RpcErrorCode.NotFound -> Loadable.Loaded(null)
                else -> Loadable.Failed
            }
            _page.update { it.copy(draft = draft) }
        }
    }
}
