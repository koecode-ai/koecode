// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.settings

/**
 * The git folder filter's choice, remembered per session folder on this device, as the iPad does: the folder
 * (the default) or the whole repo.
 */
interface GitScopePrefs {
    /** Whether the whole repo was chosen for [folder] (an engine and its absolute path). */
    suspend fun gitWholeRepo(folder: String): Boolean

    suspend fun setGitWholeRepo(folder: String, whole: Boolean)

    companion object {
        /** The key of a session's folder: the same path on two engines is two folders. */
        fun folder(engineId: String, path: String): String = "$engineId:$path"
    }
}
