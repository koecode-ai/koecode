// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.settings

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.problem
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.notifications.AlertSwitch
import ai.koecode.android.notifications.AlertSwitches
import ai.koecode.koewire.AlertSettings
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ClientState
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

/** Why the four switches cannot be changed now: a line under them says it. */
enum class SwitchesLocked {
    /** No engine connected. */
    NoEngine,

    /** The engine's switches are still loading. */
    Loading,
}

/** The alert switches as Settings › Notificaciones shows them. */
data class NotificationSwitches(
    val needsYou: Boolean,
    val planFinished: Boolean,
    val koeMessage: Boolean,
    val turnEnded: Boolean,
    /** Null: they can be changed. */
    val locked: SwitchesLocked?,
) {
    val enabled: Boolean get() = locked == null

    fun valueOf(switch: AlertSwitch): Boolean = when (switch) {
        AlertSwitch.NeedsYou -> needsYou
        AlertSwitch.PlanFinished -> planFinished
        AlertSwitch.KoeMessage -> koeMessage
        AlertSwitch.TurnEnded -> turnEnded
    }

    companion object {
        val DEFAULT = AlertSettings(needsYou = true, planFinished = true, koeMessage = true, turnEnded = false)

        /**
         * What the screen shows of [state], with [pending] (a change of the user's still on its way) over the engines'
         * values. The values are those of the last change among the engines connected (the same the app brings to all,
         * [ai.koecode.android.notifications.AlertSettingsSync]); with none connected, the last ones known of any engine.
         */
        fun of(state: ClientState, pending: Map<AlertSwitch, Boolean> = emptyMap()): NotificationSwitches {
            val connected = AlertSwitches.engines(state)
            val held = connected.mapNotNull { it.state.alerts.settings }
            val known = held.ifEmpty { state.engines.mapNotNull { it.state.alerts.settings } }.ifEmpty { listOf(DEFAULT) }
            val locked = when {
                held.isNotEmpty() -> null
                connected.isNotEmpty() -> SwitchesLocked.Loading
                else -> SwitchesLocked.NoEngine
            }
            fun value(switch: AlertSwitch) = pending[switch] ?: AlertSwitches.winner(switch, known)!!.on
            return NotificationSwitches(
                value(AlertSwitch.NeedsYou), value(AlertSwitch.PlanFinished), value(AlertSwitch.KoeMessage),
                value(AlertSwitch.TurnEnded), locked,
            )
        }
    }
}

/**
 * The engine's four switches of alerts in Settings › Notificaciones. They are the engine's, for every device alike: the
 * app keeps nothing of them. A change goes to every engine connected (`alert.update_settings` with the time the user
 * made it, so that with several engines the last change wins), shows at once and stays until the engines say the same;
 * one an engine refuses goes back, with its reason in [problem].
 */
class NotificationSwitchesViewModel(
    private val client: StateFlow<ClientState>,
    private val calls: EngineCalls,
    private val clock: () -> Long = System::currentTimeMillis,
) : ViewModel() {

    private val pending = MutableStateFlow<Map<AlertSwitch, Boolean>>(emptyMap())

    private val _problem = MutableStateFlow<ActionProblem?>(null)

    /** Why the last change was not done, until [dismissProblem]. */
    val problem: StateFlow<ActionProblem?> = _problem.asStateFlow()

    val state: StateFlow<NotificationSwitches> = combine(client, pending, NotificationSwitches::of)
        .stateIn(viewModelScope, SharingStarted.Eagerly, NotificationSwitches.of(client.value))

    init {
        // A change shown ahead of the engines stays until they hold it.
        viewModelScope.launch {
            client.collect { state ->
                val now = NotificationSwitches.of(state)
                pending.value = pending.value.filterNot { (switch, on) -> now.valueOf(switch) == on }
            }
        }
    }

    /** The user turned [switch] [on]: sent to every engine connected. */
    fun set(switch: AlertSwitch, on: Boolean) {
        if (!state.value.enabled || state.value.valueOf(switch) == on) return
        val engines = AlertSwitches.engines(client.value).map { it.engineId }
        if (engines.isEmpty()) return
        val params = switch.update(on, clock())
        pending.value = pending.value + (switch to on)
        _problem.value = null
        viewModelScope.launch {
            val results = engines.map { id -> async { calls.request(id, RpcMethods.AlertUpdateSettings, params) } }.awaitAll()
            val problem = results.firstNotNullOfOrNull { it.problem } ?: return@launch
            if (pending.value[switch] == on) pending.value = pending.value - switch
            _problem.value = problem
        }
    }

    fun dismissProblem() {
        _problem.value = null
    }
}
