// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.state.SessionRef

/**
 * The files the Files viewer shows, per session: what `editor.state` reports to the engine (the agent's
 * `get_editor_state`). A viewer of a file says so while it lives ([show]) and stops when it goes ([Shown.close]);
 * the file a session shows is the last one still open, the screen on top of the others.
 */
class ShownFiles {
    private val shown = mutableListOf<Shown>()

    /** [path], an absolute path of the engine's computer, is on screen in [ref]'s Files until the result is closed. */
    fun show(ref: SessionRef, path: String): Shown = Shown(ref, path).also { synchronized(shown) { shown += it } }

    /** The file [ref]'s Files show; null when none is open. */
    fun current(ref: SessionRef): String? = synchronized(shown) { shown.lastOrNull { it.ref == ref }?.path }

    /** One file on screen; closing it twice is harmless. */
    inner class Shown internal constructor(val ref: SessionRef, val path: String) : AutoCloseable {
        override fun close() {
            synchronized(shown) { shown.remove(this) }
        }
    }
}
