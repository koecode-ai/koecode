// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import java.util.UUID

/**
 * The ids a form gives to what it creates (`id` of `session.create`, `project.create`,
 * `task.create` and `knowledge.save`). The form keeps one of these
 * while it is open: asked again with the same content, after an answer that did not arrive, it gives the same id and
 * the engine returns what it made the first time. Changed content is another creation.
 */
class CreationId(private val newId: () -> String = { UUID.randomUUID().toString() }) {
    private var last: Pair<Any, String>? = null

    /** The id for [content], all that the call sends. */
    fun of(content: Any): String {
        last?.let { (made, id) -> if (made == content) return id }
        return newId().also { last = content to it }
    }

    /** What was asked is made: asking for the same again is another one. */
    fun done() {
        last = null
    }
}
