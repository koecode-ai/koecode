// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.notifications.AlertNotifications
import ai.koecode.koewire.Alert
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionRef
import ai.koecode.testing.control.pollUntil
import android.app.Notification
import android.app.NotificationManager
import android.service.notification.StatusBarNotification
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * Answering from the notification, with the app in the background. Each notification is the engine's alert
 * (`alert/<engine>/<id>`), and its buttons come from the alert's `reply`: the «demo» scenario's api session waits on
 * a permission (`rm -rf build/`), Permitir and Rechazar; «demo-2»'s infra asks one question with two options, one
 * button each; and Koe's escalation on «demo-2», one button per option. A button is pressed (its PendingIntent
 * sent, as the shade does) with no activity started; the host gets `permission.answer`, `question.answer` or
 * `decision.answer`, and the notification says so. Every button but Permitir and Rechazar asks to unlock the device
 * first. Run against the fake engines, like [SessionsAndChatUiTest]; scripts/check.sh starts them and passes their
 * address.
 */
@RunWith(Parameterized::class)
class NotificationActionTest(private val pair: HostPair?) {

    @get:Rule
    val app = FakeHostsRule(pair, launch = false, setUp = ::allowNotifications)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val graph = context.appGraph
    private val manager = context.getSystemService(NotificationManager::class.java)

    @After
    fun hostsUp() {
        FakeHosts.up(pair!!)
        graph.connections[app.hosts.first.id]?.connect()
    }

    @Test
    fun allowFromTheNotificationAnswersWithoutOpeningTheApp() {
        val api = FakeHosts.ref(graph, app.hosts.first.id, "api")
        tool(api)

        val notification = waitForPermission(api)
        val tag = notification(api)!!.tag
        // Neither Permitir nor Rechazar asks to unlock: a quick OK from the lock screen or the watch.
        assertFalse("Permitir asks to unlock", action(notification, R.string.allow).isAuthenticationRequired)
        assertFalse("Rechazar asks to unlock", action(notification, R.string.deny).isAuthenticationRequired)

        press(notification, R.string.allow)

        // The host took it: the prompt is gone, and the notification says so. The app never came up.
        // The host took it: the prompt is gone; the notification says so until the engine withdraws the alert.
        waitFor("the permission answered") { graph.client.state.value.session(api)?.pendingPermission == null }
        waitFor("the notification with the outcome, or gone") { textOf(tag) in setOf(null, allowed()) }
        assertFalse("the app came to the foreground", graph.foreground.isForeground.value)
    }

    @Test
    fun aQuestionAnswersWithItsOptionFromTheNotification() {
        val infra = FakeHosts.ref(graph, app.hosts.second.id, "infra")
        val notification = waitForButtons("infra's question") { alertOf(infra.engineId) { it.sessionId == infra.sessionId } }
        // One button per option, as the engine wrote them; each asks to unlock first.
        assertEquals(listOf("Sí", "No"), notification.actions.map { it.title.toString() })
        assertTrue(notification.actions.all { it.isAuthenticationRequired })

        notification.actions[1].actionIntent.send()

        waitFor("the question answered") { graph.client.state.value.session(infra)?.pendingPermission == null }
        waitFor("the notification gone or saying it was sent") {
            val shown = shownText(infra.engineId) { it.sessionId == infra.sessionId }
            shown == null || shown == context.getString(R.string.notification_answer_sent)
        }
        assertFalse("the app came to the foreground", graph.foreground.isForeground.value)
    }

    @Test
    fun anEscalationAnswersWithItsOptionFromTheNotification() {
        val engineId = app.hosts.second.id
        val notification = waitForButtons("Koe's escalation") { alertOf(engineId) { it.decisionId != null } }
        assertEquals(listOf("Esta noche", "Mañana"), notification.actions.map { it.title.toString() })
        assertTrue(notification.actions.all { it.isAuthenticationRequired })
        val decisionId = alertOf(engineId) { it.decisionId != null }!!.decisionId

        notification.actions[0].actionIntent.send()

        // The engine closed it: the alert is withdrawn and the notification goes.
        waitFor("the escalation closed") {
            graph.client.state.value.engine(engineId)?.state?.alerts?.inForce?.values?.none { it.decisionId == decisionId } == true
        }
        waitFor("the notification gone") { shownText(engineId) { it.decisionId == decisionId } == null }
        assertFalse("the app came to the foreground", graph.foreground.isForeground.value)
    }

