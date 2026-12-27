// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.TestFixtures
import ai.koecode.android.TestFixtures.withKoe
import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertFamily
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.Decision
import ai.koecode.koewire.DecisionKind
import ai.koecode.koewire.DecisionStatus
import ai.koecode.koewire.DecisionUrgency
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.SessionBlockReason
import ai.koecode.koewire.SessionState
import ai.koecode.koewire.SessionWait
import ai.koecode.koewire.SessionWaitKind
import ai.koecode.koewire.Text
import ai.koecode.koewire.WaitSignal
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.EngineView
import ai.koecode.state.SessionBell
import ai.koecode.state.SessionRef
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** «Lo que te espera» of the session list, from the held state of two fake engines. */
class WaitingModelTest {
    private fun alert(id: String, reason: AlertReason, since: Long, sessionId: String? = null, decisionId: String? = null, planId: String? = null) = Alert(
        id = id,
        family = if (reason == AlertReason.Escalation) AlertFamily.Escalation else AlertFamily.NeedsYou,
        reason = reason,
        blockReason = SessionBlockReason.UsageLimit.takeIf { reason == AlertReason.Blocked },
        title = Text(code = "x", text = id),
        body = Text(code = "x", text = id),
        since = since,
        sessionId = sessionId,
        planId = planId,
        decisionId = decisionId,
        projectId = TestFixtures.P1.takeIf { planId != null },
    )

    private val escalation = Decision(
        id = "d1", kind = DecisionKind.Decision, title = "Which one?", context = "", options = emptyList(),
        urgency = DecisionUrgency.Blocking, status = DecisionStatus.Open, createdAt = 10,
    )

    private fun EngineView.waiting(vararg alerts: Alert) = copy(state = state.withAlerts { it.copy(waiting = alerts.toList()) })

    private fun engine(id: String, status: EngineStatus = EngineStatus.Connected) = TestFixtures.engine(
        id,
        status = status,
        sessions = listOf(TestFixtures.session("s-$id", name = "api-$id")),
    )

    private val first = engine("e1").withKoe(decisions = listOf(escalation)).waiting(
        alert("q", AlertReason.Question, since = 300, sessionId = "s-e1"),
        alert("esc", AlertReason.Escalation, since = 100, decisionId = "d1"),
    )
    private val second = engine("e2").waiting(alert("p", AlertReason.Permission, since = 200, sessionId = "s-e2"))

    @Test
    fun twoEnginesAddUpNewestFirstEachNamed() {
        val model = SessionListModel.of(ClientState(listOf(first, second)))
        assertEquals(3, model.waiting.count)
        assertEquals(listOf("q", "p", "esc"), model.waiting.items.map { it.id })
        assertEquals(listOf("e1", "e2", "e1"), model.waiting.items.map { it.engineName })
        assertTrue(model.waiting.offered)
    }

    @Test
    fun anEscalationSaysTheEnginesBodyUnderItsTopic() {
        val topic = alert("esc", AlertReason.Escalation, since = 100, decisionId = "d1").copy(
            title = Text(code = "push_title", args = mapOf("title" to KoeValue.Str("MCP por proyecto")), text = "MCP por proyecto"),
            body = Text(code = "alert_decision", args = mapOf("title" to KoeValue.Str("¿Dónde se guardan?")), text = "Decide: ¿Dónde se guardan?"),
        )
        val engine = engine("e1").withKoe(decisions = listOf(escalation)).waiting(topic, alert("q", AlertReason.Question, since = 300, sessionId = "s-e1"))
        val items = SessionListModel.of(ClientState(listOf(engine))).waiting.items.associateBy { it.id }
        // The escalation's line is its alert's body as the engine words it, under the topic; the app adds nothing.
        assertEquals(topic.body, items.getValue("esc").engineLine)
        assertEquals(topic.title, items.getValue("esc").alert.title)
        // A session's question says its reason in the app's words.
        assertNull(items.getValue("q").engineLine)
    }

    @Test
    fun oneEngineDoesNotNameIt() {
        val model = SessionListModel.of(ClientState(listOf(first)))
        assertEquals(listOf(null, null), model.waiting.items.map { it.engineName })
    }

    @Test
    fun anItemAnsweredElsewhereLeavesWithTheEnginesChange() {
        val answered = second.waiting()
        val model = SessionListModel.of(ClientState(listOf(first, answered)))
        assertEquals(listOf("q", "esc"), model.waiting.items.map { it.id })
    }

