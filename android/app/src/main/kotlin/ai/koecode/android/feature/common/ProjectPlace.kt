// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.R
import ai.koecode.koewire.Session
import ai.koecode.state.SessionRef
import ai.koecode.state.isKoe
import androidx.annotation.StringRes

/** [place] opened from [session]'s chat, in the session's project [projectId] (null: it has none). */
data class PlaceOpening(val place: ProjectPlace, val session: SessionRef, val projectId: String?)

/**
 * The project's screens a session opens from its chat. Each one shows when the
 * session has what it needs.
 */
enum class ProjectPlace(@StringRes val title: Int) {
    /** The project's tasks: a session with a project. The first of the places in the chat's «⋯» menu. */
    Tasks(R.string.tasks),

    /**
     * The repository of the session's folder: a folder that holds one. Hidden until `git.repos` says so,
     * as the Mac, the iPad and the desktop hide their Git tab (Koe's folder is no repository).
     */
    Git(R.string.session_tab_git),

    /** The session's folder, to browse and read: a session with a folder. */
    Files(R.string.session_tab_files),

    /** The knowledge base, to search and read (global entries without a project). */
    Knowledge(R.string.knowledge_tab),

    /** The project's processes and their terminals: a session with a project. */
    Processes(R.string.project_tab_processes),

    /**
     * The page the session's agent opened (`webview.open`), to go back to it: while
     * the app keeps one for the session ([ai.koecode.android.web.WebPages]).
     */
    Web(R.string.session_tab_web),

    /** «What Koe did»: only in Koe's chat. */
    KoeLog(R.string.autonomy_log_title),
    ;

    /**
     * Whether [session] can open this place; [hasWebPage]: the app keeps a page for it;
     * [hasGitRepository]: `git.repos` found a repository in its folder (null while not asked or not answered).
     */
    fun isOffered(session: Session, hasWebPage: Boolean = false, hasGitRepository: Boolean? = null): Boolean = when (this) {
        Tasks -> session.projectId != null
        Git -> session.fullPath.isNotBlank() && hasGitRepository == true
        Files -> session.fullPath.isNotBlank()
        Knowledge -> true
        Processes -> session.projectId != null
        Web -> hasWebPage
        KoeLog -> session.isKoe
    }

    companion object {
        /** The places [session] can open ([isOffered]). */
        fun offered(session: Session, hasWebPage: Boolean = false, hasGitRepository: Boolean? = null): Set<ProjectPlace> =
            entries.filterTo(LinkedHashSet()) { it.isOffered(session, hasWebPage, hasGitRepository) }
    }
}
