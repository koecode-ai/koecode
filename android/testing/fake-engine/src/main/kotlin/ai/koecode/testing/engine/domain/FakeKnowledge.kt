// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.KnowledgeAuthor
import ai.koecode.koewire.KnowledgeDeleteResult
import ai.koecode.koewire.KnowledgeEntry
import ai.koecode.koewire.KnowledgeGetResult
import ai.koecode.koewire.KnowledgeHit
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.koewire.KnowledgeListResult
import ai.koecode.koewire.KnowledgeMarkReviewedResult
import ai.koecode.koewire.KnowledgeRemoved
import ai.koecode.koewire.KnowledgeScope
import ai.koecode.koewire.KnowledgeSaveResult
import ai.koecode.koewire.KnowledgeSearchResult
import ai.koecode.koewire.KnowledgeSetKindResult
import ai.koecode.koewire.KnowledgeUpsert
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.testing.engine.FakeEngine
import ai.koecode.testing.engine.FakeRpcError
import ai.koecode.testing.fixtures.KoeWireFixtures
import java.text.Collator
import java.text.Normalizer
import java.util.Locale
import java.util.UUID as JavaUuid

/**
 * The knowledge base of a [FakeEngine], kept in memory, with the semantics the
 * schema gives `knowledge.list` / `get` / `search` / `mark_reviewed` / `delete`
 * (protocol/schema/koewire/rpc/knowledge.*.json) and the engine's rules (daemon `internal/domain/knowledge`):
 *
 * - a scope is `global`, or `project` with the id of a project the engine knows ([projects]):
 *   a malformed id or an unknown scope is `invalid_params`, an unknown project `not_found`;
 * - a list is sorted by title (case ignored, accents not) and carries the `seq` it is current at;
 * - a search keeps the entries holding every word of the query (case and accents ignored, one-letter
 *   words dropped), scored per word by field (title 6, slug 5, tags 4, description 3, body 1), best first
 *   and the most recently changed first on a tie, at most [SEARCH_LIMIT];
 * - marking an entry reviewed keeps its text and author, sets `updated_at`, and is told as
 *   `knowledge.upsert`; an entry already reviewed comes back as it is, without an event.
 *
 * - saving (`knowledge.save`) creates an entry (kind, title, description and body needed) or changes one,
 *   absent fields keeping their value; the slug is the one given, or the title's (`-2`, `-3`… when taken);
 *   a slug another entry of the scope has is `conflict`; what is saved is the user's and reviewed;
 * - converting (`knowledge.set_kind`) keeps the author and the review mark.
 *
 * [seed] stands in for what agents write.
 */