    /** The one rule of the bell: a session stopped waiting or finished unseen, and its project; nothing else. */
    @Test
    fun theRowsOfASessionThatWaitsOrFinishedUnseenAndOfItsProjectHaveTheBell() {
        fun engineWith(id: String, vararg alerts: Alert) = TestFixtures.engine(
            id,
            // Two engines may share a session's id: the bell is only its own engine's.
            sessions = listOf(TestFixtures.session("shared", name = "api"), TestFixtures.session("quiet", name = "web")),
        ).withKoe(decisions = listOf(escalation)).waiting(*alerts)
        fun bells(vararg engines: EngineView, finished: Set<SessionRef> = emptySet()) =
            SessionListModel.of(ClientState(engines.toList()), finished = finished).projects.associate { card ->
                card.engineId to (card.bell to card.sessions.mapNotNull { row -> row.bell?.let { row.name to it } }.toMap())
            }
        val waits = SessionBell.Waiting to mapOf("api" to SessionBell.Waiting)
        val none = null to emptyMap<String, SessionBell>()
        // An escalation and a plan name the session they come from, which itself waits for nothing.
        val others = engineWith(
            "e2",
            alert("esc", AlertReason.Escalation, since = 2, sessionId = "shared", decisionId = "d1"),
            alert("plan", AlertReason.PlanNeedsYou, since = 1, sessionId = "quiet", planId = "plan-1"),
        )
        for (reason in listOf(AlertReason.Permission, AlertReason.Question, AlertReason.Blocked)) {
            val stopped = engineWith("e1", alert("q", reason, since = 1, sessionId = "shared"))
            assertEquals("$reason", mapOf("e1" to waits, "e2" to none), bells(stopped, others))
            assertEquals("answered", mapOf("e1" to none), bells(stopped.waiting()))
            assertEquals("not connected", mapOf("e1" to none), bells(stopped.copy(status = EngineStatus.Reconnecting)))
        }

        val finished = SessionRef("e2", "quiet")
        assertEquals(
            mapOf("e2" to (SessionBell.Finished to mapOf("web" to SessionBell.Finished))),
            bells(others, finished = setOf(finished)),
        )
        val both = engineWith("e2", alert("q", AlertReason.Question, since = 1, sessionId = "shared"))
        assertEquals(
            "one that waits goes first",
            mapOf("e2" to (SessionBell.Waiting to mapOf("api" to SessionBell.Waiting, "web" to SessionBell.Finished))),
            bells(both, finished = setOf(finished)),
        )
    }

    @Test
    fun anEngineNotConnectedNeitherShowsNorCounts() {
        val offline = second.copy(status = EngineStatus.Reconnecting)
        val model = SessionListModel.of(ClientState(listOf(first, offline)))
        assertEquals(2, model.waiting.count)
    }

    @Test
    fun withNoEngineConnectedNothingIsOffered() {
        val away = TestFixtures.engine("away", status = EngineStatus.Unreachable, sessions = listOf(TestFixtures.session("s", pending = TestFixtures.permission())))
        val model = SessionListModel.of(ClientState(listOf(away)))
        assertEquals(0, model.waiting.count)
        assertFalse(model.waiting.offered)
    }

    @Test
    fun tappingOpensTheSessionThePlanOrTheEscalation() {
        val withPlan = first.waiting(
            alert("q", AlertReason.Question, since = 3, sessionId = "s-e1"),
            alert("esc", AlertReason.Escalation, since = 2, decisionId = "d1"),
            alert("plan", AlertReason.PlanNeedsYou, since = 1, planId = "plan-1"),
            alert("gone", AlertReason.Blocked, since = 0, sessionId = "nowhere"),
        )
        val items = SessionListModel.of(ClientState(listOf(withPlan))).waiting.items
        assertEquals(WaitingTarget.Session(withPlan.state.ref("s-e1")), items[0].target)
        val sheet = items[1].target as WaitingTarget.Escalation
        assertEquals(InboxAnswer.Choose, sheet.item.answer)
        assertTrue(sheet.item.blocking)
        assertEquals(WaitingTarget.Plan("e1", TestFixtures.P1, "plan-1"), items[2].target)
        assertEquals(WaitingTarget.Nothing, items[3].target)
        assertEquals(SessionBlockReason.UsageLimit, items[3].alert.blockReason)
        assertEquals(sheet.item, SessionListModel.of(ClientState(listOf(withPlan))).decision("e1", "d1"))
    }

    @Test
    fun anActionIsAnsweredDone() {
        val action = escalation.copy(kind = DecisionKind.Action)
        val engine = engine("e1").withKoe(decisions = listOf(action)).waiting(alert("esc", AlertReason.Escalation, since = 1, decisionId = "d1"))
        val item = SessionListModel.of(ClientState(listOf(engine))).decision("e1", "d1")
        assertEquals(InboxAnswer.Done, item?.answer)
        assertNull(SessionListModel.of(ClientState(listOf(engine))).decision("e1", "other"))
    }

    @Test
    fun aBlockShowsWhenItsSessionCanBeUsedAgain() {
        val blocked = TestFixtures.session("limit", name = "web").copy(
            state = SessionState.WaitingForUser,
            waitingFor = SessionWait(SessionWaitKind.Blocked, WaitSignal.Engine, reason = SessionBlockReason.UsageLimit, retryAt = 9_000),
        )
        val engine = TestFixtures.engine("e1", sessions = listOf(blocked, TestFixtures.session("q")))
            .waiting(
                alert("block", AlertReason.Blocked, since = 2, sessionId = "limit"),
                alert("question", AlertReason.Question, since = 1, sessionId = "q"),
            )
        val items = SessionListModel.of(ClientState(listOf(engine))).waiting.items
        assertEquals(listOf(9_000L, null), items.map { it.retryAt })
        // A block whose session is not loaded has no `retry_at` to show; its reason still does.
        val alone = engine.copy(state = engine.state.copy(sessions = emptyMap()))
        assertEquals(listOf<Long?>(null, null), SessionListModel.of(ClientState(listOf(alone))).waiting.items.map { it.retryAt })
    }
}
