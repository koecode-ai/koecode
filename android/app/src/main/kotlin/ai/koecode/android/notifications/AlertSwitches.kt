// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.koewire.AlertSettings
import ai.koecode.koewire.AlertUpdateSettingsParams
import ai.koecode.state.ClientState
import ai.koecode.state.EngineView

/** One of the engine's four switches of alerts (Settings › Notificaciones). */
enum class AlertSwitch {
    NeedsYou,
    PlanFinished,
    KoeMessage,
    TurnEnded,
    ;

    fun valueOf(settings: AlertSettings): Boolean = when (this) {
        NeedsYou -> settings.needsYou
        PlanFinished -> settings.planFinished ?: true
        KoeMessage -> settings.koeMessage ?: true
        TurnEnded -> settings.turnEnded ?: false
    }

    /** When [settings] last changed this switch; null: never, it is the default. */
    fun atOf(settings: AlertSettings): Long? = when (this) {
        NeedsYou -> settings.needsYouAt
        PlanFinished -> settings.planFinishedAt
        KoeMessage -> settings.koeMessageAt
        TurnEnded -> settings.turnEndedAt
    }

    /** `alert.update_settings` with this switch at [on], changed by the user at [at]. */
    fun update(on: Boolean, at: Long?): AlertUpdateSettingsParams = when (this) {
        NeedsYou -> AlertUpdateSettingsParams(needsYou = on, at = at)
        PlanFinished -> AlertUpdateSettingsParams(planFinished = on, at = at)
        KoeMessage -> AlertUpdateSettingsParams(koeMessage = on, at = at)
        TurnEnded -> AlertUpdateSettingsParams(turnEnded = on, at = at)
    }
}

/** A switch's value and when it was last changed ([at] null: never, the default). */
data class SwitchValue(val on: Boolean, val at: Long?)

/**
 * The engines' four switches as one: each engine keeps its own, with when each was last changed, and with several the
 * last change wins (`alert.update_settings.at`). Pure functions of the state; [AlertSettingsSync] brings each engine
 * the winner and [ai.koecode.android.feature.settings.NotificationSwitchesViewModel] shows it.
 */
object AlertSwitches {
    /** The engines whose switches the app can read and change now: the connected ones. */
    fun engines(state: ClientState): List<EngineView> =
        state.engines.filter { it.isConnected }

    /**
     * The value of [switch] among [settings], one per engine in the list's order: the one changed last; when none was
     * ever changed, the first engine's (each engine's default).
     */
    fun winner(switch: AlertSwitch, settings: List<AlertSettings>): SwitchValue? {
        val changed = settings.filter { switch.atOf(it) != null }.maxByOrNull { switch.atOf(it)!! }
        val chosen = changed ?: settings.firstOrNull() ?: return null
        return SwitchValue(switch.valueOf(chosen), switch.atOf(chosen))
    }

    /**
     * What to send so that every engine of [settings] (by engine id) holds the last change of each switch: for each
     * switch changed somewhere, one `alert.update_settings` with that value and its time to each engine that holds
     * another value. Engines that already agree get nothing, so the answer to an empty list is nothing.
     */
    fun toBring(settings: Map<String, AlertSettings>): List<Pair<String, AlertUpdateSettingsParams>> =
        AlertSwitch.entries.flatMap { switch ->
            val win = winner(switch, settings.values.toList())?.takeIf { it.at != null } ?: return@flatMap emptyList()
            settings.filterValues { switch.valueOf(it) != win.on || switch.atOf(it) != win.at }.keys.map { id -> id to switch.update(win.on, win.at) }
        }
}

/**
 * Brings every engine connected the last change of the four switches (the latest change wins): on each new
 * state, the engines connected with their switches loaded are compared and those that hold an older value get the
 * newer one, with its time ([send], an `alert.update_settings` nobody waits for). One send per engine, switch, value
 * and time: until the engine's `alert.settings_changed` arrives, the same change is not sent again. Call [next] from
 * one thread.
 */
class AlertSettingsSync(private val send: (engineId: String, params: AlertUpdateSettingsParams) -> Unit) {
    private val sent = HashSet<Pair<String, AlertUpdateSettingsParams>>()

    fun next(state: ClientState) {
        val loaded = AlertSwitches.engines(state)
            .mapNotNull { engine -> engine.state.alerts.settings?.let { engine.engineId to it } }
            .toMap()
        val bring = AlertSwitches.toBring(loaded)
        // Forget what was sent once it is no longer needed (done, or overtaken), so a later disagreement is sent again.
        sent.retainAll(bring.toSet())
        for (change in bring) {
            if (sent.add(change)) send(change.first, change.second)
        }
    }
}