    @Test
    fun allowWaitsForAConnectionTheAppHadClosed() {
        val engineId = app.hosts.first.id
        val api = FakeHosts.ref(graph, engineId, "api")
        tool(api)
        val notification = waitForPermission(api)
        val tag = notification(api)!!.tag
        // Closed (as the app does 30 s after leaving the screen, or the user by hand).
        graph.connections[engineId]!!.disconnect()
        waitFor("the host disconnected") { FakeHosts.status(graph, engineId) != EngineStatus.Connected }

        press(notification, R.string.allow)

        waitFor("the notification with the outcome, or gone") { textOf(tag) in setOf(null, allowed()) }
        // Opened only for the answer: closed again afterwards, as it was.
        waitFor("the connection closed again") { graph.connections[engineId]?.isRunning == false }
        assertFalse("the app came to the foreground", graph.foreground.isForeground.value)

        // The host has it answered: connected again, the resync brings the session without the prompt.
        graph.connections[engineId]!!.connect()
        waitFor("the permission answered on the host") {
            FakeHosts.status(graph, engineId) == EngineStatus.Connected && graph.client.state.value.session(api)?.pendingPermission == null
        }
        assertFalse("the app came to the foreground", graph.foreground.isForeground.value)
    }

    // --- Helpers -------------------------------------------------------------------------------------

    private fun tool(ref: SessionRef): String =
        checkNotNull(graph.client.state.value.session(ref)?.pendingPermission?.tool) { "no permission pending on api ($pair)" }

    /** What a permission's notification says once allowed. */
    private fun allowed(): String =
        context.getString(R.string.notification_answer_allowed, context.getString(R.string.notification_answer_the_tool))

    /** The alert in force on [engineId] that [matches]. */
    private fun alertOf(engineId: String, matches: (Alert) -> Boolean): Alert? =
        graph.client.state.value.engine(engineId)?.state?.alerts?.inForce?.values?.firstOrNull(matches)

    /** The notification of [alert] (`alert/<engineId>/<id>`; its id is the engine's). */
    private fun notificationOf(engineId: String, alert: Alert): StatusBarNotification? =
        manager.activeNotifications.firstOrNull { it.id == AlertNotifications.ID && it.tag == AlertNotifications.tag(engineId, alert.id) }

    private fun notification(ref: SessionRef): StatusBarNotification? =
        alertOf(ref.engineId) { it.sessionId == ref.sessionId }?.let { notificationOf(ref.engineId, it) }

    /** The text of the notification tagged [tag], or null when it is gone. */
    private fun textOf(tag: String): String? = manager.activeNotifications
        .firstOrNull { it.id == AlertNotifications.ID && it.tag == tag }
        ?.notification?.extras?.getCharSequence(Notification.EXTRA_TEXT)?.toString()

    /** The text of the notification of the alert on [engineId] that [matches], or null when none is up. */
    private fun shownText(engineId: String, matches: (Alert) -> Boolean): String? {
        val tag = AlertNotifications.engineTagPrefix(engineId)
        return manager.activeNotifications
            .filter { it.id == AlertNotifications.ID && it.tag?.startsWith(tag) == true }
            .firstOrNull { shown -> alertOf(engineId, matches)?.let { shown.tag == AlertNotifications.tag(engineId, it.id) } ?: false }
            ?.notification?.extras?.getCharSequence(Notification.EXTRA_TEXT)?.toString()
    }

    /** The notification of the alert [find] gives, once it is up with its buttons. */
    private fun waitForButtons(what: String, find: () -> Alert?): Notification {
        var found: Notification? = null
        waitFor("$what's notification") {
            val alert = find() ?: return@waitFor false
            val engineId = graph.client.state.value.engines.first { e -> e.state.alerts.inForce?.containsKey(alert.id) == true }.engineId
            found = notificationOf(engineId, alert)?.notification?.takeIf { !it.actions.isNullOrEmpty() }
            found != null
        }
        return found!!
    }

    /** The permission's notification, once it is up with its actions. */
    private fun waitForPermission(ref: SessionRef): Notification {
        var found: Notification? = null
        waitFor("the permission's notification") {
            found = notification(ref)?.notification?.takeIf { n -> n.actions?.any { it.title == context.getString(R.string.allow) } == true }
            found != null
        }
        return found!!
    }

    /** Presses the action titled [title] (sends its PendingIntent, as the notification shade does). */
    private fun press(notification: Notification, title: Int) {
        action(notification, title).actionIntent.send()
    }

    private fun action(notification: Notification, title: Int): Notification.Action =
        notification.actions.first { it.title == context.getString(title) }

    private fun waitFor(what: String, timeoutMs: Long = TIMEOUT_MS, condition: () -> Boolean) =
        pollUntil("$what ($pair)", timeoutMs, intervalMs = 100, condition)

    companion object {
        private const val TIMEOUT_MS = 30_000L

        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
