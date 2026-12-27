// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.knowledge

import ai.koecode.koewire.KnowledgeEntry
import ai.koecode.koewire.KnowledgeListParams
import ai.koecode.koewire.KnowledgeListResult
import ai.koecode.koewire.KnowledgeScope
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.EngineState
import ai.koecode.state.HeldList
import ai.koecode.state.SeqList
import java.text.Collator

/** Whose entries: the global ones (no project) or a project's; [of] names it from an event. */
data class KnowledgeScopeRef(val scope: KnowledgeScope, val projectId: String?) :
    HeldList<KnowledgeListParams, KnowledgeListResult> {

    override val method get() = RpcMethods.KnowledgeList
    override val params get() = KnowledgeListParams(scope = scope, projectId = projectId)

    override fun applyTo(state: EngineState, result: KnowledgeListResult, asOfSeq: Long) = state.withKnowledgeList(this, result, asOfSeq)

    companion object {
        val GLOBAL = KnowledgeScopeRef(KnowledgeScope.Global, null)

        fun project(projectId: String) = KnowledgeScopeRef(KnowledgeScope.Project, projectId)

        /** The scope an event or a hit names (a global one with no project, whatever it says). */
        fun of(scope: KnowledgeScope, projectId: String?): KnowledgeScopeRef =
            if (scope == KnowledgeScope.Project && projectId != null) project(projectId) else KnowledgeScopeRef(scope, null)
    }
}

/**
 * A scope's knowledge entries as this device holds them: sorted by title,
 * case ignored, and the `seq` the list is current at. Immutable; events change it through the reducers.
 */
data class KnowledgeList(
    /** Sorted by title, case ignored (the iPhone's `localizedCaseInsensitiveCompare`). */
    val entries: List<KnowledgeEntry>,
    /** The `seq` of the last `knowledge.list`: events at or below it are already in it. */
    override val seq: Long,
) : SeqList {
    /** `knowledge.upsert`: the whole entry, replaced or added, in its place by title. */
    fun upsert(entry: KnowledgeEntry): KnowledgeList = copy(entries = sorted(entries.filterNot { it.id == entry.id } + entry))

    /** `knowledge.removed`. */
    fun remove(entryId: String): KnowledgeList = copy(entries = entries.filterNot { it.id == entryId })

    companion object {
        fun of(result: KnowledgeListResult, asOfSeq: Long): KnowledgeList = KnowledgeList(sorted(result.entries), asOfSeq)

        private fun sorted(entries: List<KnowledgeEntry>): List<KnowledgeEntry> {
            val collator = Collator.getInstance().apply { strength = Collator.SECONDARY }
            return entries.sortedWith { a, b -> collator.compare(a.title, b.title) }
        }
    }
}
