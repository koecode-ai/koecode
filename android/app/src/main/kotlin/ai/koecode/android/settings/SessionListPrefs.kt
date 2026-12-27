// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.settings

import kotlinx.coroutines.flow.Flow

/** The three views of the list, as the iPhone's selector (`SharedSessionListFilter`): Projects, Active, «Te necesitan». */
enum class SessionListFilter { Projects, Active, Inbox }

/** What the list remembers between launches, as the iPhone does: the view chosen (the engine filter is per run). */
interface SessionListPrefs {
    val sessionListFilter: Flow<SessionListFilter>

    suspend fun setSessionListFilter(filter: SessionListFilter)
}
