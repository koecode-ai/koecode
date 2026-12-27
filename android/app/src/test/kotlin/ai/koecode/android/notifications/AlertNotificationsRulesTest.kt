// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.android.R
import ai.koecode.android.navigation.AppLink
import ai.koecode.koewire.AlertFamily
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.AlertReply
import ai.koecode.koewire.AlertReplyKind
import ai.koecode.koewire.AlertReplyOption
import ai.koecode.state.PermissionDecision
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** How an alert is shown: its channel by family, what a tap opens, and which buttons it carries and what they answer. */
class AlertNotificationsRulesTest {
    private val permission = AlertFixtures.permission()

    @Test
    fun `only informational alerts use the second channel`() {
        assertEquals(NotificationChannels.ATTENTION, AlertNotifications.channelOf(permission))
        assertEquals(NotificationChannels.ATTENTION, AlertNotifications.channelOf(permission.copy(family = AlertFamily.Escalation, reason = AlertReason.Escalation)))
        assertEquals(NotificationChannels.ATTENTION, AlertNotifications.channelOf(permission.copy(family = AlertFamily.Unknown("later"))))
        assertEquals(NotificationChannels.ATTENTION, AlertNotifications.channelOf(AlertFixtures.turnEnded().copy(reason = AlertReason.Test)))
        assertEquals(NotificationChannels.TURNS, AlertNotifications.channelOf(AlertFixtures.turnEnded()))
        assertEquals(
            NotificationChannels.TURNS,
            AlertNotifications.channelOf(AlertFixtures.turnEnded().copy(reason = AlertReason.KoeMessage)),
        )
    }

    @Test
    fun `a tap opens its escalation, its plan, its session, or the list`() {
        assertEquals(AppLink.Session("e1", "s1"), AlertNotifications.linkOf("e1", permission))
        val plan = permission.copy(sessionId = "owner", planId = "p1", projectId = "pr1", reason = AlertReason.PlanNeedsYou)
        assertEquals(AppLink.Plan("e1", "pr1", "p1"), AlertNotifications.linkOf("e1", plan))
        val escalation = permission.copy(sessionId = null, decisionId = "d1", family = AlertFamily.Escalation)
        assertEquals(AppLink.Escalation("e1", "d1"), AlertNotifications.linkOf("e1", escalation))
        // An escalation about a plan opens the escalation, not the plan.
        val aboutPlan = escalation.copy(sessionId = "owner", planId = "p1", projectId = "pr1", reason = AlertReason.Escalation)
        assertEquals(AppLink.Escalation("e1", "d1"), AlertNotifications.linkOf("e1", aboutPlan))
        assertEquals(AppLink.Plan("e1", "pr1", "p1"), AlertNotifications.linkOf("e1", aboutPlan.copy(decisionId = " ")))
        assertEquals(AppLink.Sessions, AlertNotifications.linkOf("e1", permission.copy(sessionId = " ")))
    }

    @Test
    fun `the links round-trip`() {
        listOf(AppLink.Plan("e 1", "pr1", "p1"), AppLink.Sessions, AppLink.Session("e1", "s1"), AppLink.Escalation("e 1", "d/1")).forEach {
            assertEquals(it, AppLink.parse(it.uri))
        }
    }

    @Test
    fun `a permission has Permitir and Rechazar, no Abrir, and neither asks to unlock`() {
        val buttons = AlertNotifications.buttonsOf(permission)
        assertEquals(
            listOf(
                AlertButton(ButtonLabel.Resource(R.string.allow), AlertAnswer.Permission("s1", "r-toolu_1", PermissionDecision.Allow), needsUnlock = false),
                AlertButton(ButtonLabel.Resource(R.string.deny), AlertAnswer.Permission("s1", "r-toolu_1", PermissionDecision.Deny), needsUnlock = false),
            ),
            buttons,
        )
    }