class FakeKnowledge(
    private val engine: FakeEngine,
    /** The projects the engine knows. */
    val projects: FakeProjects = FakeProjects(),
    /** Milliseconds since 1970, for `updated_at`. */
    private val wallClock: () -> Long = System::currentTimeMillis,
) {
    /** A scope: global, or a project. */
    data class Scope(val kind: KnowledgeScope, val projectId: String? = null) {
        companion object {
            val GLOBAL = Scope(KnowledgeScope.Global)

            fun project(id: String) = Scope(KnowledgeScope.Project, id)
        }
    }

    /** An entry with what only `knowledge.get` returns: its body and its attached files. */
    data class Document(val entry: KnowledgeEntry, val body: String, val files: List<String> = emptyList())

    // Changes and their events under one lock: a list's `seq` covers exactly the changes in it.
    private val lock = Any()
    private val scopes = LinkedHashMap<Scope, MutableList<Document>>()

    init {
        engine.handle(RpcMethods.KnowledgeList) { p ->
            synchronized(lock) {
                val documents = documents(valid(p.scope, p.projectId))
                KnowledgeListResult(entries = documents.map { it.entry }.sortedWith(BY_TITLE))
            }
        }
        engine.handle(RpcMethods.KnowledgeGet) { p ->
            synchronized(lock) {
                val document = find(valid(p.scope, p.projectId), p.entryId)
                KnowledgeGetResult(entry = document.entry, body = document.body, files = document.files)
            }
        }
        engine.handle(RpcMethods.KnowledgeSearch) { p ->
            synchronized(lock) {
                val asked = p.scope?.let { listOf(valid(it, p.projectId)) } ?: when {
                    p.projectId.isNullOrBlank() -> listOf(Scope.GLOBAL)
                    else -> listOf(Scope.GLOBAL, valid(KnowledgeScope.Project, p.projectId))
                }
                KnowledgeSearchResult(hits = search(tokens(p.query), asked))
            }
        }
        engine.handle(RpcMethods.KnowledgeMarkReviewed) { p ->
            synchronized(lock) {
                val scope = valid(p.scope, p.projectId)
                val document = find(scope, p.entryId)
                if (document.entry.reviewed) return@synchronized KnowledgeMarkReviewedResult(entry = document.entry)
                val entry = document.entry.copy(reviewed = true, updatedAt = wallClock())
                store(scope, document.copy(entry = entry))
                KnowledgeMarkReviewedResult(entry = entry)
            }
        }
        engine.handle(RpcMethods.KnowledgeSave) { p ->
            synchronized(lock) {
                val scope = valid(p.scope, p.projectId)
                val old = p.entryId?.let { find(scope, it) }
                if (old == null && (p.kind == null || p.title.isNullOrBlank() || p.description == null || p.body == null)) {
                    throw FakeRpcError(RpcErrorCode.InvalidParams, "a new entry needs kind, title, description and body")
                }
                val others = documents(scope).filter { it.entry.id != old?.entry?.id }.map { it.entry.slug }.toSet()
                val asked = p.slug?.let(::slugOf)?.also { if (it.isEmpty()) throw FakeRpcError(RpcErrorCode.InvalidParams, "slug \"${p.slug}\"") }
                if (asked != null && asked in others) throw FakeRpcError(RpcErrorCode.Conflict, "slug \"$asked\" is taken")
                val slug = asked ?: old?.entry?.slug ?: freeSlug(slugOf(p.title.orEmpty()), others)
                val now = wallClock()
                val entry = (old?.entry ?: KoeWireFixtures.knowledgeEntry(JavaUuid.randomUUID().toString(), p.title.orEmpty(), createdAt = now)).copy(
                    kind = p.kind ?: old!!.entry.kind,
                    slug = slug,
                    title = p.title ?: old!!.entry.title,
                    description = p.description ?: old!!.entry.description,
                    tags = p.tags ?: old?.entry?.tags.orEmpty(),
                    updatedAt = now,
                    author = KnowledgeAuthor.User,
                    authorSession = null,
                    reviewed = true,
                )
                store(scope, Document(entry, p.body ?: old!!.body, old?.files.orEmpty()))
                KnowledgeSaveResult(entry = entry)
            }
        }
        engine.handle(RpcMethods.KnowledgeSetKind) { p ->
            synchronized(lock) {
                val scope = valid(p.scope, p.projectId)
                val document = find(scope, p.entryId)
                if (document.entry.kind == p.kind) return@synchronized KnowledgeSetKindResult(entry = document.entry)
                val entry = document.entry.copy(kind = p.kind, updatedAt = wallClock())
                store(scope, document.copy(entry = entry))
                KnowledgeSetKindResult(entry = entry)
            }
        }
        engine.handle(RpcMethods.KnowledgeDelete) { p ->
            synchronized(lock) {
                val scope = valid(p.scope, p.projectId)
                val document = find(scope, p.entryId)
                scopes.getValue(scope).remove(document)
                engine.emit(KnowledgeRemoved(scope = scope.kind, projectId = scope.projectId, entryId = document.entry.id))
                KnowledgeDeleteResult()
            }
        }
    }

    /** Replaces every scope's entries with these (no event: the clients load them). */
    fun seed(entries: Map<Scope, List<Document>>) = synchronized(lock) {
        scopes.clear()
        entries.forEach { (scope, documents) -> scopes[scope] = documents.toMutableList() }
    }

    private fun store(scope: Scope, document: Document) {
        val list = scopes.getOrPut(scope) { mutableListOf() }
        val index = list.indexOfFirst { it.entry.id == document.entry.id }
        if (index >= 0) list[index] = document else list += document
        engine.emit(KnowledgeUpsert(scope = scope.kind, projectId = scope.projectId, entry = document.entry))
    }

    private fun documents(scope: Scope): List<Document> = scopes[scope].orEmpty()

    /** [base], or `base-2`, `base-3`… the first one not in [taken]. */
    private fun freeSlug(base: String, taken: Set<String>): String {
        val root = base.ifEmpty { "entry" }
        return generateSequence(1) { it + 1 }.map { if (it == 1) root else "$root-$it" }.first { it !in taken }
    }

    private fun find(scope: Scope, entryId: String): Document {
        val id = entryId.trim().lowercase()
        return documents(scope).firstOrNull { it.entry.id == id } ?: throw FakeRpcError(RpcErrorCode.NotFound, "no entry $entryId")
    }

    /** The scope a call names, as the engine checks it. */
    private fun valid(kind: KnowledgeScope, projectId: String?): Scope = when (kind) {
        KnowledgeScope.Global -> Scope.GLOBAL
        KnowledgeScope.Project -> {
            val id = projectId?.trim()?.lowercase().orEmpty()
            if (!UUID.matches(id)) throw FakeRpcError(RpcErrorCode.InvalidParams, "project id \"$projectId\"")
            Scope.project(projects.known(id))
        }
        is KnowledgeScope.Unknown -> throw FakeRpcError(RpcErrorCode.InvalidParams, "scope \"$kind\"")
    }

    private fun search(tokens: List<String>, asked: List<Scope>): List<KnowledgeHit> {
        if (tokens.isEmpty()) return emptyList()
        val hits = asked.flatMap { scope ->
            documents(scope).mapNotNull { document ->
                val entry = document.entry
                val fields = listOf(
                    fold(entry.title) to 6, entry.slug to 5, fold(entry.tags.joinToString(" ")) to 4,
                    fold(entry.description) to 3, fold(document.body) to 1,
                )
                val perWord = tokens.map { token -> fields.sumOf { (text, weight) -> if (token in text) weight else 0 } }
                if (perWord.any { it == 0 }) return@mapNotNull null
                KnowledgeHit(scope = scope.kind, projectId = scope.projectId, entry = entry, score = perWord.sum().toLong(), snippet = snippet(document.body, tokens))
            }
        }
        return hits.sortedWith(compareByDescending<KnowledgeHit> { it.score }.thenByDescending { it.entry.updatedAt }).take(SEARCH_LIMIT)
    }

    companion object {
        /** The most hits a search gives. */
        const val SEARCH_LIMIT = 10

        private const val SNIPPET_LENGTH = 160
        private val UUID = Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
        private val DIACRITICS = Regex("\\p{Mn}+")

        /** By title, case ignored and accents compared (the app's `localizedCaseInsensitiveCompare`). */
        private val BY_TITLE: Comparator<KnowledgeEntry> = Collator.getInstance(Locale.ROOT)
            .apply { strength = Collator.SECONDARY }
            .let { collator -> Comparator { a, b -> collator.compare(a.title, b.title) } }

        /** A slug as the engine normalises it: lower-case letters, digits and hyphens. */
        fun slugOf(text: String): String = fold(text).replace(Regex("[^a-z0-9]+"), "-").trim('-')

        /** [text] without diacritics, in lower case. */
        fun fold(text: String): String =
            Normalizer.normalize(DIACRITICS.replace(Normalizer.normalize(text, Normalizer.Form.NFD), ""), Normalizer.Form.NFC).lowercase(Locale.ROOT)

        /** The words of a query: folded, split on anything that is not a letter or a digit, without one-letter words. */
        fun tokens(query: String): List<String> =
            fold(query).split(Regex("[^\\p{L}\\p{N}]+")).filter { it.codePointCount(0, it.length) > 1 }

        /** The first non-empty body line that holds a word, trimmed and cut to 160 characters. */
        private fun snippet(body: String, tokens: List<String>): String? {
            val line = body.lineSequence().firstOrNull { line -> line.isNotEmpty() && tokens.any { it in fold(line) } } ?: return null
            val text = line.trim { it == '\t' || Character.getType(it) == Character.SPACE_SEPARATOR.toInt() }
            return if (text.length > SNIPPET_LENGTH) text.take(SNIPPET_LENGTH - 3) + "…" else text
        }

        /** An entry to [seed]: reviewed, by the user, created and changed at [at], unless told otherwise. */
        fun entry(
            id: String,
            title: String,
            kind: KnowledgeKind = KnowledgeKind.Note,
            description: String = "",
            tags: List<String> = emptyList(),
            slug: String = fold(title).replace(Regex("[^a-z0-9]+"), "-").trim('-'),
            at: Long = 0,
            author: KnowledgeAuthor = KnowledgeAuthor.User,
            authorSession: String? = null,
            reviewed: Boolean = true,
        ) = KoeWireFixtures.knowledgeEntry(id, title, kind, description, tags, slug, createdAt = at, author = author, authorSession = authorSession, reviewed = reviewed)
    }
}
