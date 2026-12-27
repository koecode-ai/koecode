// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.agents

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.problem
import ai.koecode.android.feature.common.ActionViewModel
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.common.HeldListLoader
import ai.koecode.android.feature.common.SettingsEngine
import ai.koecode.koewire.AgentSettings
import ai.koecode.koewire.AgentsRemoveParams
import ai.koecode.koewire.AgentsUpdateSettingsParams
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineView
import ai.koecode.state.HeldList
import ai.koecode.state.agents.AgentCatalogRef
import ai.koecode.state.agents.AgentSettingsRef
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** What Settings › Agentes shows for the engine chosen. */
sealed interface AgentsContent {
    /** No engine paired. */
    data object NoEngine : AgentsContent

    /** The engine is not connected and nothing was ever read from it. */
    data object Offline : AgentsContent

    data object Loading : AgentsContent

    /** The catalogue or the settings could not be read: «Reintentar». */
    data object Failed : AgentsContent

    /**
     * The engine's agents. [online] false: the last read, offline and
     * read only.
     */
    data class Ready(
        val catalog: List<CatalogAgent>,
        val settings: AgentSettings,
        val page: AgentsPage,
        val sessionChoices: List<AgentEntry>,
        val planChoices: List<AgentEntry>,
        val online: Boolean,
    ) : AgentsContent
}

/** The «Añadir agente» form while it is open: [sending] keeps it from sending twice; [problem], the engine's refusal. */
data class AddAgentForm(val sending: Boolean = false, val problem: ActionProblem? = null)

/** The screen: the engines to choose from, the one chosen and what it shows. */
data class AgentsScreenState(
    val engines: List<SettingsEngine>,
    val engineId: String?,
    val content: AgentsContent,
) {
    /** The engine picker shows only with more than one engine paired. */
    val showsEnginePicker: Boolean get() = engines.size > 1
    val engineName: String get() = engines.firstOrNull { it.id == engineId }?.name.orEmpty()
}

/**
 * Settings › Agentes: the agent catalogue (`agents.list`) and the agent settings (`agents.settings`) of the engine
 * chosen, held in its state and kept by `agents.changed` and `agents.settings_changed`. Every change goes to the engine (`agents.update_settings`, `agents.add`, `agents.remove`): nothing of this
 * is kept on the device but the engine chosen, which the screen keeps.
 *
 * A control shows its new value while its write is in flight, the last write of a control wins, and one the engine
 * refuses goes back to the engine's value with the reason in [problem].
 */
