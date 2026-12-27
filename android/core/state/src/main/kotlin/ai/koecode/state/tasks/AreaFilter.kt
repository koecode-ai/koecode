// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.tasks

/** Which tasks a board shows: every area, the general ones (no area), or one area. */
sealed interface AreaFilter {
    data object All : AreaFilter

    data object General : AreaFilter

    data class Area(val name: String) : AreaFilter

    /** Whether a task of [area] passes the filter (an area compared ignoring case, as the engine does). */
    fun shows(area: String?): Boolean = when (this) {
        All -> true
        General -> area == null
        is Area -> area.equals(name, ignoreCase = true)
    }

    /** Whether [other] shows the same tasks: an area's spelling aside. */
    fun same(other: AreaFilter): Boolean = this == other || (this is Area && other is Area && name.equals(other.name, ignoreCase = true))
}
