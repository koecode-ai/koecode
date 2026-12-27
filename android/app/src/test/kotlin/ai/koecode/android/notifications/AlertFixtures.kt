// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertFamily
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.AlertReply
import ai.koecode.koewire.AlertReplyKind
import ai.koecode.koewire.AlertReplyOption
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Text

/** Alerts as the engine sends them, for the tests of the notifications and of push. */
internal object AlertFixtures {
    /** A session asking for permission to run `Bash: ls`, answerable from the notification. */
    fun permission(id: String = "a1", session: String = "s1", since: Long = 42) = Alert(
        id = id,
        family = AlertFamily.NeedsYou,
        reason = AlertReason.Permission,
        title = Text(code = "push_title", args = mapOf("title" to KoeValue.Str("Web")), text = "Web"),
        body = Text(code = "alert_permission", args = mapOf("request" to KoeValue.Str("Bash: ls")), text = "Asks permission: Bash: ls"),
        since = since,
        sessionId = session,
        reply = AlertReply(kind = AlertReplyKind.Permission, requestId = "r-toolu_1"),
    )

    /** A session that ended its turn (informational alert). */
    fun turnEnded(id: String = "t1", session: String = "s1") = Alert(
        id = id,
        family = AlertFamily.InformsYou,
        reason = AlertReason.TurnEnded,
        title = Text(code = "push_title", args = mapOf("title" to KoeValue.Str("Web")), text = "Web"),
        body = Text(code = "alert_turn_ended", text = "Finished its turn."),
        since = 50,
        sessionId = session,
    )

    /** A session's question with [options], answerable from the notification while it has 3 or fewer. */
    fun question(id: String = "q-alert", session: String = "s1", options: List<String>) = Alert(
        id = id,
        family = AlertFamily.NeedsYou,
        reason = AlertReason.Question,
        title = Text(code = "push_title", args = mapOf("title" to KoeValue.Str("Web")), text = "Web"),
        body = Text(code = "alert_question", text = "Asks you a question."),
        since = 60,
        sessionId = session,
        reply = AlertReply(kind = AlertReplyKind.Question, requestId = "q1", options = options.map { AlertReplyOption(it) }),
    )

    /** Koe's escalation on a series of plans: the engine's two options and one of Koe's. */
    fun escalation(id: String = "e-alert") = Alert(
        id = id,
        family = AlertFamily.Escalation,
        reason = AlertReason.Escalation,
        title = Text(code = "koe_title", text = "Koe"),
        body = Text(code = "alert_escalation", text = "Koe needs you."),
        since = 70,
        decisionId = "d1",
        reply = AlertReply(
            kind = AlertReplyKind.Decision,
            options = listOf(AlertReplyOption("Approve the series", id = "approve_series"), AlertReplyOption("Not yet", id = "not_yet"), AlertReplyOption("Ask me tomorrow")),
        ),
    )

    /** Koe's «Te toca»: an action the user marks done. */
    fun action(id: String = "x-alert") = Alert(
        id = id,
        family = AlertFamily.Escalation,
        reason = AlertReason.Escalation,
        title = Text(code = "koe_title", text = "Koe"),
        body = Text(code = "alert_escalation", text = "Your turn: sign the release."),
        since = 80,
        decisionId = "d2",
        reply = AlertReply(kind = AlertReplyKind.Action),
    )
}
