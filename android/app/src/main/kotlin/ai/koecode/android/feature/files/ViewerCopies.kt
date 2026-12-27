// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import java.io.File
import java.util.UUID

/**
 * The files' viewer's copies of the project's files, in the app's cache ([root], `cache/viewer`: out of the
 * backup, and what the app's `FileProvider` shares). Each copy has a folder of its own, so it keeps the file's
 * name for the app that opens it, and belongs to one viewer: deleted when that viewer leaves ([delete]).
 *
 * This process's copies live under a folder of its own ([process]): at the app's start, [clearLeftovers] deletes
 * what a process that died left, without touching a copy this one has already begun.
 */
class ViewerCopies(
    private val root: File,
    private val process: String = UUID.randomUUID().toString(),
) {
    private val folder = File(root, process)

    /** A new, empty place for a copy of the file named [name] (its folder is made); blocking. */
    fun create(name: String): File {
        val dir = File(folder, UUID.randomUUID().toString())
        dir.mkdirs()
        return File(dir, name.takeUnless { it.isBlank() || it == "." || it == ".." } ?: "file")
    }

    /** Deletes [copy] (made by [create]) with its folder, whatever is left of it; blocking. */
    fun delete(copy: File) {
        val dir = copy.parentFile ?: return
        if (dir.parentFile == folder) dir.deleteRecursively() else copy.delete()
    }

    /** At the app's start: the copies an earlier process left (it died with a viewer open); blocking. */
    fun clearLeftovers() {
        root.listFiles()?.filter { it.name != process }?.forEach { it.deleteRecursively() }
    }

    companion object {
        /** The folder, in the app's cache, that holds the copies and that the `FileProvider` shares (`res/xml/viewer_paths.xml`). */
        const val FOLDER = "viewer"
    }
}
