// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.state.SessionRef
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * The session whose chat is on screen, which voice mode follows: the chat screen tells it
 * while it is started ([show]) and stops ([hide]) when it leaves the screen or another page settles.
 */
class VisibleSession {
    private val _ref = MutableStateFlow<SessionRef?>(null)

    /** The session on screen, or null when no chat is. */
    val ref: StateFlow<SessionRef?> = _ref.asStateFlow()

    fun show(ref: SessionRef) {
        _ref.value = ref
    }

    /** [ref] is not on screen any more (nothing changes when another session is shown already). */
    fun hide(ref: SessionRef) {
        _ref.compareAndSet(ref, null)
    }
}
