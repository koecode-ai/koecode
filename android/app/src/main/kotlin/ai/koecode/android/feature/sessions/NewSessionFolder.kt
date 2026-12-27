// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

/*
 * «Nueva sesión»'s folder, as desktop's (newSession.ts) and the Mac's: the folder decides the project, the innermost
 * one whose root holds it. The engine keeps sessions per project (`session.create` needs `project_id`), so a folder in
 * no project offers «Nuevo proyecto…» with it, which drafts the project: «Crear» makes it with the session as its main
 * one (`project.create`). Paths are the engine's machine's: absolute, with `/` or `\`.
 */

/** Paths of the engine's machine, which this device cannot see: compared as text. */
object EnginePaths {
    private val ABSOLUTE = Regex("""^(/|[A-Za-z]:[\\/]|\\\\)""")
    private val SEPARATORS_AT_END = Regex("""[\\/]+$""")
    private val SEPARATOR = Regex("""[\\/]""")

    /** Whether [path] is absolute on some machine: `/…` (Linux, macOS), `C:\…` or `\\server\…` (Windows). */
    fun isAbsolute(path: String): Boolean = ABSOLUTE.containsMatchIn(path.trim())

    /** [path] without the separators at its end (the root `/` stays). */
    fun trimmed(path: String): String {
        val text = path.trim()
        val cut = text.replace(SEPARATORS_AT_END, "")
        return cut.ifEmpty { text.take(1) }
    }

    /** The last part of a folder's path: a new project's name. */
    fun folderName(path: String): String = trimmed(path).split(SEPARATOR).lastOrNull { it.isNotEmpty() } ?: trimmed(path)

    /** [path] relative to [root]: "" when it is [root] itself, the rest when it is inside it, null when elsewhere. */
    fun relativeTo(root: String, path: String): String? {
        val base = trimmed(root)
        val wanted = trimmed(path)
        if (wanted == base) return ""
        val separator = if (base.contains('\\') && !base.contains('/')) "\\" else "/"
        val prefix = if (base.endsWith("/") || base.endsWith("\\")) base else base + separator
        return if (wanted.startsWith(prefix)) wanted.removePrefix(prefix) else null
    }
}

/** Where the folder of «Nueva sesión» is. */
sealed interface FolderPlace {
    /** No folder written yet. */
    data object Empty : FolderPlace

    /** Not an absolute path: the engine's folders are written whole. */
    data object NotAbsolute : FolderPlace

    /** In [project] (the innermost whose root holds it), [subfolder] relative to its root ("" the root itself). */
    data class InProject(val project: ProjectChoice, val subfolder: String) : FolderPlace

    /** In no project of the engine: a session there needs «Nuevo proyecto…» first. */
    data object NoProject : FolderPlace

    companion object {
        /** Where [folder] is among [projects]. */
        fun of(projects: List<ProjectChoice>, folder: String): FolderPlace {
            if (folder.isBlank()) return Empty
            if (!EnginePaths.isAbsolute(folder)) return NotAbsolute
            return projectOf(projects, folder) ?: NoProject
        }

        /** The innermost project of [projects] whose root holds [folder], with the folder relative to that root. */
        fun projectOf(projects: List<ProjectChoice>, folder: String): InProject? =
            projects.mapNotNull { project ->
                val root = project.root?.takeIf { it.isNotBlank() } ?: return@mapNotNull null
                EnginePaths.relativeTo(root, folder)?.let { InProject(project, it) to EnginePaths.trimmed(root).length }
            }.maxByOrNull { it.second }?.first
    }
}

/**
 * «Nuevo proyecto…» of «Nueva sesión»: [name] and [folder] as typed. It can go back to «Nueva sesión» when both are
 * given, the folder is absolute and no project of the engine has it as its root ([takenBy]); there it is the pending
 * project ([choice]), which the engine makes, with the session as its main one, only on «Crear».
 */
data class NewProjectDraft(val name: String, val folder: String) {
    /** The draft as «Nueva sesión» holds it: trimmed. */
    fun trimmed() = NewProjectDraft(name.trim(), EnginePaths.trimmed(folder))

    /** The draft as a project of «Nueva sesión»: pending, with no id, its root deciding the folder's place. */
    fun choice() = ProjectChoice(projectId = "", name = name.trim(), root = EnginePaths.trimmed(folder), pending = true)

    /** The project whose root [folder] already is, if any: «Nuevo proyecto» does not make a second one. */
    fun takenBy(projects: List<ProjectChoice>): ProjectChoice? {
        val folder = folder.trim().takeIf { it.isNotEmpty() } ?: return null
        val wanted = EnginePaths.trimmed(folder)
        return projects.firstOrNull { project -> project.root?.let { EnginePaths.trimmed(it) == wanted } == true }
    }

    fun canCreate(projects: List<ProjectChoice>): Boolean =
        name.isNotBlank() && EnginePaths.isAbsolute(folder) && takenBy(projects) == null

    companion object {
        /** The draft for [folder]: named after it. */
        fun of(folder: String) = NewProjectDraft(EnginePaths.folderName(folder), folder.trim())
    }
}

/**
 * The project roots that complete [folder] as typed: those starting with it (all of them while it is empty), not the
 * folder itself, at most [limit].
 */
fun folderSuggestions(projects: List<ProjectChoice>, folder: String, limit: Int = 5): List<ProjectChoice> {
    val typed = folder.trim()
    return projects
        .filter { project -> project.root?.takeIf { it.isNotBlank() }?.let { it.startsWith(typed) && EnginePaths.trimmed(it) != EnginePaths.trimmed(typed) } == true }
        .sortedBy { it.root }
        .take(limit)
}
