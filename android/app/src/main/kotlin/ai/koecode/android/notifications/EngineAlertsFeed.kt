// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.koewire.Alert
import ai.koecode.state.ClientState

/**
 * The connection's way into [EngineAlerts]: each engine's alerts in force as the state holds them
 * ([ai.koecode.state.alerts.AlertState]), told apart into what happened. A new load of the list (`alert.list` on
 * connecting or after a resync: [ai.koecode.state.alerts.AlertState.loads]) is the set to match ([EngineAlerts.sync]);
 * between loads, an id that appears or changes is an `alert.upsert` and one that goes an `alert.removed`. Nothing
 * else of the state is read. Call [next] from one thread.
 */
class EngineAlertsFeed(private val alerts: EngineAlerts) {
    private data class Held(val loads: Int, val inForce: Map<String, Alert>)

    private val held = HashMap<String, Held>()

    fun next(state: ClientState) {
        for (engine in state.engines) {
            val now = engine.state.alerts
            val inForce = now.inForce ?: continue
            val before = held[engine.engineId]
            held[engine.engineId] = Held(now.loads, inForce)
            if (before == null || before.loads != now.loads) {
                alerts.sync(engine.engineId, inForce.values)
                continue
            }
            if (before.inForce === inForce) continue
            for ((id, alert) in inForce) {
                if (before.inForce[id] != alert) alerts.upsert(engine.engineId, alert, viaPush = false)
            }
            for (id in before.inForce.keys - inForce.keys) alerts.remove(engine.engineId, id)
        }
        held.keys.retainAll(state.engines.mapTo(HashSet()) { it.engineId })
    }
}
