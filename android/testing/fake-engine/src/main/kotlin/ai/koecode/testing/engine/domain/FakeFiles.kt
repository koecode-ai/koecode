// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.Capability
import ai.koecode.koewire.FileEntry
import ai.koecode.koewire.FileRangeKind
import ai.koecode.koewire.FileReadKind
import ai.koecode.koewire.FilesChanged
import ai.koecode.koewire.FilesListResult
import ai.koecode.koewire.FilesReadRangeResult
import ai.koecode.koewire.FilesReadResult
import ai.koecode.koewire.FilesUnwatchResult
import ai.koecode.koewire.FilesWatchResult
import ai.koecode.koewire.FilesWriteResult
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Text
import ai.koecode.testing.engine.FakeEngine
import ai.koecode.testing.engine.FakeRpcError
import java.nio.ByteBuffer
import java.nio.charset.CharacterCodingException
import java.nio.charset.CodingErrorAction
import java.security.MessageDigest

/**
 * The folders of a [FakeEngine], in memory: `files.list`, `files.read`, `files.read_range` and `files.write` as
 * protocol/schema/koewire/rpc/files.*.json describes them and the engine does (daemon `internal/domain/files`): the
 * scope's folder and, outside it, only the files the session's agent opened, folders first and then files, each in natural order ignoring
 * case, no hidden entries nor the skipped folders, a folder that is not there lists nothing, and the
 * viewer's kinds with their limits.
 *
 * It announces `files_watch`: a text has its `version`, `files.write` compares `if_version`, and what changes a file of
 * its own ([seed], [change] or a write) is told with `files.changed` to who watches it.
 *
 * Its files are its own ([seed]) plus the working tree of every [git] repository, read live: what git
 * changes, the explorer shows.
 */
