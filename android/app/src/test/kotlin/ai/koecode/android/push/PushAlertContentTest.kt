// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.android.R
import ai.koecode.android.notifications.AlertFixtures
import ai.koecode.android.text.AppStrings
import ai.koecode.koewire.Alert
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Text
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * The iPhone's rules (PushAlertContentBuilder) for what an alert shows, in the app's language: the same piece for the
 * connection and for push.
 */
class PushAlertContentTest {
    private val spanish = PushAlertContentBuilder(AppStrings.spanish, AppStrings.spanishString(R.string.push_test_alert_title))
    private val english = PushAlertContentBuilder(AppStrings.english, "Test alert")

    private fun alert(body: Text, title: String? = "Plan «Dark mode»"): Alert = AlertFixtures.turnEnded().copy(
        body = body,
        title = title?.let { Text("push_title", mapOf("title" to KoeValue.Str(it)), it) } ?: Text("later_code", text = ""),
    )

    @Test
    fun `the title is the engine's as it is and the body its alert code in the app's language`() {
        val permission = spanish.build(AlertFixtures.permission())
        assertEquals(PushAlertContent("Web", "Pide permiso: Bash: ls", catalog = true), permission)
        assertEquals(PushAlertContent("Web", "Asks for permission: Bash: ls", catalog = true), english.build(AlertFixtures.permission()))
        val turn = spanish.build(AlertFixtures.turnEnded())
        assertEquals(AppStrings.spanishString(R.string.engine_text_alert_turn_ended), turn?.body)
        assertEquals("Modo oscuro «v2»", spanish.build(alert(Text("alert_turn_ended", text = "Finished"), title = "Modo oscuro «v2»"))?.title)
    }

    @Test
    fun `a question shows Koe's note`() {
        val noted = Text(
            "alert_question_note",
            mapOf("question" to KoeValue.Str("Which fixture?"), "note" to KoeValue.Str("I'd pick staging")),
            "Asks: Which fixture? Koe's note: I'd pick staging",
        )
        assertEquals("Pregunta: Which fixture? Nota de Koe: I'd pick staging", spanish.build(alert(noted))?.body)
    }

    @Test
    fun `the test alert has the app's title`() {
        val test = spanish.build(alert(Text("alerts_test_push", mapOf("engine" to KoeValue.Str("MacBook")), "The engine “MacBook” can alert you")))
        assertEquals(
            PushAlertContent("Aviso de prueba", "El motor «MacBook» puede avisarte en este dispositivo: si ves esto, los avisos funcionan.", catalog = true),
            test,
        )
    }

    @Test
    fun `what does not fit, or a code the app does not know, gives the engine's English`() {
        val missingArg = Text("alert_question_note", mapOf("question" to KoeValue.Str("Which?")), "Asks: Which? Koe's note: staging")
        assertEquals(PushAlertContent("Plan «Dark mode»", "Asks: Which? Koe's note: staging", catalog = false), spanish.build(alert(missingArg)))
        val unknown = Text("some_later_code", text = "Something new")
        assertEquals(PushAlertContent("Plan «Dark mode»", "Something new", catalog = false), spanish.build(alert(unknown)))
        assertNull("nothing at all to show", spanish.build(alert(Text("later_code", text = ""), title = null)))
    }
}
