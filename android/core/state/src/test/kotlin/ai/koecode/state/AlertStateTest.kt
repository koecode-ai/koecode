// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertFamily
import ai.koecode.koewire.AlertListResult
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.AlertRemoved
import ai.koecode.koewire.AlertSettings
import ai.koecode.koewire.AlertUpsert
import ai.koecode.koewire.AlertSettingsChanged
import ai.koecode.koewire.Text
import ai.koecode.koewire.WaitingChanged
import ai.koecode.state.alerts.AlertListRef
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

/** The engine's alerts per engine: in force, «What's waiting for you» and the switches, loaded and kept by events. */
@OptIn(ExperimentalCoroutinesApi::class)
class AlertStateTest {
    private fun alert(id: String, since: Long, reason: AlertReason = AlertReason.Permission) = Alert(
        id = id, family = AlertFamily.NeedsYou, reason = reason,
        title = Text(code = "push_title", text = "web"), body = Text(code = "alert_permission", text = "Needs your permission"), since = since,
    )

    private fun TestScope.rig(): StoreRig {
        val host = FakeHost("engine-1").apply {
            alerts = listOf(alert("old", 1), alert("new", 5))
            waiting = listOf(alert("new", 5), alert("old", 1))
            alertSettings = AlertSettings(needsYou = true, turnEnded = true, turnEndedAt = 42)
        }
        return storeRig(host)
    }

    private val StoreRig.alerts get() = store.state.value.alerts

    @Test
    fun `an engine gets its alerts, waiting list and switches with the sessions`() = runTest {
        val r = rig()
        assertEquals(listOf("new", "old"), r.alerts.inForce?.keys?.toList(), "newest first")
        assertEquals(listOf("new", "old"), r.alerts.waiting?.map { it.id }, "as the engine orders it")
        assertEquals(42L, r.alerts.settings?.turnEndedAt)

        r.link.drop()
        r.host.alerts = listOf(alert("other", 9))
        r.link.connect()
        runCurrent()
        assertEquals(listOf("other"), r.alerts.inForce?.keys?.toList(), "the set in force again on every connection")
    }

    @Test
    fun `alert events keep the alerts in force by id`() {
        val held = AlertListRef.applyTo(EngineState("e"), AlertListResult(listOf(alert("a", 1))), 0)
        val upserted = held.reduce(KoeWire.event(AlertUpsert(alert("b", 2))))
        assertEquals(listOf("b", "a"), upserted.alerts.inForce?.keys?.toList())
        val changed = upserted.reduce(KoeWire.event(AlertUpsert(alert("a", 1, AlertReason.Question))))
        assertEquals(2, changed.alerts.inForce?.size, "the same id is one alert")
        assertEquals(AlertReason.Question, changed.alerts.inForce?.get("a")?.reason)
        val removed = changed.reduce(KoeWire.event(AlertRemoved("a")))
        assertEquals(listOf("b"), removed.alerts.inForce?.keys?.toList())

        val none = EngineState("e")
        assertEquals(none, none.reduce(KoeWire.event(AlertUpsert(alert("x", 1)))), "not held: nothing kept")
    }

    @Test
    fun `waiting changed and settings changed replace them whole`() {
        val state = EngineState("e")
            .reduce(KoeWire.event(WaitingChanged(listOf(alert("w", 3)))))
            .reduce(KoeWire.event(AlertSettingsChanged(AlertSettings(needsYou = false, needsYouAt = 7, turnEnded = false))))
        assertEquals(listOf("w"), state.alerts.waiting?.map { it.id })
        assertFalse(state.alerts.settings!!.needsYou)
        assertTrue(state.reduce(KoeWire.event(WaitingChanged(emptyList()))).alerts.waiting!!.isEmpty())
    }
}
