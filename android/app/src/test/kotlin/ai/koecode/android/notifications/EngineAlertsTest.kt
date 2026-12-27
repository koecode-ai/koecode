// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.connection.engine.ConnectionState
import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertFamily
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.Text
import ai.koecode.state.ClientState
import ai.koecode.state.EngineState
import ai.koecode.state.EngineStatus
import ai.koecode.state.EngineView
import ai.koecode.state.alerts.AlertState
import java.io.IOException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

/**
 * The one piece that shows and withdraws the engines' alerts: an alert by the connection and by push, in any
 * order, is one notification; a withdrawal leaves none, also with a late push and after a restart, but the engine can
 * publish the same id again over the connection; the set in force is matched; two engines never mix their ids; an
 * alert of a kind the app does not know still shows.
 */
class EngineAlertsTest {
    @get:Rule
    val folder = TemporaryFolder()

    /** The notifications up, by engine and id, and every post with whether it sounded. */
    private class Tray : AlertDisplay {
        val up = LinkedHashMap<Pair<String, String>, Alert>()
        val posts = ArrayList<Triple<String, String, Boolean>>()

        override fun show(engineId: String, alert: Alert, quiet: Boolean) {
            up[engineId to alert.id] = alert
            posts += Triple(engineId, alert.id, quiet)
        }

        override fun withdraw(engineId: String, alertId: String) {
            up.remove(engineId to alertId)
        }

        override fun shown(engineId: String): Set<String> = up.keys.filter { it.first == engineId }.mapTo(HashSet()) { it.second }

        /** How many times it sounded. */
        val sounds get() = posts.count { !it.third }
    }

    private class MemoryStore : SeenAlertsStore {
        var saved = SeenAlerts()
        var failing = false

        override fun load() = saved

        override fun save(seen: SeenAlerts) {
            if (failing) throw IOException("disk full")
            saved = seen
        }
    }

    private val tray = Tray()
    private val store = MemoryStore()
    private var clock = 1_000_000L

    private fun alerts(display: AlertDisplay = tray, kept: SeenAlertsStore = store) = EngineAlerts(display, kept, now = { clock })

    private val x = AlertFixtures.permission(id = "x")

    @Test
    fun `an alert by the connection and then by push is one notification that sounds once`() {
        val alerts = alerts()
        alerts.upsert("e1", x, viaPush = false)
        alerts.upsert("e1", x, viaPush = true)
        assertEquals(listOf(x), tray.up.values.toList())
        assertEquals(1, tray.posts.size)
        assertEquals(1, tray.sounds)
    }

    @Test
    fun `by push first and the connection after, with another content, it is updated without sound`() {
        val alerts = alerts()
        val pushed = x.copy(reply = null)
        alerts.upsert("e1", pushed, viaPush = true)
        alerts.upsert("e1", x, viaPush = false)
        assertEquals(listOf(x), tray.up.values.toList())
        assertEquals(listOf(Triple("e1", "x", false), Triple("e1", "x", true)), tray.posts)
    }

    @Test
    fun `a withdrawal by either way leaves none, and a late push does not bring it back`() {
        val alerts = alerts()
        alerts.upsert("e1", x, viaPush = false)
        alerts.remove("e1", "x")
        assertTrue(tray.up.isEmpty())
        alerts.upsert("e1", x, viaPush = true)
        assertTrue("the push that arrives after its withdrawal", tray.up.isEmpty())
        // Withdrawn before it ever showed (the resolved push first): it never shows.
        alerts.remove("e1", "y")
        alerts.upsert("e1", x.copy(id = "y"), viaPush = true)
        assertTrue(tray.up.isEmpty())
        assertEquals(1, tray.posts.size)
    }

    @Test
    fun `after a restart the memory holds, in the file`() {
        val file = SeenAlertsFile(folder.root.resolve("push/seen.json"))
        val before = alerts(kept = file)
        before.upsert("e1", x, viaPush = false)
        before.upsert("e1", AlertFixtures.turnEnded(id = "t"), viaPush = false)
        before.remove("e1", "x")
        val after = alerts(kept = SeenAlertsFile(folder.root.resolve("push/seen.json")))
        after.upsert("e1", x, viaPush = true)
        after.upsert("e1", AlertFixtures.turnEnded(id = "t"), viaPush = true)
        assertEquals("the late push of the withdrawn one shows nothing; the shown one does not sound again", 2, tray.posts.size)
        assertEquals(listOf("t"), tray.up.keys.map { it.second })
    }

    @Test
    fun `a file of the version before starts from nothing`() {
        val path = folder.root.resolve("seen.json")
        path.writeText("""{"version": 1, "seen": {"push/e1/x": 1}}""")
        assertEquals(SeenAlerts(), SeenAlertsFile(path).load())
    }

