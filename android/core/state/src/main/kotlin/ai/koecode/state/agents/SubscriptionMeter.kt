// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.agents

import ai.koecode.koewire.AgentsSubscriptionUsageParams
import ai.koecode.koewire.AgentsSubscriptionUsageResult
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SubscriptionUsage
import ai.koecode.koewire.SubscriptionWarning
import ai.koecode.koewire.UsageWindow
import ai.koecode.state.EngineState
import ai.koecode.state.HeldList

/**
 * The use of the agents' subscriptions on an engine (`agents.subscription_usage`):
 * each agent that has some window, by catalogue id, as the engine published it (its windows, the account they are of
 * and when the engine last asked the agent), and the last warning the engine raised for each agent.
 * `agents.subscription_usage_changed` replaces one agent's whole entry (none left: the agent goes), and
 * `agents.subscription_warning` keeps its warning. A load replaces the entries whole and keeps the warnings: one may
 * have arrived before it, and the windows decide whether it still applies ([warningFor]). What was warned of belongs
 * to an account: an agent published with no window (the engine publishes so when the account changes, and when the
 * windows reset) or with another account than the one held loses its warning, so that a window of the new account
 * with the same id and reset never shows the old account's warning.
 */
data class SubscriptionMeter(
    val agents: Map<String, SubscriptionUsage> = emptyMap(),
    val warnings: Map<String, SubscriptionWarning> = emptyMap(),
) {
    /** [agentId]'s entry: its windows, their account and when they were checked; null when it has no window. */
    fun of(agentId: String): SubscriptionUsage? = agents[agentId]

    /** The windows of [agentId], in the agent's order; empty when it has none. */
    fun windows(agentId: String): List<UsageWindow> = agents[agentId]?.windows.orEmpty()

    /**
     * The engine's last warning for [agentId] while it still applies: its window is still published for the same period
     * (same id and `resets_at`). Null once the window reset or went.
     */
    fun warningFor(agentId: String): SubscriptionWarning? {
        val warning = warnings[agentId] ?: return null
        return warning.takeIf { windows(agentId).any { it.id == warning.window.id && it.resetsAt == warning.window.resetsAt } }
    }

    /** The result of `agents.subscription_usage`: every agent with some window, replacing the ones held. */
    fun loaded(usage: List<SubscriptionUsage>): SubscriptionMeter =
        copy(
            agents = usage.filter { it.windows.isNotEmpty() }.associateByTo(LinkedHashMap()) { it.agentId },
            warnings = usage.fold(warnings) { kept, entry -> if (endsWarning(entry)) kept - entry.agentId else kept },
        )

    /** `agents.subscription_usage_changed`: [change]'s agent as it is now; without any window, it goes. */
    fun changed(change: SubscriptionUsage): SubscriptionMeter {
        val kept = if (endsWarning(change)) warnings - change.agentId else warnings
        val held = if (change.windows.isEmpty()) agents - change.agentId else agents + (change.agentId to change)
        return copy(agents = held, warnings = kept)
    }

    /** [entry] ends its agent's warning: it has no window left, or it is of another account than the one held. */
    private fun endsWarning(entry: SubscriptionUsage): Boolean {
        if (entry.windows.isEmpty()) return true
        val held = agents[entry.agentId] ?: return false
        return held.account?.id != entry.account?.id
    }

    /** `agents.subscription_warning`: the last one of its agent. */
    fun warned(warning: SubscriptionWarning): SubscriptionMeter = copy(warnings = warnings + (warning.agentId to warning))
}

/**
 * The subscription meter of an engine (`agents.subscription_usage`): one of the
 * [ai.koecode.state.STANDING_LISTS], so it loads with the sessions on every connection.
 */
data object SubscriptionUsageRef : HeldList<AgentsSubscriptionUsageParams, AgentsSubscriptionUsageResult> {
    override val method get() = RpcMethods.AgentsSubscriptionUsage
    override val params get() = AgentsSubscriptionUsageParams()

    /**
     * Its parameters when the user opens the meter: the figures the engine has, and the agents asked again (`refresh`).
     * The engine asks at most once every 5 minutes; the new figures arrive as `agents.subscription_usage_changed`. A
     * connection's load does not ask ([params]): the engine asks by itself when it starts and as the account changes.
     */
    val refreshing get() = AgentsSubscriptionUsageParams(refresh = true)

    override fun applyTo(state: EngineState, result: AgentsSubscriptionUsageResult, asOfSeq: Long) =
        state.withSubscription { it.loaded(result.agents) }
}
