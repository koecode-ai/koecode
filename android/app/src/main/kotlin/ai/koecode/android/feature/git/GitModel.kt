// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.git

import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.koewire.DiffHunk
import ai.koecode.koewire.GitChangesResult
import ai.koecode.koewire.GitRepo
import ai.koecode.state.git.GitChangeKind
import ai.koecode.state.git.GitDiffParser
import ai.koecode.state.git.addedLines
import ai.koecode.state.git.removedLines

/** One row of the git screen: a file in «Preparados» ([staged]) or in «Cambios». */
data class GitFile(
    val path: String,
    val oldPath: String?,
    val kind: GitChangeKind,
    val staged: Boolean,
    /** Its hunks; empty for an untracked file (its content is asked when it opens) or a binary one. */
    val hunks: List<DiffHunk>,
    /** The folder filter's prefix ([GitScope.prefix]) cut from the path it shows; "" when it shows the whole path. */
    val base: String = "",
) {
    /** The same path can be in both sections. */
    val key: String get() = (if (staged) "staged:" else "changes:") + path

    val untracked: Boolean get() = kind == GitChangeKind.Untracked

    /** The file's name and its folder ("" at the root), as the iPad's row shows them. */
    val name: String get() = path.substringAfterLast('/')
    val folder: String get() = path.removePrefix(base).substringBeforeLast('/', "")

    companion object {
        /** «Preparados» and «Cambios» (unstaged, then untracked) from `git.changes`' raw output. */
        fun sections(changes: GitChangesResult): Pair<List<GitFile>, List<GitFile>> {
            fun parsed(output: String, staged: Boolean) = GitDiffParser.parse(output).map { GitFile(it.path, it.oldPath, it.kind, staged, it.diff.hunks) }
            val untracked = changes.untracked.map { GitFile(it, null, GitChangeKind.Untracked, staged = false, hunks = emptyList()) }
            return parsed(changes.stagedDiff, staged = true) to parsed(changes.unstagedDiff, staged = false) + untracked
        }
    }
}

/** A repository's branch and changes, as `git.branch` and `git.changes` told them. */
data class GitTree(
    /** Null when git cannot tell (no commit yet). */
    val branch: String? = null,
    val staged: List<GitFile> = emptyList(),
    val changes: List<GitFile> = emptyList(),
    /** The engine cut the diffs to fit: some files may be missing. */
    val truncated: Boolean = false,
) {
    val clean: Boolean get() = staged.isEmpty() && changes.isEmpty()

    /** The file with [key], wherever it is now. */
    fun file(key: String): GitFile? = staged.firstOrNull { it.key == key } ?: changes.firstOrNull { it.key == key }
}

/**
 * The filter by the session's folder, as the iPad's: when the session works in a subfolder of the repository,
 * the screen shows only the changes under it, with paths relative to it, until the user picks the whole repo.
 */
object GitScope {
    /**
     * The session's folder [cwd] relative to [root], with a final slash ("android/"); null when they are the same
     * folder or [cwd] is not under [root] (nothing to filter).
     */
    fun prefix(root: String, cwd: String?): String? {
        if (cwd == null) return null
        val base = root.trimEnd('/') + "/"
        val folder = cwd.trimEnd('/') + "/"
        if (folder == base || !folder.startsWith(base)) return null
        return folder.removePrefix(base)
    }

    /** Whether [path] (relative to the repository) is under [prefix]: the folder itself or anything in it. */
    fun matches(path: String, prefix: String): Boolean = path == prefix.dropLast(1) || path.startsWith(prefix)

    /** [tree] with only the changes under [prefix], whose paths show relative to it. */
    fun filter(tree: GitTree, prefix: String): GitTree = tree.copy(
        staged = tree.staged.filter { matches(it.path, prefix) }.map { it.copy(base = prefix) },
        changes = tree.changes.filter { matches(it.path, prefix) }.map { it.copy(base = prefix) },
    )

    /** How many of [tree]'s staged changes are outside [prefix]: a commit takes them too (the index is the repo's). */
    fun stagedOutside(tree: GitTree, prefix: String): Int = tree.staged.count { !matches(it.path, prefix) }
}

/** What the git screen shows. */
data class GitPage(
    val repos: List<GitRepo> = emptyList(),
    val repo: GitRepo? = null,
    /**
     * The repository shown; failed when the session's folder has no repository, or the engine did not
     * answer (`git_no_repository` + «Reintentar»).
     */
    val tree: Loadable<GitTree> = Loadable.Loading,
    /** Connected to an engine that offers git: actions are possible. */
    val canEdit: Boolean = false,
    /** The session's folder relative to [repo] ([GitScope.prefix]); null at the repository's root (no chip). */
    val scope: String? = null,
    /** The user chose the whole repo over the folder (remembered per folder). */
    val wholeRepo: Boolean = false,
) {
    /** The folder filter applies: the session is in a subfolder and the user did not pick the whole repo. */
    val filtered: Boolean get() = scope != null && !wholeRepo

    /** The changes shown: the folder's only while [filtered]. */
    val shown: GitTree? get() = tree.loaded?.let { all -> scope?.takeIf { filtered }?.let { GitScope.filter(all, it) } ?: all }

    /** Staged changes outside the folder while [filtered]: the commit takes them as well. */
    val stagedOutside: Int get() = scope?.takeIf { filtered }?.let { prefix -> tree.loaded?.let { GitScope.stagedOutside(it, prefix) } } ?: 0

    /** The file with [key], wherever it is now. */
    fun file(key: String): GitFile? = shown?.file(key)
}

/**
 * The file open in the diff, with its hunks. An untracked file is shown whole, as a single hunk of added
 * lines: its [content] is read when it opens; null for a tracked file, whose diff says it all.
 */
data class GitFileView(val file: GitFile, val content: Loadable<ReadFile>? = null) {
    val hunks: List<DiffHunk>
        get() = when (val text = content?.loaded) {
            is ReadFile.Text -> listOf(DiffHunk(oldStart = 0, oldLines = 0, newStart = 1, newLines = text.lines.size.toLong(), lines = text.lines.map { "+$it" }))
            else -> file.hunks
        }

    val additions: Int get() = addedLines(hunks)
    val deletions: Int get() = removedLines(hunks)

    /** A new file shows «Archivo nuevo». */
    val isNew: Boolean get() = file.kind == GitChangeKind.Added || file.untracked
}
