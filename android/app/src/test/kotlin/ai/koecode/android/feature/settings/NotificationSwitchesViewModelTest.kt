// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.settings

import ai.koecode.android.R
import ai.koecode.android.push.PushAvailability
import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.held
import ai.koecode.connection.CallException
import ai.koecode.android.notifications.AlertSettingsSync
import ai.koecode.android.notifications.AlertSwitch
import ai.koecode.android.notifications.AlertSwitches
import ai.koecode.koewire.AlertSettings
import ai.koecode.koewire.AlertUpdateSettingsParams
import ai.koecode.koewire.AlertUpdateSettingsResult
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.EngineView
import androidx.lifecycle.ViewModelStore
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * waiting alerts and session replies against two fake engines with different values and times: what Settings ›
 * Notificaciones shows, what a change sends, and what the app brings each engine on connecting (the last change wins).
 */
class NotificationSwitchesViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    private val store = ViewModelStore()
    private val calls = FakeEngineCalls()

    @Test
    fun `closed delivery requires both a valid account and working push`() {
        assertEquals(R.string.notifications_no_google_play, deliveryDetail(PushAvailability.NoGooglePlay, true))
        assertEquals(R.string.notifications_no_push, deliveryDetail(PushAvailability.NotBuilt, true))
        assertEquals(R.string.notice_closed, deliveryDetail(PushAvailability.Ready, false))
        assertEquals(R.string.notice_anytime, deliveryDetail(PushAvailability.Ready, true))
    }

    @After fun clear() = store.clear()

    private fun engine(
        id: String,
        settings: AlertSettings?,
        status: EngineStatus = EngineStatus.Connected,
    ): EngineView = TestFixtures.engine(id, status = status)
        .let { it.copy(state = it.state.withAlerts { alerts -> alerts.copy(settings = settings) }) }

    /** e1: session replies turned on at 200; e2: waiting alerts turned off at 300, session replies off since 100. */
    private val e1 = AlertSettings(needsYou = true, needsYouAt = null, turnEnded = true, turnEndedAt = 200)
    private val e2 = AlertSettings(needsYou = false, needsYouAt = 300, turnEnded = false, turnEndedAt = 100)

    private val client = MutableStateFlow(ClientState(listOf(engine("e1", e1), engine("e2", e2))))

    private fun viewModel(now: Long = 1_000) = store.held { NotificationSwitchesViewModel(client, calls, clock = { now }) }

    /** The engine's `alert.settings_changed`, as the store leaves it in the state. */
    private fun changed(id: String, settings: AlertSettings) {
        client.value = client.value.copy(
            engines = client.value.engines.map { e ->
                if (e.engineId == id) e.copy(state = e.state.withAlerts { it.copy(settings = settings) }) else e
            },
        )
    }

    private fun sent(): List<Pair<String, KoeValueConvertible>> = calls.callEngines.zip(calls.calls.map { it.second })

    @Test
    fun `plan and Koe clocks propagate even when another engine has the same value by default`() {
        val a = e1.copy(planFinished = true, planFinishedAt = 25)
        val b = e1.copy(koeMessage = false, koeMessageAt = 45)
        assertEquals(
            listOf("b" to AlertUpdateSettingsParams(planFinished = true, at = 25),
                "a" to AlertUpdateSettingsParams(koeMessage = false, at = 45)),
            AlertSwitches.toBring(mapOf("a" to a, "b" to b)),
        )
    }

    @Test
    fun `with two engines each switch shows its last change`() {
        val state = viewModel().state.value
        assertFalse("e2 turned it off last", state.needsYou)
        assertTrue("e1 turned it on last", state.turnEnded)
        assertNull(state.locked)
    }

    @Test
    fun `the last change of each switch is brought to the engine that holds another value`() {
        val bring = AlertSwitches.toBring(mapOf("e1" to e1, "e2" to e2))
        assertEquals(
            listOf(
                "e1" to AlertUpdateSettingsParams(needsYou = false, at = 300),
                "e2" to AlertUpdateSettingsParams(turnEnded = true, at = 200),
            ),
            bring,
        )
        // Both agree once each has it: nothing more.
        val agreed = mapOf("e1" to e1.copy(needsYou = false, needsYouAt = 300), "e2" to e2.copy(turnEnded = true, turnEndedAt = 200))
        assertEquals(emptyList<Any>(), AlertSwitches.toBring(agreed))
        // Never changed anywhere: each engine's default stays, nothing is sent.
        val defaults = AlertSettings(needsYou = true, turnEnded = false)
        assertEquals(emptyList<Any>(), AlertSwitches.toBring(mapOf("e1" to defaults, "e2" to defaults)))
    }

    @Test
    fun `on connecting the sync sends each change once, and again only after the engines move on`() {
        val posted = mutableListOf<Pair<String, AlertUpdateSettingsParams>>()
        val sync = AlertSettingsSync { id, params -> posted += id to params }
        // Only e1 connected: nothing to compare with.
        client.value = ClientState(listOf(engine("e1", e1), engine("e2", e2, status = EngineStatus.Disconnected)))
        sync.next(client.value)
        assertEquals(emptyList<Any>(), posted)
        // e2 connects: each gets the other's last change, once, even if the state moves on meanwhile.
        client.value = ClientState(listOf(engine("e1", e1), engine("e2", e2)))
        sync.next(client.value)
        sync.next(client.value)
        assertEquals(
            listOf("e1" to AlertUpdateSettingsParams(needsYou = false, at = 300), "e2" to AlertUpdateSettingsParams(turnEnded = true, at = 200)),
            posted,
        )
        // The engines announce it: nothing more.
        changed("e1", e1.copy(needsYou = false, needsYouAt = 300))
        changed("e2", e2.copy(turnEnded = true, turnEndedAt = 200))
        sync.next(client.value)
        assertEquals(2, posted.size)
        // Another device changes e2 later: e1 gets it.
        changed("e2", e2.copy(needsYou = true, needsYouAt = 400, turnEnded = true, turnEndedAt = 200))
        sync.next(client.value)
        assertEquals("e1" to AlertUpdateSettingsParams(needsYou = true, at = 400), posted.last())
    }

    @Test
    fun `a change goes to every engine connected with its time, and shows until they hold it`() {
        calls.answer(RpcMethods.AlertUpdateSettings, AlertUpdateSettingsResult(e1))
        val vm = viewModel(now = 5_000)
        vm.set(AlertSwitch.NeedsYou, true)
        val params = AlertUpdateSettingsParams(needsYou = true, at = 5_000)
        assertEquals(listOf("e1" to params, "e2" to params), sent())
        assertTrue("shown at once", vm.state.value.needsYou)
        // Nothing is kept on the device: the engines' events are what stay.
        changed("e1", e1.copy(needsYou = true, needsYouAt = 5_000))
        changed("e2", e2.copy(needsYou = true, needsYouAt = 5_000))
        assertTrue(vm.state.value.needsYou)
        // The same value again sends nothing.
        vm.set(AlertSwitch.NeedsYou, true)
        assertEquals(2, calls.calls.size)
    }

    @Test
    fun `an engine that refuses brings the value back, with its reason`() {
        calls.answers[RpcMethods.AlertUpdateSettings.name] = { ActionResult.Failed(CallException.Timeout("alert.update_settings", 1)) }
        val vm = viewModel()
        vm.set(AlertSwitch.TurnEnded, false)
        assertTrue("the engines' value again", vm.state.value.turnEnded)
        assertTrue(vm.problem.value is ActionProblem.Failed)
    }

    @Test
    fun `with no engine connected they are locked, with the last values known`() {
        client.value = ClientState(listOf(engine("e1", e1, status = EngineStatus.Disconnected), engine("e2", e2, status = EngineStatus.Disconnected)))
        val vm = viewModel()
        assertEquals(SwitchesLocked.NoEngine, vm.state.value.locked)
        assertFalse(vm.state.value.needsYou)
        vm.set(AlertSwitch.NeedsYou, true)
        assertEquals(emptyList<Any>(), calls.calls)
        // Nothing paired: each engine's defaults.
        assertEquals(NotificationSwitches(true, true, true, false, SwitchesLocked.NoEngine), NotificationSwitches.of(ClientState()))
    }

    @Test
    fun `an engine connected whose switches are not read yet waits`() {
        client.value = ClientState(listOf(engine("e1", null)))
        assertEquals(SwitchesLocked.Loading, NotificationSwitches.of(client.value).locked)
    }
}
