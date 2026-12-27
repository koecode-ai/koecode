// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.koe

import ai.koecode.koewire.Decision
import ai.koecode.koewire.DecisionListParams
import ai.koecode.koewire.DecisionListResult
import ai.koecode.koewire.DecisionStatus
import ai.koecode.koewire.DecisionUrgency
import ai.koecode.koewire.KoeAgentOption
import ai.koecode.koewire.KoeAgentParams
import ai.koecode.koewire.KoeAgentResult
import ai.koecode.koewire.KoeAgentState
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.EngineState
import ai.koecode.state.HeldList
import ai.koecode.state.SeqList

/**
 * What the app knows of an engine's Koe beyond its session: its agent and the open items of its inbox.
 * Settings › Koe, Koe's menu and the inbox all read this one state, so a change from any side
 * (this device, another client, Koe itself) shows the same everywhere. Each part is a [HeldList] the store loads on
 * every connection ([ai.koecode.state.STANDING_LISTS]) and the engine's events keep current.
 */
data class KoeState(
    /** Koe's agent and the agents that could run it (`koe.agent`); null until loaded. */
    val agent: KoeAgentChoice? = null,
    /** The open inbox items (`decision.list`, then `decision.*`); null until loaded. */
    val inbox: DecisionInbox? = null,
)

/**
 * Koe's agent and the agents the engine lists for it, each with its state here (`koe.agent`). A change of Koe's
 * agent reaches the clients as Koe's session changing its agent, without the list: [stale] asks the store to read it
 * again ([EngineState.staleLists]).
 */
data class KoeAgentChoice(
    /** The catalogue id of Koe's agent; null while none is saved (no Koe on this engine yet). */
    val agent: String?,
    /** The state of [agent]: other than available, Koe does not start until the user fixes it or picks another. */
    val state: KoeAgentState?,
    /** The agents that could run Koe, in the catalogue's order: the only ones a picker shows. */
    val agents: List<KoeAgentOption>,
    /** Koe's session changed its agent since this was read: `koe.agent` is read again. */
    val stale: Boolean = false,
) {
    companion object {
        fun of(result: KoeAgentResult) = KoeAgentChoice(result.agent, result.state, result.agents)
    }
}

/** The open items of Koe's inbox, blocking first and then the oldest, and «Pause Koe» ([paused]), as of [seq]. */
data class DecisionInbox(
    val decisions: List<Decision>,
    override val seq: Long,
    /** «Pause Koe» is on (`koe_paused`, then `decision.paused`). */
    val paused: Boolean = false,
) : SeqList {
    /** `decision.upsert`: the item as it is now; one answered, resolved or withdrawn leaves the inbox at once. */
    fun upsert(decision: Decision): DecisionInbox {
        val others = decisions.filter { it.id != decision.id }
        return copy(decisions = if (decision.status == DecisionStatus.Open) (others + decision).sortedWith(INBOX_ORDER) else others)
    }

    /** `decision.removed`. */
    fun remove(decisionId: String): DecisionInbox = copy(decisions = decisions.filter { it.id != decisionId })

    companion object {
        /** The engine's order of open items: blocking first, then the oldest. */
        val INBOX_ORDER: Comparator<Decision> =
            compareBy<Decision> { it.urgency != DecisionUrgency.Blocking }.thenBy { it.createdAt }

        fun of(result: DecisionListResult, asOfSeq: Long) = DecisionInbox(
            decisions = result.decisions.filter { it.status == DecisionStatus.Open }.sortedWith(INBOX_ORDER),
            seq = asOfSeq,
            paused = result.koePaused,
        )
    }
}

/** Koe's agent of an engine (`koe.agent`), read again when Koe's session changes its agent. */
data object KoeAgentRef : HeldList<KoeAgentParams, KoeAgentResult> {
    override val method get() = RpcMethods.KoeAgent
    override val params get() = KoeAgentParams()

    override fun applyTo(state: EngineState, result: KoeAgentResult, asOfSeq: Long) =
        state.withKoe { it.copy(agent = KoeAgentChoice.of(result)) }
}

/** Koe's inbox of an engine (`decision.list`, open items only), kept by `decision.upsert`, `.removed` and `.paused`. */
data object DecisionInboxRef : HeldList<DecisionListParams, DecisionListResult> {
    override val method get() = RpcMethods.DecisionList
    override val params get() = DecisionListParams()

    override fun applyTo(state: EngineState, result: DecisionListResult, asOfSeq: Long) =
        state.withKoe { it.copy(inbox = DecisionInbox.of(result, asOfSeq)) }
}
