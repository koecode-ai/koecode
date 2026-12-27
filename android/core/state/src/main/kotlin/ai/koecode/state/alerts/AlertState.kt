// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.alerts

import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertListParams
import ai.koecode.koewire.AlertListResult
import ai.koecode.koewire.AlertSettings
import ai.koecode.koewire.AlertSettingsParams
import ai.koecode.koewire.AlertSettingsResult
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.WaitingListParams
import ai.koecode.koewire.WaitingListResult
import ai.koecode.state.EngineState
import ai.koecode.state.HeldList

/**
 * What an engine's one alerts piece says, as far as loaded: the alerts in force ([inForce], what the notifications
 * show), «What's waiting for you» ([waiting]) and the user's four switches ([settings]). The app decides none of it:
 * it only keeps what the engine sends (`alert.list`, `waiting.list`, `alert.settings`, then their events).
 */
data class AlertState(
    /** The alerts in force by id, newest first; null until `alert.list` is loaded. */
    val inForce: Map<String, Alert>? = null,
    /** «What's waiting for you», newest first, as the engine orders it; null until `waiting.list` is loaded. */
    val waiting: List<Alert>? = null,
    /** Alert preferences; null until `alert.settings` is loaded. */
    val settings: AlertSettings? = null,
    /**
     * How many times [inForce] was loaded whole (`alert.list`, on connecting and after a resync): a new value tells the
     * notifications that [inForce] is the set to match, not a live change.
     */
    val loads: Int = 0,
) {
    /** `alert.upsert`: the alert as it is now, first (the newest). */
    fun upsert(alert: Alert): AlertState {
        val held = inForce ?: return this
        return copy(inForce = linkedMapOf(alert.id to alert) + (held - alert.id))
    }

    /** `alert.removed`. */
    fun remove(alertId: String): AlertState {
        val held = inForce ?: return this
        return copy(inForce = held - alertId)
    }

    companion object {
        /** The alerts in force of [alerts], newest first, by id. */
        fun inForce(alerts: List<Alert>): Map<String, Alert> =
            alerts.sortedByDescending { it.since }.associateByTo(LinkedHashMap()) { it.id }
    }
}

/** The sessions «What's waiting for you» names, in its order, each once; empty while it is not loaded. */
val AlertState.waitingSessionIds: List<String>
    get() = waiting.orEmpty().mapNotNull { it.sessionId }.distinct()

/** The alerts in force of an engine (`alert.list`), kept by `alert.upsert` and `alert.removed`. */
data object AlertListRef : HeldList<AlertListParams, AlertListResult> {
    override val method get() = RpcMethods.AlertList
    override val params get() = AlertListParams()

    override fun applyTo(state: EngineState, result: AlertListResult, asOfSeq: Long) =
        state.withAlerts { it.copy(inForce = AlertState.inForce(result.alerts), loads = it.loads + 1) }
}

/** «What's waiting for you» of an engine (`waiting.list`), replaced whole by each `waiting.changed`. */
data object WaitingListRef : HeldList<WaitingListParams, WaitingListResult> {
    override val method get() = RpcMethods.WaitingList
    override val params get() = WaitingListParams()

    override fun applyTo(state: EngineState, result: WaitingListResult, asOfSeq: Long) =
        state.withAlerts { it.copy(waiting = result.alerts) }
}

/** The user's switches of an engine (`alert.settings`), replaced by each `alert.settings_changed`. */
data object AlertSettingsRef : HeldList<AlertSettingsParams, AlertSettingsResult> {
    override val method get() = RpcMethods.AlertSettings
    override val params get() = AlertSettingsParams()

    override fun applyTo(state: EngineState, result: AlertSettingsResult, asOfSeq: Long) =
        state.withAlerts { it.copy(settings = result.settings) }
}
