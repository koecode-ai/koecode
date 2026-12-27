// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.koe

import ai.koecode.android.feature.sessions.AgentIcon
import ai.koecode.koewire.KoeAgentOption
import ai.koecode.koewire.KoeAgentState
import ai.koecode.state.koe.KoeAgentChoice

/*
 * Settings › Koe, as pure functions of the engine's Koe state (`koe.agent`): what the page shows and what
 * each control sends. Nothing here is kept on the device: every value is the engine's.
 */

// --- The agent -----------------------------------------------------------------------------------------

/** One agent of the «Agente de Koe» picker, as the engine lists it: only those it gives as able to run Koe. */
data class KoeAgentRow(
    val id: String,
    /** The catalogue's name, never translated. */
    val name: String,
    val icon: AgentIcon,
    val state: KoeAgentState,
) {
    /** Only the agents the engine marks available may be chosen; the rest show with their state. */
    val choosable: Boolean get() = state == KoeAgentState.Available

    companion object {
        fun of(option: KoeAgentOption) = KoeAgentRow(option.agent, option.name, AgentIcon.of(option.agent), option.state)
    }
}

/** The «Agente de Koe» field: the agent Koe runs on (or none yet), its state, and the engine's list. */
data class KoeAgentField(
    /** Koe's agent; null while none is saved. */
    val current: KoeAgentRow?,
    val rows: List<KoeAgentRow>,
) {
    /** Koe's agent cannot run Koe now: the page says Koe does not start until it is fixed or another is chosen. */
    val blocked: Boolean get() = current != null && current.state != KoeAgentState.Available

    companion object {
        /**
         * The field of [choice], showing [shown] as Koe's agent (the one in flight or just answered). The list is the
         * engine's, in its order, with nothing filtered or added. The agent saved shows the state the engine gives it for
         * Koe; one the list does not name shows by its id.
         */
        fun of(choice: KoeAgentChoice, shown: String? = choice.agent): KoeAgentField {
            val rows = choice.agents.map(KoeAgentRow::of)
            val current = shown?.let { id ->
                val listed = rows.firstOrNull { it.id == id }
                val state = (if (id == choice.agent) choice.state else null) ?: listed?.state ?: KoeAgentState.Available
                KoeAgentRow(id, listed?.name ?: id, AgentIcon.of(id), state)
            }
            return KoeAgentField(current, rows)
        }
    }
}