    @Test
    fun `a permission without its request or its session has no buttons`() {
        assertEquals(emptyList<AlertButton>(), AlertNotifications.buttonsOf(permission.copy(reply = null)))
        assertEquals(emptyList<AlertButton>(), AlertNotifications.buttonsOf(permission.copy(reply = AlertReply(kind = AlertReplyKind.Permission))))
        assertEquals(emptyList<AlertButton>(), AlertNotifications.buttonsOf(permission.copy(sessionId = null)))
    }

    @Test
    fun `a question with up to three options has one button each, answering question_answer by its id`() {
        val buttons = AlertNotifications.buttonsOf(AlertFixtures.question(options = listOf("Yes", "No", "Later")))
        assertEquals(listOf("Yes", "No", "Later").map { ButtonLabel.Literal(it) }, buttons.map { it.label })
        assertEquals((0..2).map { AlertAnswer.Question("s1", "q1", it) }, buttons.map { it.answer })
        assertTrue(buttons.all { it.needsUnlock })
    }

    @Test
    fun `a question with four options, or none, or without its id, only opens`() {
        assertEquals(emptyList<AlertButton>(), AlertNotifications.buttonsOf(AlertFixtures.question(options = listOf("A", "B", "C", "D"))))
        assertEquals(emptyList<AlertButton>(), AlertNotifications.buttonsOf(AlertFixtures.question(options = emptyList())))
        val noId = AlertFixtures.question(options = listOf("A")).let { it.copy(reply = it.reply?.copy(requestId = null)) }
        assertEquals(emptyList<AlertButton>(), AlertNotifications.buttonsOf(noId))
    }

    @Test
    fun `an escalation's options answer decision_answer, the engine's own options in the app's words`() {
        val buttons = AlertNotifications.buttonsOf(AlertFixtures.escalation())
        assertEquals(
            listOf(ButtonLabel.Resource(R.string.alert_option_approve_series), ButtonLabel.Resource(R.string.alert_option_not_yet), ButtonLabel.Literal("Ask me tomorrow")),
            buttons.map { it.label },
        )
        assertEquals((0..2).map { AlertAnswer.Decision("d1", it) }, buttons.map { it.answer })
        assertTrue(buttons.all { it.needsUnlock })
        val four = AlertFixtures.escalation().let { it.copy(reply = it.reply?.copy(options = it.reply?.options.orEmpty() + AlertReplyOption("More"))) }
        assertEquals(emptyList<AlertButton>(), AlertNotifications.buttonsOf(four))
        assertEquals(emptyList<AlertButton>(), AlertNotifications.buttonsOf(AlertFixtures.escalation().copy(decisionId = null)))
    }

    @Test
    fun `an action has «Hecho», which asks to unlock`() {
        assertEquals(
            listOf(AlertButton(ButtonLabel.Resource(R.string.done), AlertAnswer.Decision("d2", null), needsUnlock = true)),
            AlertNotifications.buttonsOf(AlertFixtures.action()),
        )
        assertEquals(emptyList<AlertButton>(), AlertNotifications.buttonsOf(AlertFixtures.turnEnded()))
        assertEquals(
            emptyList<AlertButton>(),
            AlertNotifications.buttonsOf(permission.copy(reply = AlertReply(kind = AlertReplyKind.Unknown("later")))),
        )
    }

    @Test
    fun `what a button carries reads back the same, and an incomplete one is refused`() {
        val actions = listOf(
            AlertAction("e1", "a1", AlertAnswer.Permission("s1", "r-toolu_1", PermissionDecision.Deny)),
            AlertAction("e1", "a2", AlertAnswer.Question("s1", "q1", 2)),
            AlertAction("e 2", "a3", AlertAnswer.Decision("d1", 0)),
            AlertAction("e1", "a4", AlertAnswer.Decision("d2", null)),
        )
        actions.forEach { action -> assertEquals(action, AlertAction.from { action.extras()[it] }) }
        val question = actions[1].extras()
        assertNull(AlertAction.from { (question - "request_id")[it] })
        assertNull(AlertAction.from { (question + ("kind" to "later"))[it] })
        assertNull(AlertAction.from { (actions[2].extras() + ("option_index" to "x"))[it] })
        assertEquals(4, actions.map { it.extras() }.toSet().size)
    }

