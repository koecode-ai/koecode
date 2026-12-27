// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.GitActionKind
import ai.koecode.koewire.GitActionResult
import ai.koecode.koewire.GitBranchResult
import ai.koecode.koewire.GitChanged
import ai.koecode.koewire.GitChangesResult
import ai.koecode.koewire.GitCommitResult
import ai.koecode.koewire.GitContentKind
import ai.koecode.koewire.GitContentResult
import ai.koecode.koewire.GitFileStatus
import ai.koecode.koewire.GitFingerprintResult
import ai.koecode.koewire.GitRepo
import ai.koecode.koewire.GitReposResult
import ai.koecode.koewire.GitStatusResult
import ai.koecode.koewire.GitUnwatchResult
import ai.koecode.koewire.GitWatchResult
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.testing.engine.FakeEngine
import ai.koecode.testing.engine.FakeRpcError
import java.security.MessageDigest
import java.util.UUID

/**
 * The git repositories of a [FakeEngine], in memory: each file has its `HEAD`, index
 * and working-tree text, and the engine answers `git.repos` / `branch` / `changes` / `fingerprint` /
 * `content` / `action` / `commit` / `watch` / `unwatch` and `git.status` (the file explorer's colours) as protocol/schema/koewire/rpc/git.*.json describes, with
 * `git.diff`'s raw output. Each change is told as `git.changed` for every watch of its repository.
 *
 * Simplified: a watch is the engine's, not the connection's (every client hears it); the diffs have one hunk per file; there are no commits to read back (`commit_diff`).
 */
