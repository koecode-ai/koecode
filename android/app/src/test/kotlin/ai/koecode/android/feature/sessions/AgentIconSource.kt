// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import java.io.File

/**
 * The common source of the agent icons (assets/agents/icons), read from the sources (the tests run in `app/`, and the
 * folder is an input of the test task): the ids with an icon of their own, one SVG each, the generic one aside.
 */
internal object AgentIconSource {
    private val ICONS = File("../../assets/agents/icons")

    fun ids(): Set<String> {
        val files = checkNotNull(ICONS.listFiles()) { "no common source of agent icons at ${ICONS.absolutePath}" }
        return files.filter { it.extension == "svg" }.map { it.nameWithoutExtension }.filter { it != "generic" }.toSet()
    }
}