    @Test
    fun `the set in force adds what is missing without sound and withdraws what is not in it`() {
        val alerts = alerts()
        val shown = AlertFixtures.turnEnded(id = "old")
        alerts.upsert("e1", shown, viaPush = false)
        alerts.upsert("e1", x, viaPush = false)
        val missing = AlertFixtures.permission(id = "new")
        alerts.sync("e1", listOf(x, missing))
        assertEquals(setOf("x", "new"), tray.shown("e1"))
        assertEquals(Triple("e1", "new", true), tray.posts.last())
        assertEquals("x was not posted again", 3, tray.posts.size)
        alerts.upsert("e1", shown, viaPush = true)
        assertEquals("the late push of one withdrawn by the set does not bring it back", setOf("x", "new"), tray.shown("e1"))
    }

    @Test
    fun `the engine's first set of the process shows without sound`() {
        alerts().sync("e1", listOf(x, AlertFixtures.turnEnded(id = "t")))
        assertEquals(setOf("x", "t"), tray.shown("e1"))
        assertEquals(listOf(Triple("e1", "x", true), Triple("e1", "t", true)), tray.posts)
    }

    @Test
    fun `an id never seen in a later set sounds, one seen before does not`() {
        val alerts = alerts()
        alerts.sync("e1", listOf(x))
        // waiting alert published while the connection was down: it comes back in the resync's list.
        val needs = AlertFixtures.permission(id = "needs")
        alerts.sync("e1", listOf(x, needs))
        assertEquals(Triple("e1", "needs", false), tray.posts.last())
        assertEquals("x was not posted again", 2, tray.posts.size)
        // Withdrawn and published again: seen before, so quiet; and another engine's first set is quiet too.
        alerts.remove("e1", "needs")
        alerts.sync("e1", listOf(x, needs))
        assertEquals(Triple("e1", "needs", true), tray.posts.last())
        alerts.sync("e2", listOf(x))
        assertEquals(Triple("e2", "x", true), tray.posts.last())
    }

    @Test
    fun `a notification the user dismissed stays dismissed when its alert changes`() {
        val alerts = alerts()
        alerts.upsert("e1", x, viaPush = false)
        tray.up.clear() // dismissed by the user
        alerts.upsert("e1", x.copy(reply = null), viaPush = false)
        alerts.sync("e1", listOf(x.copy(since = x.since + 1)))
        assertTrue(tray.up.isEmpty())
        assertEquals(1, tray.posts.size)
        // Still up, a new content replaces it without sound.
        val t = AlertFixtures.turnEnded(id = "t")
        alerts.upsert("e1", t, viaPush = false)
        alerts.sync("e1", listOf(t.copy(since = t.since + 1)))
        assertEquals(Triple("e1", "t", true), tray.posts.last())
        assertEquals(3, tray.posts.size)
    }

    @Test
    fun `the set in force also withdraws a notification up that the memory lost`() {
        tray.show("e1", AlertFixtures.permission(id = "stale"), quiet = false)
        alerts().sync("e1", emptyList())
        assertTrue(tray.up.isEmpty())
    }

    @Test
    fun `two engines with the same id are two notifications, withdrawn apart`() {
        val alerts = alerts()
        alerts.upsert("e1", x, viaPush = false)
        alerts.upsert("e2", x, viaPush = true)
        assertEquals(2, tray.up.size)
        alerts.remove("e1", "x")
        assertEquals(listOf("e2" to "x"), tray.up.keys.toList())
        alerts.sync("e1", emptyList())
        assertEquals(listOf("e2" to "x"), tray.up.keys.toList())
    }

    @Test
    fun `an alert of a family and reason the app does not know shows all the same`() {
        val unknown = Alert(
            id = "u",
            family = AlertFamily.Unknown("later"),
            reason = AlertReason.Unknown("something_new"),
            title = Text(code = "a_later_title", text = "Later"),
            body = Text(code = "a_later_code", text = "Something new happened."),
            since = 1,
        )
        alerts().upsert("e1", unknown, viaPush = false)
        assertEquals(listOf(unknown), tray.up.values.toList())
    }

    @Test
    fun `unpairing takes away its notifications and what was remembered`() {
        val alerts = alerts()
        alerts.upsert("e1", x, viaPush = false)
        alerts.upsert("e2", x, viaPush = false)
        alerts.remove("e1", "gone")
        alerts.forget("e1")
        assertEquals(listOf("e2" to "x"), tray.up.keys.toList())
        assertEquals(setOf("e2"), store.saved.engines.keys)
        alerts.retain(emptySet())
        assertTrue(tray.up.isEmpty())
        assertTrue(store.saved.engines.isEmpty())
    }

    @Test
    fun `ids are kept seven days and at most five hundred per engine`() {
        val alerts = alerts()
        alerts.remove("e1", "week-old")
        clock += SeenAlerts.KEEP_MS
        alerts.remove("e1", "today")
        assertEquals(setOf("today"), store.saved.engines.getValue("e1").removed.keys)
        repeat(SeenAlerts.MAX_PER_ENGINE + 5) { clock++; alerts.remove("e1", "r$it") }
        assertEquals(SeenAlerts.MAX_PER_ENGINE, store.saved.engines.getValue("e1").removed.size)
    }

