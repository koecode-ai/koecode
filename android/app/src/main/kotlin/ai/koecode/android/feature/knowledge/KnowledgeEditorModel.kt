// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.knowledge

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.problem
import ai.koecode.android.common.refusal
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.SaveError
import ai.koecode.koewire.KnowledgeEntry
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.koewire.KnowledgeSaveParams
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.state.ActionResult
import ai.koecode.state.CreationId
import ai.koecode.state.knowledge.KnowledgeScopeRef

/** What the editor of an entry holds (the iPhone's `KnowledgeEntryFields`). */
data class KnowledgeFields(
    val kind: KnowledgeKind,
    val title: String = "",
    val description: String = "",
    /** Comma separated, as typed. */
    val tags: String = "",
    /** Blank: the engine makes it from the title. */
    val slug: String = "",
    val body: String = "",
) {
    val tagList: List<String> get() = tags.split(',').map(String::trim).filter(String::isNotEmpty)

    companion object {
        fun of(entry: KnowledgeEntry, body: String) =
            KnowledgeFields(entry.kind, entry.title, entry.description, entry.tags.joinToString(", "), entry.slug, body)
    }
}

/**
 * The open editor of one entry (the iPhone's `KnowledgeEntryDraft`): [entryId] null while creating; [original]
 * is what was stored when editing began, so [hasChanges] tells what «Descartar cambios» would lose.
 */
data class KnowledgeDraft(val entryId: String?, val fields: KnowledgeFields, val original: KnowledgeFields) {
    val isNew: Boolean get() = entryId == null

    val hasChanges: Boolean get() = fields != original

    /** A title and a description always; a new entry needs a body too, a stored one a change. */
    val canSave: Boolean
        get() {
            if (fields.title.isBlank() || fields.description.isBlank()) return false
            return if (isNew) fields.body.isNotBlank() else hasChanges
        }

    fun edit(fields: KnowledgeFields) = copy(fields = fields)

    /**
     * `knowledge.save` in [scope]: everything for a new entry; for a stored one only the slug when it changed
     * and the body when it changed (absent fields keep their value). A new entry goes with its id of [ids], the editor's.
     */
    fun saveParams(scope: KnowledgeScopeRef, ids: CreationId): KnowledgeSaveParams {
        val slug = fields.slug.trim()
        return KnowledgeSaveParams(
            id = if (isNew) ids.of(fields) else null,
            scope = scope.scope,
            projectId = scope.projectId,
            entryId = entryId,
            kind = fields.kind,
            slug = slug.takeUnless { it.isEmpty() || it == original.slug },
            title = fields.title.trim(),
            description = fields.description.trim(),
            tags = fields.tagList,
            body = fields.body.takeIf { isNew || it != original.body },
        )
    }

    companion object {
        fun newOf(kind: KnowledgeKind) = KnowledgeFields(kind).let { KnowledgeDraft(null, it, it) }

        fun of(read: KnowledgeEntryRead) = KnowledgeFields.of(read.entry, read.body).let { KnowledgeDraft(read.entry.id, it, it) }
    }
}

/** Why an entry was not saved: [SaveError.Refused] is `conflict`, another entry of the scope has that slug. */
fun knowledgeSaveError(result: ActionResult<*>): SaveError? = SaveError.of(result, refusedBy = RpcErrorCode.Conflict)

/**
 * The editor: the [draft] (Loaded null: the entry no longer exists), whether it is [saving], the last
 * [error] (the text stays in the editor), and [saved]: the screen closes.
 */
data class KnowledgeEditorPage(
    val scope: KnowledgeScopeRef,
    val draft: Loadable<KnowledgeDraft?> = Loadable.Loading,
    val saving: Boolean = false,
    val error: SaveError? = null,
    val saved: Boolean = false,
) {
    val hasChanges: Boolean get() = draft.loaded?.hasChanges == true

    val canSave: Boolean get() = !saving && draft.loaded?.canSave == true
}