@OptIn(ExperimentalCoroutinesApi::class)
class AgentSettingsViewModel(
    private val client: StateFlow<ClientState>,
    private val calls: EngineCalls,
    engineId: String? = null,
    private val savedEngine: suspend () -> String? = { null },
    private val rememberEngine: suspend (String) -> Unit = {},
) : ActionViewModel() {

    private val chosen = MutableStateFlow(engineId ?: engineOf(client.value, null))

    private val _added = MutableStateFlow<String?>(null)
    val added = _added.asStateFlow()
    fun dismissAdded() { _added.value = null }

    private val _unchanged = MutableStateFlow(false)
    val unchanged = _unchanged.asStateFlow()
    private var search: kotlinx.coroutines.Job? = null

    /** The value each control shows while its write is in flight. */
    private val pending = MutableStateFlow<Map<SettingKey, AgentChangeOrCommon>>(emptyMap())

    /** The settings the last write answered, shown until the engine's held settings move on from [Answer.over]. */
    private val answer = MutableStateFlow<Answer?>(null)

    private val failedLists = MutableStateFlow<Set<HeldList<*, *>>>(emptySet())

    private val _problem = MutableStateFlow<ActionProblem?>(null)

    /** Why the last change, search or removal failed, until [dismissProblem]. */
    val problem: StateFlow<ActionProblem?> = _problem.asStateFlow()

    private val _addForm = MutableStateFlow<AddAgentForm?>(null)

    /** «Añadir agente», while open. */
    val addForm: StateFlow<AddAgentForm?> = _addForm.asStateFlow()

    private val _rechecking = MutableStateFlow(false)

    /** A catalogue refresh is in flight. */
    val rechecking: StateFlow<Boolean> = _rechecking.asStateFlow()

    private val writes = mutableMapOf<SettingKey, Int>()
    private var sequence = 0
    private val loaders = mutableMapOf<String, HeldListLoader>()

    val state: StateFlow<AgentsScreenState> =
        combine(client, chosen, pending, answer, failedLists) { state, id, inFlight, last, failed ->
            screenOf(state, engineOf(state, id), inFlight, last, failed)
        }.stateIn(viewModelScope, SharingStarted.Eagerly, screenOf(client.value, currentEngine(), emptyMap(), null, emptySet()))

    init {
        if (engineId == null) viewModelScope.launch {
            val saved = savedEngine()
            if (saved != null && sequence == 0) chosen.value = saved
        }
        viewModelScope.launch {
            chosenEngine().collect { id ->
                if (id != null) {
                    if (chosen.value == null) chosen.value = id
                    loader(id)
                }
            }
        }
    }

    // --- The engine ----------------------------------------------------------------------------------

    /** Another engine: its catalogue, its default agent and its settings. */
    fun selectEngine(id: String) {
        if (id == currentEngine()) return
        sequence++
        search?.cancel()
        dismissAdded()
        _unchanged.value = false
        _rechecking.value = false
        pending.value = emptyMap()
        answer.value = null
        writes.clear()
        _problem.value = null
        _addForm.value = null
        failedLists.value = emptySet()
        chosen.value = id
        viewModelScope.launch { rememberEngine(id) }
    }

    fun dismissProblem() {
        _problem.value = null
    }

    /** «Reintentar» after the catalogue or the settings could not be read. */
    fun retry() {
        val id = currentEngine() ?: return
        failedLists.value.forEach { loader(id).retry(it) }
    }

    // --- Writes --------------------------------------------------------------------------------------

    /** Changes one value of agent [agentId]. */
    fun change(agentId: String, change: AgentChange) =
        write(SettingKey(change.field, agentId), AgentChangeOrCommon.Agent(agentId, change), change.params(agentId))

    /** Changes a common value. */
    fun change(change: CommonChange) = write(SettingKey(change.field), AgentChangeOrCommon.Common(change), change.params())

    private fun write(key: SettingKey, value: AgentChangeOrCommon, params: AgentsUpdateSettingsParams) {
        val id = currentEngine() ?: return
        val held = client.value.engine(id)?.state?.agentSettings
        val write = ++sequence
        writes[key] = write
        pending.update { it + (key to value) }
        _problem.value = null
        viewModelScope.launch {
            val result = calls.request(id, RpcMethods.AgentsUpdateSettings, params)
            // Another engine was chosen meanwhile, or a later write of the same control wins.
            if (currentEngine() != id || writes[key] != write) return@launch
            writes -= key
            pending.update { it - key }
            if (result is ActionResult.Done) answer.value = Answer(result.value.settings, held) else _problem.value = result.problem
        }
    }

    // --- The catalogue -------------------------------------------------------------------------------

    /** Refresh the held catalogue to show new installations. */
    fun recheck() {
        val id = currentEngine() ?: return
        if (_rechecking.value) return
        val before = availableIds(id)
        search?.cancel()
        _unchanged.value = false
        _rechecking.value = true
        search = viewModelScope.launch {
            val result = calls.loadList(id, AgentCatalogRef)
            _rechecking.value = false
            if (currentEngine() != id) return@launch
            result.problem?.let { _problem.value = it }
            if (result is ActionResult.Done && before.containsAll(availableIds(id))) {
                _unchanged.value = true
                delay(2500)
                _unchanged.value = false
            }
        }
    }

    private fun availableIds(id: String) = AgentsPage.of(client.value.engine(id)?.state?.agentCatalog, null)
        .detected.mapTo(mutableSetOf()) { it.id }

    fun openAddAgent() {
        if ((state.value.content as? AgentsContent.Ready)?.online != true) return
        _addForm.value = AddAgentForm()
    }

    fun closeAddAgent() {
        _addForm.value = null
    }

    /**
     * «Añadir»: `agents.add` with [name] and [line] split into the command and its arguments. Nothing is sent while either
     * is empty or one is in flight. The form closes when the engine took it (its `agents.changed` lists the agent), and
     * otherwise stays with what was written and the engine's reason.
     */
    fun addAgent(name: String, line: String) {
        val id = currentEngine() ?: return
        val form = _addForm.value ?: return
        if (form.sending || (state.value.content as? AgentsContent.Ready)?.online != true) return
        val params = addAgentParams(name, line) ?: return
        val request = form.copy(sending = true, problem = null)
        _addForm.value = request
        viewModelScope.launch {
            val result = calls.request(id, RpcMethods.AgentsAdd, params)
            if (currentEngine() != id || _addForm.value !== request) return@launch
            if (result is ActionResult.Done) {
                _addForm.value = null
                _added.value = result.value.agent.name
            } else {
                _addForm.value = form.copy(sending = false, problem = result.problem)
            }
        }
    }

    /** The catalogue event removes the row on all devices. */
    fun removeAgent(agentId: String) {
        val id = currentEngine() ?: return
        viewModelScope.launch {
            val result = calls.request(id, RpcMethods.AgentsRemove, AgentsRemoveParams(id = agentId))
            if (currentEngine() == id) result.problem?.let { _problem.value = it }
        }
    }

    // --- Inner ---------------------------------------------------------------------------------------

    private fun chosenEngine() = combine(client, chosen) { state, id -> engineOf(state, id) }

    private fun currentEngine(): String? = engineOf(client.value, chosen.value)

    private fun loader(id: String): HeldListLoader = loaders.getOrPut(id) {
        HeldListLoader(client, id, viewModelScope, calls::loadList).also { loader ->
            loader.followAll(chosenEngine().map { if (it == id) LISTS else emptyList() })
            viewModelScope.launch { loader.failed.collect { failed -> if (currentEngine() == id) failedLists.value = failed } }
        }
    }

    private fun screenOf(
        state: ClientState,
        id: String?,
        inFlight: Map<SettingKey, AgentChangeOrCommon>,
        last: Answer?,
        failed: Set<HeldList<*, *>>,
    ): AgentsScreenState {
        val engines = state.engines.map { SettingsEngine(it.engineId, it.name, it.isConnected) }
        val engine = id?.let(state::engine) ?: return AgentsScreenState(engines, null, AgentsContent.NoEngine)
        return AgentsScreenState(engines, id, contentOf(engine, inFlight, last, failed))
    }

    private fun contentOf(
        engine: EngineView,
        inFlight: Map<SettingKey, AgentChangeOrCommon>,
        last: Answer?,
        failed: Set<HeldList<*, *>>,
    ): AgentsContent {
        val catalog = engine.state.agentCatalog
        val held = engine.state.agentSettings
        if (catalog == null || held == null) {
            return when {
                !engine.isConnected -> AgentsContent.Offline
                failed.isNotEmpty() -> AgentsContent.Failed
                else -> AgentsContent.Loading
            }
        }
        val engineSettings = last?.takeIf { it.over == held }?.settings ?: held
        val settings = inFlight.values.fold(engineSettings) { shown, value -> value.applyTo(shown) }
        return AgentsContent.Ready(
            catalog = catalog,
            settings = settings,
            page = AgentsPage.of(catalog, settings),
            sessionChoices = sessionAgentChoices(catalog, settings),
            planChoices = planAgentChoices(catalog, settings),
            online = engine.isConnected,
        )
    }

    private data class Answer(val settings: AgentSettings, val over: AgentSettings?)

    private companion object {
        val LISTS: List<HeldList<*, *>> = listOf(AgentCatalogRef, AgentSettingsRef)

        /** The engine [id] when paired, else the first connected one, else the first. */
        fun engineOf(state: ClientState, id: String?): String? {
            state.engine(id ?: "")?.let { return it.engineId }
            val engines = state.engines
            return (engines.firstOrNull { it.isConnected } ?: engines.firstOrNull())?.engineId
        }
    }
}