    @Test
    fun `a button carries its alert, so a process it started shows it again with its buttons when the answer fails`() {
        val alerts = listOf(permission, AlertFixtures.question(options = listOf("Yes", "No")), AlertFixtures.escalation(), AlertFixtures.action())
        alerts.forEach { alert ->
            AlertNotifications.buttonsOf(alert).forEach { button ->
                val pressed = AlertAction("e1", alert.id, button.answer, alert)
                // The broadcast of a cold process: only what the PendingIntent carried.
                val received = AlertAction.from { pressed.extras()[it] }!!
                assertEquals(pressed, received)
                // Nothing in this process, nothing in the engine's state (its short connection failed).
                val again = AlertNotifications.alertOf(received, shown = null) { null }
                assertEquals(alert, again)
                assertTrue(AlertNotifications.afterAnswer(AnswerOutcome.NotConnected).buttonsAgain)
                assertEquals(AlertNotifications.buttonsOf(alert), AlertNotifications.buttonsOf(again!!))
            }
        }
        // What this process showed, or the engine's state, wins over what the button carried.
        val newer = permission.copy(since = 99)
        val pressed = AlertAction("e1", permission.id, AlertNotifications.buttonsOf(permission).first().answer, permission)
        assertEquals(newer, AlertNotifications.alertOf(pressed, shown = newer) { null })
        assertEquals(newer, AlertNotifications.alertOf(pressed, shown = null) { newer })
        // A carried alert that does not read back, or names another alert, is left out; the answer still goes.
        val extras = pressed.extras()
        assertEquals(pressed.copy(alert = null), AlertAction.from { (extras + ("alert" to "{not json"))[it] })
        assertEquals(pressed.copy(alert = null), AlertAction.from { (extras + ("alert_id" to "other"))[it] }?.copy(alertId = permission.id))
        // The alert is not part of the intent's data: the buttons of one notification stay told apart by their answers.
        assertEquals(extras.keys - "alert", AlertAction("e1", permission.id, pressed.answer).extras().keys)
    }

    @Test
    fun `after an answer it says what was answered, already answered, unconfirmed, or shows the alert again with the reason`() {
        val allow = AlertAnswer.Permission("s1", "t", PermissionDecision.Allow)
        val deny = AlertAnswer.Permission("s1", "t", PermissionDecision.Deny)
        assertEquals(AfterAnswer(R.string.notification_answer_allowed), AlertNotifications.afterAnswer(AnswerOutcome.Answered(allow)))
        assertEquals(AfterAnswer(R.string.notification_answer_denied), AlertNotifications.afterAnswer(AnswerOutcome.Answered(deny)))
        assertEquals(
            AfterAnswer(R.string.notification_answer_sent),
            AlertNotifications.afterAnswer(AnswerOutcome.Answered(AlertAnswer.Question("s1", "q1", 0))),
        )
        assertEquals(
            AfterAnswer(R.string.notification_answer_sent),
            AlertNotifications.afterAnswer(AnswerOutcome.Answered(AlertAnswer.Decision("d1", null))),
        )
        assertEquals(AfterAnswer(R.string.alert_reply_settled), AlertNotifications.afterAnswer(AnswerOutcome.AlreadyAnswered))
        assertEquals(
            AfterAnswer(R.string.notification_answer_unconfirmed, namesEngine = true),
            AlertNotifications.afterAnswer(AnswerOutcome.Unconfirmed),
        )
        assertEquals(
            AfterAnswer(R.string.notification_answer_not_connected, namesEngine = true, buttonsAgain = true),
            AlertNotifications.afterAnswer(AnswerOutcome.NotConnected),
        )
        assertEquals(AfterAnswer(R.string.notification_answer_failed, buttonsAgain = true), AlertNotifications.afterAnswer(AnswerOutcome.Failed("x")))
    }
}
