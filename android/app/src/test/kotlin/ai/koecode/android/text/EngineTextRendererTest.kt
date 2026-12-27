// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.text

import ai.koecode.koewire.CatalogText
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Text
import java.time.ZoneOffset
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** Resolving a [Text] with the app's real values/ (English) and values-es/ (Spanish) strings. */
class EngineTextRendererTest {
    private val english = AppStrings.english
    private val spanish = AppStrings.spanish

    @Test
    fun aKnownCodeIsTranslatedWithItsArgumentsInPlace() {
        val text = text(
            "agent_start_timeout",
            "agent" to str("Codex"), "timeout" to int(30_000), "error" to str("context deadline exceeded"),
            fallback = "The Codex server did not answer within 30s: context deadline exceeded",
        )

        assertEquals("El servidor de Codex no respondió en 30 s: context deadline exceeded", spanish.render(text))
        assertEquals("The Codex server did not answer within 30 s: context deadline exceeded", english.render(text))
    }

    @Test
    fun aStringArgumentGoesAsItCame() {
        val text = text("permission_message", "message" to str("rm -rf build/ %1\$s 100%"), fallback = "x")

        assertEquals("rm -rf build/ %1\$s 100%", spanish.render(text))
    }

    @Test
    fun anIntIsWrittenWithoutGrouping() {
        // An exit status, a task number, a count: an identifier more than a quantity, so no thousands separator.
        val text = text("agent_server_exited", "agent" to str("Claude"), "exit_code" to int(12_345), fallback = "x")

        assertEquals("El servidor de Claude terminó (estado de salida 12345)", spanish.render(text))
        assertEquals("The Claude server ended (exit status 12345)", english.render(text))
        assertEquals("-1", english.format(EngineTextArg.Number(-1)))
        assertEquals("1500 d", english.format(EngineTextArg.Duration(1_500L * 86_400_000)))
    }

    @Test
    fun aDurationIsWrittenInTheUnitsOfTheLanguage() {
        assertEquals("2 min 30 s", spanish.format(EngineTextArg.Duration(150_000)))
        assertEquals("450 ms", spanish.format(EngineTextArg.Duration(450)))
        assertEquals("1 d 1 h 1 min 1 s", english.format(EngineTextArg.Duration(90_061_999)))
        assertEquals("-2 min", english.format(EngineTextArg.Duration(-120_000)))
    }

    @Test
    fun aTimeIsADateAndTimeOfTheLanguage() {
        // 2026-11-13 09:05:00 UTC.
        val time = EngineTextArg.Time(1_794_560_700_000)

        val inEnglish = english.format(time)
        val inSpanish = spanish.format(time)

        assertTrue(inEnglish, inEnglish.contains("Nov") && inEnglish.contains("2026") && inEnglish.contains("9:05"))
        assertTrue(inSpanish, inSpanish.contains("nov") && inSpanish.contains("2026") && inSpanish.contains("9:05"))
        assertNotEquals(inEnglish, inSpanish)
    }

    @Test
    fun aNestedTextIsTranslatedInTheSameLanguage() {
        val text = text(
            "plan_stop_cut_off",
            "reason" to nested("permission_edit_file", "Edit file"),
            fallback = "Its agent was interrupted twice without finishing the step. The last time: Edit file",
        )

        assertEquals("Su agente se interrumpió dos veces sin terminar el paso. La última vez: Editar archivo", spanish.render(text))
        assertEquals("Its agent was interrupted twice without finishing the step. The last time: Edit file", english.render(text))
    }

    @Test
    fun aTextListIsJoinedWithTheSeparatorOfTheLanguage() {
        val list = EngineTextArg.NestedList(
            listOf(
                CatalogText.PermissionEditFile,
                CatalogText.PermissionWriteFile,
                CatalogText.Unknown(Text(code = "plan_step_future", text = "Future")),
            ),
        )

        assertEquals("Editar archivo, Escribir archivo, Future", spanish.format(list))
        assertEquals("Edit file, Write file, Future", english.format(list))
        assertEquals("", spanish.format(EngineTextArg.NestedList(emptyList())))
    }

    @Test
    fun anUnknownCodeIsItsEnglishFallback() {
        val text = Text(code = "some_future_code", text = "Something new happened.")

        assertEquals("Something new happened.", spanish.render(text))
    }

    @Test
    fun aKnownCodeWithAMissingArgumentIsItsFallback() {
        val text = text("agent_not_found", "agent" to str("Codex"), fallback = "Codex's codex command was not found")

        assertEquals("Codex's codex command was not found", spanish.render(text))
    }

    @Test
    fun aKnownCodeWithAnArgumentOfAnotherKindIsItsFallback() {
        val text = text(
            "agent_server_exited", "agent" to str("Claude"), "exit_code" to str("one"),
            fallback = "The Claude server ended (exit status one)",
        )

        assertEquals("The Claude server ended (exit status one)", spanish.render(text))
    }

    @Test
    fun aNestedTextOfAnUnknownCodeIsItsFallbackInsideItsTranslatedParent() {
        val text = text(
            "plan_stop_cut_off",
            "reason" to nested("plan_step_future", "Review"),
            fallback = "x",
        )

        assertEquals("Su agente se interrumpió dos veces sin terminar el paso. La última vez: Review", spanish.render(text))
    }

    @Test
    fun anEmptyFallbackOfAnUnknownCodeGivesThePlacesGenericText() {
        val text = Text(code = "some_future_code", text = "")

        assertEquals("", spanish.render(text))
        assertEquals("Error", spanish.render(text) { "Error" })
        assertEquals("Codex", spanish.render(text("agent_error", "message" to str("Codex"), fallback = "")) { "Error" })
    }

    @Test
    fun itNeverThrows() {
        val broken = EngineTextRenderer(Locale.ENGLISH, ZoneOffset.UTC) { "%1\$d" }
        val missing = EngineTextRenderer(Locale.ENGLISH, ZoneOffset.UTC) { throw IllegalStateException("no resource $it") }
        val text = text("agent_error", "message" to str("boom"), fallback = "boom (English)")

        assertEquals("boom (English)", broken.render(text))
        assertEquals("boom (English)", missing.render(text))
    }

    private companion object {
        fun nested(code: String, english: String): KoeValue = Text(code = code, text = english).toValue()
    }
}