/** A write in flight, applied over the engine's settings so its control shows the new value until the answer. */
sealed interface AgentChangeOrCommon {
    fun applyTo(settings: AgentSettings): AgentSettings

    data class Agent(val agentId: String, val change: AgentChange) : AgentChangeOrCommon {
        override fun applyTo(settings: AgentSettings) = settings.copy(
            agents = settings.agents.map { config ->
                if (config.id != agentId) {
                    config
                } else {
                    when (change) {
                        is AgentChange.Mode -> config.copy(permissionMode = change.mode)
                        is AgentChange.Model -> config.copy(model = change.model)
                        is AgentChange.Effort -> config.copy(effort = change.effort, effectiveEffort = change.effort)
                        is AgentChange.NewSession -> config.copy(newSession = change.shown)
                        is AgentChange.Plans -> config.copy(plans = change.allowed)
                    }
                }
            },
        )
    }

    data class Common(val change: CommonChange) : AgentChangeOrCommon {
        override fun applyTo(settings: AgentSettings) = when (change) {
            is CommonChange.SessionAgent -> settings.copy(sessionAgent = change.id)
            is CommonChange.PlanAgent -> settings.copy(planAgent = change.id)
            is CommonChange.RestoreSessions -> settings.copy(restoreSessions = change.on)
            is CommonChange.StartOnUse -> settings.copy(startOnUse = change.on)
            is CommonChange.CoAuthorship -> settings.copy(coAuthorship = change.kept)
        }
    }
}
