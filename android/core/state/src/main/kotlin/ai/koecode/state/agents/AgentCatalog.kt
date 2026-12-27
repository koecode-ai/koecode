// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.agents

import ai.koecode.koewire.AgentsListParams
import ai.koecode.koewire.AgentsListResult
import ai.koecode.koewire.AgentsSettingsParams
import ai.koecode.koewire.AgentsSettingsResult
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.EngineState
import ai.koecode.state.HeldList

/**
 * The engine's agent catalogue (`agents.list`): one per engine, held once «Nueva sesión» asks for it, replaced
 * whole by each `agents.changed` and loaded again with the sessions after a reconnection.
 */
data object AgentCatalogRef : HeldList<AgentsListParams, AgentsListResult> {
    override val method get() = RpcMethods.AgentsList
    override val params get() = AgentsListParams()

    override fun applyTo(state: EngineState, result: AgentsListResult, asOfSeq: Long) = state.withAgentCatalog(result.agents)
}

/**
 * The engine's agent settings (`agents.settings`): one per engine, held once «Nueva sesión» or Settings › Agentes asks
 * for them, replaced whole by each `agents.settings_changed` and loaded again with the sessions after a reconnection.
 */
data object AgentSettingsRef : HeldList<AgentsSettingsParams, AgentsSettingsResult> {
    override val method get() = RpcMethods.AgentsSettings
    override val params get() = AgentsSettingsParams()

    override fun applyTo(state: EngineState, result: AgentsSettingsResult, asOfSeq: Long) = state.withAgentSettings(result.settings)
}
