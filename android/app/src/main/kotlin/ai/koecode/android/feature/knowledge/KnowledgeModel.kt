// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.knowledge

import ai.koecode.android.feature.common.Loadable
import ai.koecode.koewire.KnowledgeAuthor
import ai.koecode.koewire.KnowledgeEntry
import ai.koecode.koewire.KnowledgeHit
import ai.koecode.state.knowledge.KnowledgeScopeRef

/** The list's selector: the session's project, or the global entries. */
enum class KnowledgeTab {
    Project,
    Global,
    ;

    companion object {
        /** «Proyecto» only when the session has a project, first; «Global» always. */
        fun available(projectId: String?): List<KnowledgeTab> = if (projectId != null) entries else listOf(Global)
    }
}

/** An entry with the scope it lives in (what opening it names). */
data class KnowledgeItem(val scope: KnowledgeScopeRef, val entry: KnowledgeEntry) {
    companion object {
        fun of(hit: KnowledgeHit) = KnowledgeItem(KnowledgeScopeRef.of(hit.scope, hit.projectId), hit.entry)
    }
}

/** The knowledge screen: the selector, the selected scope's list, and the search when there is a query. */
data class KnowledgePage(
    val tabs: List<KnowledgeTab>,
    val tab: KnowledgeTab,
    /** The selected tab's scope: where «Nueva entrada» creates. */
    val scope: KnowledgeScopeRef,
    /** The selected scope's entries, sorted by title; empty: `knowledge_list_none`. */
    val list: Loadable<List<KnowledgeItem>> = Loadable.Loading,
    val query: String = "",
    /** The hits of the query, best first; null without a query: the list shows. */
    val search: Loadable<List<KnowledgeItem>>? = null,
)

/** Who changed an entry last, as the iPhone names them (`KnowledgeAuthor.shortName`). */
sealed interface KnowledgeWriter {
    data object User : KnowledgeWriter

    /** Koe. */
    data object Orchestrator : KnowledgeWriter

    data class Session(val name: String) : KnowledgeWriter

    /** An author this version does not know, or a session without its name. */
    data object Unknown : KnowledgeWriter

    companion object {
        fun of(entry: KnowledgeEntry): KnowledgeWriter = when (entry.author) {
            KnowledgeAuthor.User -> User
            KnowledgeAuthor.Orchestrator -> Orchestrator
            KnowledgeAuthor.Session -> entry.authorSession?.takeIf(String::isNotBlank)?.let(::Session) ?: Unknown
            is KnowledgeAuthor.Unknown -> Unknown
        }
    }
}

/** The skill a procedure is served as (`/global:<slug>`, `/project:<slug>`): the iPhone's `skillName`. */
fun skillName(scope: KnowledgeScopeRef, slug: String): String = "/${scope.scope.rawValue}:$slug"

/** When an entry changed, never after [now]: the engine's clock may be ahead of this device's. */
fun changedAt(entry: KnowledgeEntry, now: Long): Long = minOf(entry.updatedAt, now)

/** An entry being read: its body and attached files (`knowledge.get`). */
data class KnowledgeEntryRead(val entry: KnowledgeEntry, val body: String, val files: List<String>)

/** The reader: the entry's scope, what it shows, and whether «Marcar como revisada» is in flight. */
data class KnowledgeEntryPage(
    val scope: KnowledgeScopeRef,
    /** Loaded null: it no longer exists (`not_found`, or `knowledge.removed`). */
    val content: Loadable<KnowledgeEntryRead?> = Loadable.Loading,
    val marking: Boolean = false,
    /** «Cambiar a nota / procedimiento» or «Borrar» in flight. */
    val working: Boolean = false,
    /** Deleted from here: the screen closes. */
    val deleted: Boolean = false,
)
