// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.problem
import ai.koecode.android.common.refusal
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.state.ActionResult

/** Why an editor did not save, as it says it; the text stays in the editor. */
sealed interface SaveError {
    /** The editor's own refusal, the code given to [of]: a taken slug, a path outside the project. */
    data object Refused : SaveError

    /** `not_found`: what was edited (or its folder, project or session) no longer exists. */
    data object Gone : SaveError

    /** Anything else: not connected, not offered, or refused. */
    data class Other(val problem: ActionProblem) : SaveError

    companion object {
        /** What went wrong with [result], [refusedBy] being the editor's own refusal; null when it was done. */
        fun of(result: ActionResult<*>, refusedBy: RpcErrorCode): SaveError? {
            val problem = result.problem ?: return null
            return when (result.refusal?.code) {
                refusedBy -> Refused
                RpcErrorCode.NotFound -> Gone
                else -> Other(problem)
            }
        }
    }
}
