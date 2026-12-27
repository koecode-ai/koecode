// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.common

import ai.koecode.android.R
import ai.koecode.android.text.EngineTextRenderer
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.connection.CallException
import ai.koecode.koewire.RpcError
import ai.koecode.state.ActionResult
import android.content.res.Resources

/** Why a user action was not done, for its snackbar. */
sealed interface ActionProblem {
    /** The host does not take it: nothing was sent. */
    data object Unavailable : ActionProblem

    /** The engine is not connected: nothing was sent. */
    data object NotConnected : ActionProblem

    /** The host refused it ([refusal]: what the engine said, when it said something), or did not answer. */
    data class Failed(val refusal: EngineRefusal? = null) : ActionProblem
}

/** The snackbar text of an action that was not done: the engine's reason when it gave one. */
fun Resources.problemText(problem: ActionProblem): String = problem.shown(engineTextRenderer(), ::getString)

internal fun ActionProblem.shown(texts: EngineTextRenderer, string: (Int) -> String): String = when (this) {
    ActionProblem.Unavailable -> string(R.string.organization_action_unavailable)
    ActionProblem.NotConnected -> string(R.string.engine_action_not_connected)
    is ActionProblem.Failed -> refusal?.shown(texts) ?: string(R.string.session_action_failed)
}

/** What went wrong with an action; null when it was done. */
val ActionResult<*>.problem: ActionProblem?
    get() = when (this) {
        is ActionResult.Done -> null
        ActionResult.Unavailable -> ActionProblem.Unavailable
        ActionResult.NotConnected -> ActionProblem.NotConnected
        is ActionResult.Failed -> ActionProblem.Failed(engineRefusal)
    }

/** The engine's refusal of the call (`CallException.Remote`); null when it was done or did not reach it. */
val ActionResult<*>.refusal: RpcError?
    get() = ((this as? ActionResult.Failed)?.error as? CallException.Remote)?.error
