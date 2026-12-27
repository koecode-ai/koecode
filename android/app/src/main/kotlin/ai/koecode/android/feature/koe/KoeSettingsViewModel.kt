// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.koe

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.problem
import ai.koecode.android.feature.common.ActionViewModel
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.koewire.KoeUpdateAgentParams
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineView
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

/** Koe's agent on the page. */
sealed interface KoeAgentSection {
    data object Offline : KoeAgentSection

    data object Loading : KoeAgentSection

    data class Ready(val field: KoeAgentField) : KoeAgentSection
}

data class KoeSettingsScreenState(
    val engineId: String?,
    val agent: KoeAgentSection,
    val online: Boolean,
)

/**
 * The selected engine's Koe agent in Settings › Agents › Defaults.
 *
 * A control shows its new value while its write is in flight, then the engine's answer until the engine's own event
 * moves the held value on; one the engine refuses or that fails goes back to the engine's value, with its reason in
 * [problem].
 */
class KoeSettingsViewModel(
    private val client: StateFlow<ClientState>,
    private val calls: EngineCalls,
    engineId: String? = null,
) : ActionViewModel() {

    private val chosen = MutableStateFlow(engineId)

    private val agentShown = MutableStateFlow(Shown<String, String>())


    private val _confirming = MutableStateFlow<KoeAgentRow?>(null)

    /** The agent the user picked, while «¿Pasar a Koe a …?» asks to confirm. */
    val confirming: StateFlow<KoeAgentRow?> = _confirming.asStateFlow()

    private val _problem = MutableStateFlow<ActionProblem?>(null)

    /** Why the last change was not done, until [dismissProblem]. */
    val problem = _problem.asStateFlow()

    private var sequence = 0

    val state: StateFlow<KoeSettingsScreenState> =
        combine(client, chosen, agentShown) { state, id, agent -> screenOf(state, engineOf(state, id), agent) }
            .stateIn(
                viewModelScope,
                SharingStarted.Eagerly,
                screenOf(client.value, engineOf(client.value, chosen.value), agentShown.value),
            )

    /** Another engine: its own agent. */
    fun selectEngine(id: String) {
        if (id == chosen.value) return
        chosen.value = id
        agentShown.value = Shown()
        _confirming.value = null
        _problem.value = null
    }

    fun dismissProblem() {
        _problem.value = null
    }

    // --- The agent -----------------------------------------------------------------------------------

    /** The user picked agent [id]: it asks to confirm, unless it cannot be chosen or is Koe's agent already. */
    fun pickAgent(id: String) {
        val section = agentSection()?.takeIf { state.value.online } ?: return
        val row = section.field.rows.firstOrNull { it.id == id } ?: return
        if (!row.choosable || row.id == section.field.current?.id) return
        _confirming.value = row
    }

    /** «Cancelar»: nothing is sent. */
    fun cancelAgent() {
        _confirming.value = null
    }

    /** «Cambiar de agente»: one `koe.update_agent` with the agent picked. */
    fun confirmAgent() {
        val row = _confirming.value ?: return
        _confirming.value = null
        val id = currentEngine() ?: return
        if (agentSection() == null || !state.value.online) return
        val over = client.value.engine(id)?.state?.koe?.agent?.agent
        val write = ++sequence
        agentShown.value = Shown(pending = row.id, write = write)
        _problem.value = null
        viewModelScope.launch {
            val result = calls.request(id, RpcMethods.KoeUpdateAgent, KoeUpdateAgentParams(agent = row.id))
            if (currentEngine() != id || agentShown.value.write != write) return@launch
            agentShown.value = if (result is ActionResult.Done) Shown(answer = result.value.agent, over = over) else Shown()
            _problem.value = result.problem
        }
    }

    // --- Inner ---------------------------------------------------------------------------------------

    private fun currentEngine(): String? = engineOf(client.value, chosen.value)

    private fun agentSection(): KoeAgentSection.Ready? =
        state.value.agent as? KoeAgentSection.Ready

    private fun screenOf(state: ClientState, id: String?, agent: Shown<String, String>): KoeSettingsScreenState {
        val engine = id?.let(state::engine) ?: return KoeSettingsScreenState(null, KoeAgentSection.Offline, false)
        return KoeSettingsScreenState(id, agentSection(engine, agent), engine.isConnected)
    }

    private fun agentSection(engine: EngineView, shown: Shown<String, String>): KoeAgentSection {
        val held = engine.state.koe.agent
        if (held == null) return if (engine.isConnected) KoeAgentSection.Loading else KoeAgentSection.Offline
        return KoeAgentSection.Ready(KoeAgentField.of(held, shown.over(held.agent) ?: held.agent))
    }

    /**
     * What a control shows over the engine's held value [H]: [pending] while write [write] is in flight, then [answer],
     * the engine's answer, for as long as the held value is still the one it was sent over ([over]).
     */
    private data class Shown<V, H>(val pending: V? = null, val write: Int? = null, val answer: V? = null, val over: H? = null) {
        fun over(held: H?): V? = pending ?: answer?.takeIf { held == over }
    }

    private companion object {
        /** The engine [id] when paired, else the first connected one, else the first. */
        fun engineOf(state: ClientState, id: String?): String? {
            if (id != null) return state.engine(id)?.engineId
            val engines = state.engines
            return (engines.firstOrNull { it.isConnected } ?: engines.firstOrNull())?.engineId
        }
    }
}
