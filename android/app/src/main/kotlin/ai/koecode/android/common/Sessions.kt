// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.common

import ai.koecode.state.SessionRef
import ai.koecode.text.MarkdownText

/**
 * A session as one string, `<engineId>/<sessionId>`: the base of the keys and tags that name a session
 * (list items, pager pages, test tags, notification tags), so that every one is built the same way.
 */
val SessionRef.key: String get() = "$engineId/$sessionId"

/**
 * An agent's message as plain text on one line (a row of the list, a turn-ended notification): its markdown
 * as the voice reads it ([MarkdownText.plain]), the lines joined. Null when nothing is left.
 */
fun messageOneLine(text: String): String? =
    MarkdownText.plain(text).lineSequence()
        .map(String::trim)
        .filter(String::isNotEmpty)
        .joinToString(" ")
        .takeIf(String::isNotEmpty)
