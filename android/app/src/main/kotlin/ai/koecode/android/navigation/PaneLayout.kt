// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.navigation

import ai.koecode.state.SessionRef
import kotlin.reflect.KClass

/**
 * How the app lays out its screens for the window's width, as the iPad does with its sidebar: from
 * [TWO_PANES_MIN_WIDTH_DP] (Material's «expanded» width) the session list stays on the left and the session, or
 * one of its places, fills the right; below it, one screen at a time, as on the phone.
 *
 * In Settings, its sections take the list's place and the page the right, on the same terms ([SettingsStack]).
 *
 * Both layouts share one back stack (the list, a chat, its places), so a change of width (rotating, folding or
 * unfolding) keeps the session open and what is typed in it.
 */
enum class PaneLayout {
    Single,
    Two,
    ;

    companion object {
        const val TWO_PANES_MIN_WIDTH_DP = 840

        fun of(widthDp: Int): PaneLayout = if (widthDp >= TWO_PANES_MIN_WIDTH_DP) Two else Single

        /**
         * The screens that go in the right pane, next to the list: the list's own place (empty there), a session
         * and its places. Settings' screens go next to its sections ([showsSettings]), and every other one (the first
         * run, pairing, the guide from a session…) takes the whole window.
         */
        val SESSION_SIDE: Set<KClass<*>> = setOf(
            SessionsRoute::class,
            ChatRoute::class,
            TasksRoute::class,
            GitRoute::class,
            FilesRoute::class,
            KnowledgeRoute::class,
            KnowledgeEntryRoute::class,
            KnowledgeEditorRoute::class,
            ProcessesRoute::class,
            ProcessRoute::class,
            WebViewRoute::class,
            PlanRoute::class,
            KoeLogRoute::class,
        )

        /** Whether the list shows on the left: two panes, with a screen of the session side on top. */
        fun showsList(layout: PaneLayout, top: KClass<*>?): Boolean = layout == Two && top in SESSION_SIDE

        /**
         * Whether the sections of Settings show on the left: two panes, with a screen of Settings, or one opened from
         * there, on top of [entries], the back stack's routes. Pairing takes the whole window, also from Settings.
         */
        fun showsSettings(layout: PaneLayout, entries: List<Any>): Boolean =
            layout == Two && entries.lastOrNull() !is PairingRoute && SettingsStack(entries, layout).isInSettings

        /**
         * The session marked in the list: the one whose chat is on screen (the pager may have moved to another
         * page) or, while one of its places is on top, the last chat of the back stack ([chats], bottom first).
         */
        fun marked(chats: List<SessionRef>, onScreen: SessionRef?): SessionRef? = onScreen ?: chats.lastOrNull()
    }
}

/**
 * Where a session tapped in the list opens with two panes: the chat already in the right pane comes back to
 * the top (its places close, its draft stays), or another replaces it and everything above the list.
 */
enum class PaneOpen {
    BackToChat,
    Replace,
    ;

    companion object {
        fun of(tapped: SessionRef, marked: SessionRef?, chatInStack: Boolean): PaneOpen =
            if (chatInStack && tapped == marked) BackToChat else Replace
    }
}
