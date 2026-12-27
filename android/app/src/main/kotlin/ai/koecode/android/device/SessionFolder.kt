// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.device

/**
 * Paths inside a session's folder on the engine's computer, as `editor.open_file` and `editor.state` need them. The
 * folder is the engine's, so it may be a Windows one (`C:\proyectos\api`), which joins and compares as Windows does.
 */
internal object SessionFolder {
    /**
     * The absolute path of [path]: as it is when absolute (it may be outside [folder]: the engine says what the
     * session reaches), else from [folder].
     */
    fun file(folder: String, path: String): String {
        if (isAbsolute(path)) return path
        val windows = isWindows(folder)
        val joined = folder.trimEnd('/', '\\') + (if (windows) "\\" else "/") + path.removePrefix("./").removePrefix(".\\")
        return if (windows) joined.replace('/', '\\') else joined
    }

    /** [path] from [folder], or null when it is not inside it. */
    fun relative(folder: String, path: String): String? {
        val windows = isWindows(folder)
        val root = folder.trimEnd('/', '\\') + if (windows) "\\" else "/"
        return path.takeIf { it.startsWith(root, ignoreCase = windows) }?.substring(root.length)
    }

    /** The file's name, the last part of [path]. A `\` separates folders only in a Windows path; elsewhere it may be in a name. */
    fun nameOf(path: String): String {
        val name = path.substringAfterLast('/')
        return if (path.startsWith("\\\\") || DRIVE.containsMatchIn(path)) name.substringAfterLast('\\') else name
    }

    // A Windows engine's folder has its own separator, and no other (the chat's ThreadFileOpener reads it the same way).
    private fun isWindows(folder: String): Boolean = '\\' in folder && '/' !in folder

    private fun isAbsolute(path: String): Boolean = path.startsWith("/") || path.startsWith("\\\\") || DRIVE.containsMatchIn(path)

    private val DRIVE = Regex("^[A-Za-z]:[\\\\/]")
}
