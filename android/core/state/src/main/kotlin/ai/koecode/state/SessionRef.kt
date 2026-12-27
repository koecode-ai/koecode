// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

/** A session is always named together with its engine: several engines are connected at once. */
data class SessionRef(
    val engineId: String,
    val sessionId: String,
)