    @Test
    fun `a memory that cannot be saved still holds in this process`() {
        store.failing = true
        val alerts = alerts()
        alerts.upsert("e1", x, viaPush = false)
        alerts.remove("e1", "x")
        alerts.upsert("e1", x, viaPush = true)
        assertTrue(tray.up.isEmpty())
    }

    @Test
    fun `the engine publishes a withdrawn id again over the connection, and only a late push stays held back`() {
        val alerts = alerts()
        alerts.upsert("e1", x, viaPush = false)
        alerts.remove("e1", "x")
        // A switch turned off and on again, or a block back with the same since: the same id, published again.
        alerts.upsert("e1", x, viaPush = false)
        assertEquals("published again by the connection, it shows", setOf("x"), tray.shown("e1"))
        assertEquals("and sounds, as a new alert", Triple("e1", "x", false), tray.posts.last())
        alerts.remove("e1", "x")
        alerts.upsert("e1", x, viaPush = true)
        assertTrue("the push that arrives after its withdrawal shows nothing", tray.up.isEmpty())
        assertEquals(2, tray.posts.size)
        // In force in the set of `alert.list` after its withdrawal: shown, without sound.
        alerts.sync("e1", listOf(x))
        assertEquals(setOf("x"), tray.shown("e1"))
        assertEquals(Triple("e1", "x", true), tray.posts.last())
        assertTrue("the mark is gone", !store.saved.removed("e1", "x"))
    }

    @Test
    fun `the feed shows an id the engine publishes again after its withdrawal`() {
        val alerts = alerts()
        val feed = EngineAlertsFeed(alerts)
        feed.next(client("e1" to loaded(1, x)))
        feed.next(client("e1" to loaded(1)))
        assertTrue(tray.up.isEmpty())
        feed.next(client("e1" to loaded(1, x)))
        assertEquals(setOf("x"), tray.shown("e1"))
        assertEquals(Triple("e1", "x", false), tray.posts.last())
    }

    @Test
    fun `allowing notifications shows again the connection's set, also an id published again`() {
        val alerts = alerts()
        alerts.upsert("e1", x, viaPush = false)
        alerts.remove("e1", "x")
        alerts.showAgain("e1", listOf(x))
        assertEquals(setOf("x"), tray.shown("e1"))
        assertEquals(Triple("e1", "x", true), tray.posts.last())
    }

    // The connection's way in ([EngineAlertsFeed]).

    private fun client(vararg engines: Pair<String, AlertState>) = ClientState(
        engines.map { (id, alerts) ->
            EngineView(id, id, EngineStatus.Connected, ConnectionState.Disconnected(), EngineState(engineId = id, alerts = alerts))
        },
    )

    private fun loaded(loads: Int, vararg alerts: Alert) = AlertState(inForce = AlertState.inForce(alerts.toList()), loads = loads)

    @Test
    fun `the feed matches each load and passes on what changes between loads`() {
        val alerts = alerts()
        val feed = EngineAlertsFeed(alerts)
        val y = AlertFixtures.turnEnded(id = "y")
        feed.next(client("e1" to AlertState()))
        assertTrue("not loaded yet: nothing", tray.posts.isEmpty())
        feed.next(client("e1" to loaded(1, x)))
        assertEquals("on connecting, without sound", listOf(Triple("e1", "x", true)), tray.posts)
        feed.next(client("e1" to loaded(1, x, y)))
        assertEquals("live, it sounds", Triple("e1", "y", false), tray.posts.last())
        feed.next(client("e1" to loaded(1, y)))
        assertEquals(setOf("y"), tray.shown("e1"))
        // Pushed while away, withdrawn meanwhile: the next load takes it away.
        alerts.upsert("e1", AlertFixtures.permission(id = "pushed"), viaPush = true)
        feed.next(client("e1" to loaded(2, y)))
        assertEquals(setOf("y"), tray.shown("e1"))
        assertEquals(3, tray.posts.size)
    }

    @Test
    fun `the push that arrived first is not posted again by the connection`() {
        val alerts = alerts()
        val feed = EngineAlertsFeed(alerts)
        feed.next(client("e1" to loaded(1)))
        alerts.upsert("e1", x, viaPush = true)
        feed.next(client("e1" to loaded(1, x)))
        assertEquals(1, tray.posts.size)
    }

    @Test
    fun `the session on screen changes nothing, there is no such rule`() {
        // The feed reads only the alerts in force: a state with any session on screen gives the same.
        val alerts = alerts()
        EngineAlertsFeed(alerts).next(client("e1" to loaded(1, x)))
        assertEquals(setOf("x"), tray.shown("e1"))
    }
}
