// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.agents

import ai.koecode.koewire.AgentsStartingParams
import ai.koecode.koewire.AgentsStartingResult
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.EngineState
import ai.koecode.state.HeldList

/**
 * The agent a new session starts on when nobody chose one, as the engine says it (`agents.starting`): it decides it
 * with the rule it creates the session with, so no app works it out. [stale]: something that decides it changed since,
 * and the store reads it again ([EngineState.staleLists]).
 */
data class StartingAgents(val said: AgentsStartingResult, val stale: Boolean = false) {
    /** The catalogue id of the agent of a session in [projectId]; null when none can run. */
    fun agentIn(projectId: String): String? = said.projects.firstOrNull { it.projectId == projectId }.let { if (it == null) said.agent else it.agent }
}

/** [StartingAgents]: one per engine, held once «Nueva sesión» asks for it. */
data object StartingAgentsRef : HeldList<AgentsStartingParams, AgentsStartingResult> {
    override val method get() = RpcMethods.AgentsStarting
    override val params get() = AgentsStartingParams()

    override fun applyTo(state: EngineState, result: AgentsStartingResult, asOfSeq: Long) = state.copy(startingAgents = StartingAgents(result))
}
