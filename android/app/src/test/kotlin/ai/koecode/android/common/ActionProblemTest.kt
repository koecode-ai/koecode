// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.common

import ai.koecode.android.text.AppStrings
import ai.koecode.connection.CallException
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult
import org.junit.Assert.assertEquals
import org.junit.Test

/** A refused call's snackbar: what the engine said, in the app's language when it knows the code. */
class ActionProblemTest {
    private fun refused(detail: Text) =
        ActionResult.Failed(CallException.Remote("plan.start", RpcError(RpcErrorCode.Unavailable, "refused", detail = detail))).problem

    @Test
    fun `a refusal of a code the app does not know shows the engine's English, as any refusal`() {
        val detail = Text(code = "pro_plans_required", text = "Starting a plan needs KoeCode Pro")
        val problem = refused(detail)
        assertEquals(ActionProblem.Failed(EngineRefusal.Detail(detail)), problem)
        assertEquals(detail.text, problem!!.shown(AppStrings.english, AppStrings.englishString))
    }
}