class FakeGit(
    private val engine: FakeEngine,
    /** The folders of the sessions and projects it serves. */
    val projects: FakeProjects = FakeProjects(),
) {

    /** One file: its text in `HEAD`, in the index and in the working tree; null where it does not exist. */
    data class FakeFile(val head: String?, val index: String?, val working: String?) {
        val untracked: Boolean get() = head == null && index == null && working != null
    }

    private class Repo(val root: String, var branch: String, val files: MutableMap<String, FakeFile>)

    /** A watch as `git.watch` named it. */
    private data class Watch(val sessionId: String?, val projectId: String?, val root: String)

    private val lock = Any()
    private val repos = LinkedHashMap<String, Repo>()
    private val watches = mutableMapOf<Watch, Int>()

    /** Gives the repository at [root] its [branch] and [files] (path → versions), replacing it. */
    fun seed(root: String, branch: String, files: Map<String, FakeFile>) = synchronized(lock) {
        repos[root] = Repo(root, branch, files.toMutableMap())
    }

    /** Every repository's working tree: the absolute path of each file there is → its text (what [FakeFiles] shows). */
    fun workingFiles(): Map<String, String> = synchronized(lock) {
        buildMap {
            for (repo in repos.values) for ((path, file) in repo.files) file.working?.let { put("${repo.root}/$path", it) }
        }
    }

    /**
     * [text] as the working-tree version of [path] (absolute), as an editor saving it: a new file is
     * untracked. False, and nothing written, when [path] is in no repository.
     */
    fun writeWorking(path: String, text: String): Boolean = synchronized(lock) {
        val repo = repos.values.filter { path.startsWith("${it.root}/") }.maxByOrNull { it.root.length } ?: return false
        val relative = path.removePrefix("${repo.root}/")
        repo.files[relative] = (repo.files[relative] ?: FakeFile(head = null, index = null, working = null)).copy(working = text)
        changed(repo)
        true
    }

    init {
        engine.handle(RpcMethods.GitRepos) { p ->
            synchronized(lock) {
                val folder = projects.folder(p.sessionId, p.projectId)
                GitReposResult(reposOf(folder).map { GitRepo(name = it.root.substringAfterLast('/'), root = it.root) })
            }
        }
        engine.handle(RpcMethods.GitStatus) { p ->
            synchronized(lock) {
                val statuses = buildMap {
                    for (repo in reposOf(projects.folder(p.sessionId, p.projectId))) {
                        for ((path, file) in repo.files) status(file)?.let { put("${repo.root}/$path", it) }
                    }
                }
                GitStatusResult(statuses)
            }
        }
        engine.handle(RpcMethods.GitBranch) { p -> synchronized(lock) { GitBranchResult(repo(p.sessionId, p.projectId, p.repoRoot).branch) } }
        engine.handle(RpcMethods.GitChanges) { p ->
            synchronized(lock) {
                val files = repo(p.sessionId, p.projectId, p.repoRoot).files.toSortedMap()
                GitChangesResult(
                    stagedDiff = files.entries.joinToString("") { (path, f) -> unifiedDiff(path, f.head, f.index) },
                    unstagedDiff = files.entries.filter { !it.value.untracked && it.value.index != null }
                        .joinToString("") { (path, f) -> unifiedDiff(path, f.index, f.working) },
                    untracked = files.filterValues { it.untracked }.keys.toList(),
                )
            }
        }
        engine.handle(RpcMethods.GitFingerprint) { p ->
            synchronized(lock) { GitFingerprintResult(fingerprint(repo(p.sessionId, p.projectId, p.repoRoot))) }
        }
        engine.handle(RpcMethods.GitContent) { p ->
            synchronized(lock) {
                val file = repo(p.sessionId, p.projectId, p.repoRoot).files[relative(p.path)]
                GitContentResult(
                    content = when (p.kind) {
                        GitContentKind.Head -> file?.head
                        GitContentKind.Working -> file?.working
                        else -> throw FakeRpcError(RpcErrorCode.NotFound, "no commits in the fake engine")
                    },
                )
            }
        }
        engine.handle(RpcMethods.GitAction) { p ->
            synchronized(lock) {
                val repo = repo(p.sessionId, p.projectId, p.repoRoot)
                act(repo, p.action, p.path?.let(::relative), p.pathspec?.let(::relative))
                changed(repo)
                GitActionResult()
            }
        }
        engine.handle(RpcMethods.GitCommit) { p ->
            synchronized(lock) {
                val repo = repo(p.sessionId, p.projectId, p.repoRoot)
                if (p.message.isBlank()) throw FakeRpcError(RpcErrorCode.Conflict, "Aborting commit due to empty commit message.")
                if (repo.files.values.none { it.head != it.index }) throw FakeRpcError(RpcErrorCode.Conflict, "nothing to commit, working tree clean")
                repo.update { _, f -> f.copy(head = f.index) }
                changed(repo)
                GitCommitResult(sha = sha(UUID.randomUUID().toString()))
            }
        }
        engine.handle(RpcMethods.GitWatch) { p ->
            synchronized(lock) {
                repo(p.sessionId, p.projectId, p.repoRoot)
                watches.merge(Watch(p.sessionId, p.projectId, p.repoRoot), 1, Int::plus)
                GitWatchResult()
            }
        }
        engine.handle(RpcMethods.GitUnwatch) { p ->
            synchronized(lock) {
                val watch = Watch(p.sessionId, p.projectId, p.repoRoot)
                watches.computeIfPresent(watch) { _, n -> (n - 1).takeIf { it > 0 } }
                GitUnwatchResult()
            }
        }
    }

    private fun act(repo: Repo, action: GitActionKind, path: String?, pathspec: String?) {
        fun one(): String = path ?: throw FakeRpcError(RpcErrorCode.InvalidParams, "path is required for ${action.rawValue}")
        fun inSpec(file: String) = pathspec == null || file == pathspec || file.startsWith("$pathspec/")
        when (action) {
            GitActionKind.Stage -> repo.update(one()) { f -> f.copy(index = f.working) }
            GitActionKind.Unstage -> repo.update(one()) { f -> f.copy(index = f.head) }
            GitActionKind.Discard -> repo.update(one()) { f ->
                if (f.untracked) throw FakeRpcError(RpcErrorCode.Conflict, "error: pathspec '${one()}' did not match any file(s) known to git")
                f.copy(working = f.index)
            }
            GitActionKind.RemoveUntracked -> repo.update(one()) { f -> if (f.untracked) f.copy(working = null) else f }
            GitActionKind.StageAll -> repo.update { path, f -> if (inSpec(path)) f.copy(index = f.working) else f }
            GitActionKind.UnstageAll -> repo.update { path, f -> if (inSpec(path)) f.copy(index = f.head) else f }
            GitActionKind.DiscardAll -> repo.update { path, f ->
                when {
                    !inSpec(path) -> f
                    f.untracked -> f.copy(working = null)
                    else -> f.copy(working = f.index)
                }
            }
            is GitActionKind.Unknown -> throw FakeRpcError(RpcErrorCode.InvalidParams, "unknown action ${action.raw}")
        }
    }

    /**
     * What `git status --porcelain=v1` makes of [file], the first that applies as GitFileStatus.json
     * orders them (no conflicts, ignored files or renames here); null when it is unchanged.
     */
    private fun status(file: FakeFile): GitFileStatus? = when {
        file.untracked -> GitFileStatus.Untracked
        file.working == null || file.index == null -> GitFileStatus.Deleted
        file.index != file.working || (file.head != null && file.head != file.index) -> GitFileStatus.Modified
        file.head == null -> GitFileStatus.Added
        else -> null
    }

    private fun Repo.update(path: String, change: (FakeFile) -> FakeFile) {
        val file = files[path] ?: throw FakeRpcError(RpcErrorCode.Conflict, "fatal: pathspec '$path' did not match any files")
        put(path, change(file))
    }

    private fun Repo.update(change: (String, FakeFile) -> FakeFile) {
        for (path in files.keys.toList()) put(path, change(path, files.getValue(path)))
    }

    /** A file that exists nowhere any more leaves the repository. */
    private fun Repo.put(path: String, file: FakeFile) {
        if (file.head == null && file.index == null && file.working == null) files.remove(path) else files[path] = file
    }

    private fun changed(repo: Repo) {
        for (watch in watches.keys.filter { it.root == repo.root }) {
            engine.emit(GitChanged(sessionId = watch.sessionId, projectId = watch.projectId, repoRoot = repo.root))
        }
    }


    /** As `git.repos`: the folder's own repository, else an ancestor's, else its children's. */
    private fun reposOf(folder: String): List<Repo> {
        repos.values.filter { folder == it.root || folder.startsWith("${it.root}/") }.maxByOrNull { it.root.length }?.let { return listOf(it) }
        return repos.values.filter { it.root.substringBeforeLast('/') == folder }.sortedBy { it.root }
    }

    private fun repo(sessionId: String?, projectId: String?, root: String): Repo {
        val folder = projects.folder(sessionId, projectId)
        return reposOf(folder).firstOrNull { it.root == root }
            ?: throw FakeRpcError(RpcErrorCode.InvalidParams, "$root is not a repository of $folder")
    }

    private fun relative(path: String): String {
        if (path.isEmpty() || path.startsWith("/") || path.split('/').contains("..")) {
            throw FakeRpcError(RpcErrorCode.InvalidParams, "not a relative path: $path")
        }
        return path.trimEnd('/')
    }

    private fun fingerprint(repo: Repo): String = sha(repo.branch + repo.files.toSortedMap().toString())

    private fun sha(text: String): String =
        MessageDigest.getInstance("SHA-1").digest(text.toByteArray()).joinToString("") { "%02x".format(it) }

    companion object {
        private const val CONTEXT = 3

        /**
         * `git diff` of one file from [old] to [new] (null: the file does not exist there), with one hunk
         * around what changed and [CONTEXT] lines of context; empty when they are the same.
         */
        fun unifiedDiff(path: String, old: String?, new: String?): String {
            if (old == new) return ""
            val a = lines(old)
            val b = lines(new)
            var prefix = 0
            while (prefix < a.size && prefix < b.size && a[prefix] == b[prefix]) prefix++
            var suffix = 0
            while (suffix < a.size - prefix && suffix < b.size - prefix && a[a.size - 1 - suffix] == b[b.size - 1 - suffix]) suffix++
            val from = (prefix - CONTEXT).coerceAtLeast(0)
            val oldEnd = (a.size - suffix + CONTEXT).coerceAtMost(a.size)
            val newEnd = (b.size - suffix + CONTEXT).coerceAtMost(b.size)
            val body = a.subList(from, prefix).map { " $it" } +
                a.subList(prefix, a.size - suffix).map { "-$it" } +
                b.subList(prefix, b.size - suffix).map { "+$it" } +
                a.subList(a.size - suffix, oldEnd).map { " $it" }
            val oldCount = oldEnd - from
            val newCount = newEnd - from
            fun start(count: Int) = if (count == 0) from else from + 1
            val header = buildString {
                append("diff --git a/$path b/$path\n")
                when {
                    old == null -> append("new file mode 100644\n")
                    new == null -> append("deleted file mode 100644\n")
                }
                append("--- ${if (old == null) "/dev/null" else "a/$path"}\n")
                append("+++ ${if (new == null) "/dev/null" else "b/$path"}\n")
                append("@@ -${start(oldCount)},$oldCount +${start(newCount)},$newCount @@\n")
            }
            return header + body.joinToString("") { "$it\n" }
        }

        private fun lines(text: String?): List<String> = when {
            text.isNullOrEmpty() -> emptyList()
            else -> text.removeSuffix("\n").split("\n")
        }
    }
}