class FakeFiles(
    private val engine: FakeEngine,
    private val git: FakeGit? = null,
    /** The folders of the sessions and projects it serves (the repository's, with [git]). */
    val projects: FakeProjects = git?.projects ?: FakeProjects(),
) {

    private val lock = Any()
    private val own = LinkedHashMap<String, ByteArray>()
    private val modified = HashMap<String, Long>()
    private var slow: Set<String> = emptySet()
    private var opened: Set<String> = emptySet()

    /**
     * Its own files (absolute path → bytes), replacing the ones it had, modified now. Each range of a [slowly] one
     * takes [SLOW_RANGE_MS], so a client's download of it can be seen under way. The [outside] ones are in no
     * session's folder: the agent opened them for the user.
     */
    fun seed(
        files: Map<String, ByteArray>,
        slowly: Set<String> = emptySet(),
        outside: Map<String, ByteArray> = emptyMap(),
    ) = synchronized(lock) {
        own.clear()
        own.putAll(files + outside)
        opened = outside.keys
        modified.clear()
        val now = System.currentTimeMillis()
        own.keys.forEach { modified[it] = now }
        slow = slowly
    }

    /** Another program writes [text] at [path]; null: it deletes it. */
    fun change(path: String, text: String?) {
        synchronized(lock) {
            if (text == null) own.remove(path) else own[path] = text.toByteArray()
            modified[path] = maxOf(System.currentTimeMillis(), (modified[path] ?: 0) + 1)
        }
        tell(path)
    }

    /** A watch of one file: the scope and path of its call. */
    private data class Watch(val sessionId: String?, val projectId: String?, val path: String)

    private val watches = HashMap<Watch, Int>()

    /** Every connection hears it: the clients take what they watch. */
    private fun tell(path: String) {
        for (watch in synchronized(lock) { watches.keys.filter { it.path == path } }) {
            engine.stream(FilesChanged(sessionId = watch.sessionId, projectId = watch.projectId, path = path))
        }
    }

    /** When [path] was last changed (unix ms): its seed or its last write; the repository's files, when this started. */
    private fun modifiedAt(path: String): Long = synchronized(lock) { modified[path] } ?: started

    private val started = System.currentTimeMillis()

    init {
        engine.capabilities += Capability.FilesWatch
        engine.handle(RpcMethods.FilesWatch) { p ->
            val path = reach(p.sessionId, p.projectId, p.path)
            if (tree().keys.any { it.startsWith("$path/") }) throw FakeRpcError(RpcErrorCode.NotFound, "$path is a folder")
            synchronized(lock) { watches.merge(Watch(p.sessionId, p.projectId, p.path), 1, Int::plus) }
            FilesWatchResult()
        }
        engine.handle(RpcMethods.FilesUnwatch) { p ->
            synchronized(lock) { watches.computeIfPresent(Watch(p.sessionId, p.projectId, p.path)) { _, n -> (n - 1).takeIf { it > 0 } } }
            FilesUnwatchResult()
        }
        engine.handle(RpcMethods.FilesList) { p ->
            val folder = inside(projects.folder(p.sessionId, p.projectId), p.path)
            FilesListResult(children(tree(), folder))
        }
        engine.handle(RpcMethods.FilesRead) { p ->
            val path = reach(p.sessionId, p.projectId, p.path)
            read(tree(), path)
        }
        engine.handle(RpcMethods.FilesWrite) { p ->
            val root = projects.folder(p.sessionId, p.projectId)
            val path = reach(p.sessionId, p.projectId, p.path)
            val tree = tree()
            val parent = path.substringBeforeLast('/').ifEmpty { "/" }
            if (tree.keys.any { it.startsWith("$path/") }) throw FakeRpcError(RpcErrorCode.InvalidParams, "$path is a folder")
            if (parent != root && tree.keys.none { it.startsWith("$parent/") }) throw FakeRpcError(RpcErrorCode.NotFound, "no folder $parent")
            val now = tree[path]
            if (now == null && path in synchronized(lock) { opened }) throw FakeRpcError(RpcErrorCode.NotFound, "$path is gone")
            val content = p.content.toByteArray()
            if (p.ifVersion != null && !now.contentEquals(content) && now?.let(::versionOf) != p.ifVersion) {
                throw FakeRpcError(RpcErrorCode.Conflict, "$path changed", Text(code = "file_changed", text = "The file changed."))
            }
            if (git?.writeWorking(path, p.content) != true) synchronized(lock) { own[path] = content }
            synchronized(lock) { modified[path] = maxOf(System.currentTimeMillis(), (modified[path] ?: 0) + 1) }
            tell(path)
            FilesWriteResult(version = versionOf(content))
        }
        engine.handle(RpcMethods.FilesReadRange) { p ->
            val path = reach(p.sessionId, p.projectId, p.path)
            if (p.offset < 0 || p.length <= 0) throw FakeRpcError(RpcErrorCode.InvalidParams, "offset ${p.offset}, length ${p.length}")
            val tree = tree()
            val data = tree[path]
            when {
                data != null -> {
                    if (path in synchronized(lock) { slow }) Thread.sleep(SLOW_RANGE_MS)
                    val from = minOf(p.offset, data.size.toLong()).toInt()
                    val to = minOf(data.size.toLong(), from + minOf(p.length, RANGE_LIMIT.toLong())).toInt()
                    FilesReadRangeResult(
                        kind = FileRangeKind.File,
                        data = data.copyOfRange(from, to),
                        size = data.size.toLong(),
                        modifiedAt = modifiedAt(path),
                        eof = to == data.size,
                    )
                }
                tree.keys.any { it.startsWith("$path/") } || path == projects.folder(p.sessionId, p.projectId) ->
                    FilesReadRangeResult(kind = FileRangeKind.NotRegular)
                else -> FilesReadRangeResult(kind = FileRangeKind.Unreadable)
            }
        }
    }

    /** The file of a call: inside its scope's folder, or one the session's agent opened. */
    private fun reach(sessionId: String?, projectId: String?, path: String): String {
        val folder = projects.folder(sessionId, projectId)
        return if (sessionId != null && path in synchronized(lock) { opened }) path else inside(folder, path)
    }

    /** Every file there is, by absolute path. */
    private fun tree(): Map<String, ByteArray> {
        val working = git?.workingFiles().orEmpty().mapValues { it.value.toByteArray() }
        return synchronized(lock) { own + working }
    }

    companion object {
        /** Text over this is `too_large` (files.read.json). */
        const val TEXT_LIMIT = 5_000_000

        /** An image over this is `too_large`. */
        const val IMAGE_LIMIT = 10_000_000

        /** The most bytes one `files.read_range` returns (files.read_range.json). */
        const val RANGE_LIMIT = 524_288

        /** How long each range of a slow file takes. */
        const val SLOW_RANGE_MS = 700L

        /** The extensions read as an image, compared without case (the engine's list). */
        val IMAGE_EXTENSIONS = setOf("png", "jpg", "jpeg", "gif", "bmp", "tiff", "tif", "heic", "heif", "webp", "ico", "svg")

        /** Folders never listed, besides the hidden ones (the engine's `SkippedDirectory`, without the hidden names). */
        val SKIPPED_FOLDERS = setOf(
            "node_modules", "bower_components", "build", "DerivedData", "Pods", "Carthage", "dist", "out", "target", "venv", "__pycache__",
        )

        /** [path], when it is absolute and inside [root] (the root itself included); otherwise `invalid_params`. */
        private fun inside(root: String, path: String): String {
            val clean = path.trimEnd('/').ifEmpty { "/" }
            val parts = clean.split('/')
            if (!clean.startsWith("/") || ".." in parts || "." in parts || (clean != root && !clean.startsWith("$root/"))) {
                throw FakeRpcError(RpcErrorCode.InvalidParams, "$path is outside $root")
            }
            return clean
        }

        /** The visible children of [folder] in [tree], in the listing's order; none when it is not a folder. */
        private fun children(tree: Map<String, ByteArray>, folder: String): List<FileEntry> {
            val prefix = "$folder/"
            val found = LinkedHashMap<String, Boolean>()
            for (path in tree.keys) {
                if (!path.startsWith(prefix)) continue
                val rest = path.removePrefix(prefix)
                val name = rest.substringBefore('/')
                val isDir = '/' in rest
                found[name] = (found[name] ?: false) || isDir
            }
            return found.filter { (name, isDir) -> !name.startsWith(".") && !(isDir && name in SKIPPED_FOLDERS) }
                .map { (name, isDir) -> FileEntry(name = name, isDir = isDir) }
                .sortedWith(compareBy<FileEntry> { !it.isDir }.thenComparator { a, b -> compareNatural(a.name, b.name) })
        }

        private fun read(tree: Map<String, ByteArray>, path: String): FilesReadResult {
            val data = tree[path]
            if (data == null) {
                return if (tree.keys.any { it.startsWith("$path/") }) FilesReadResult(kind = FileReadKind.Directory) else FilesReadResult(kind = FileReadKind.Unreadable)
            }
            val bytes = data.size.toLong()
            val image = path.substringAfterLast('/').substringAfterLast('.', "").lowercase() in IMAGE_EXTENSIONS
            return when {
                image && data.size > IMAGE_LIMIT -> FilesReadResult(kind = FileReadKind.TooLarge, bytes = bytes)
                image -> FilesReadResult(kind = FileReadKind.Image, data = data, bytes = bytes)
                data.size > TEXT_LIMIT -> FilesReadResult(kind = FileReadKind.TooLarge, bytes = bytes)
                else -> utf8(data)?.let { FilesReadResult(kind = FileReadKind.Text, content = it, version = versionOf(data)) }
                    ?: FilesReadResult(kind = FileReadKind.Binary, bytes = bytes)
            }
        }

        /** What tells the content [data] from any other. */
        private fun versionOf(data: ByteArray): String = MessageDigest.getInstance("SHA-256").digest(data).joinToString("") { "%02x".format(it) }

        /** [data] as UTF-8 text; null when it is not. */
        private fun utf8(data: ByteArray): String? = try {
            Charsets.UTF_8.newDecoder()
                .onMalformedInput(CodingErrorAction.REPORT)
                .onUnmappableCharacter(CodingErrorAction.REPORT)
                .decode(ByteBuffer.wrap(data))
                .toString()
        } catch (_: CharacterCodingException) {
            null
        }

        /**
         * Names as a person reads them (the engine's `CompareNatural`): runs of digits by their value, the
         * rest letter by letter without case, and the exact names as the last tie-break.
         */
        fun compareNatural(a: String, b: String): Int {
            var i = 0
            var j = 0
            while (i < a.length && j < b.length) {
                if (a[i].isDigit() && b[j].isDigit()) {
                    val endA = (i until a.length).firstOrNull { !a[it].isDigit() } ?: a.length
                    val endB = (j until b.length).firstOrNull { !b[it].isDigit() } ?: b.length
                    val x = a.substring(i, endA).trimStart('0')
                    val y = b.substring(j, endB).trimStart('0')
                    val byValue = if (x.length != y.length) x.length.compareTo(y.length) else x.compareTo(y)
                    if (byValue != 0) return byValue
                    i = endA
                    j = endB
                    continue
                }
                val x = a[i].lowercaseChar()
                val y = b[j].lowercaseChar()
                if (x != y) return x.compareTo(y)
                i++
                j++
            }
            val byLength = (a.length - i).compareTo(b.length - j)
            return if (byLength != 0) byLength else a.compareTo(b)
        }
    }
}
