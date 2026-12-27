// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.plans

import ai.koecode.koewire.EnginePowerParams
import ai.koecode.koewire.EnginePowerResult
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.EngineState
import ai.koecode.state.HeldList

/**
 * Whether the engine's computer runs on battery (`engine.power`): one per engine, held once the view of a launched plan
 * asks for it, kept by `engine.power_changed` and loaded again with the sessions after a reconnection.
 */
data object EnginePowerRef : HeldList<EnginePowerParams, EnginePowerResult> {
    override val method get() = RpcMethods.EnginePower
    override val params get() = EnginePowerParams()

    override fun applyTo(state: EngineState, result: EnginePowerResult, asOfSeq: Long) = state.copy(onBattery = result.onBattery)
}
