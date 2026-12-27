// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.TestFixtures
import ai.koecode.android.text.AppStrings
import ai.koecode.connection.patched
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionChanges
import ai.koecode.koewire.SessionUsage
import ai.koecode.koewire.UsageCost
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TokenUsageTest {

    private val english = UsageTexts(Locale.ENGLISH, AppStrings.englishString)
    private val spanish = UsageTexts(Locale.forLanguageTag("es-ES"), AppStrings.spanishString)

    private val full = SessionUsage(
        inputTokens = 10_200,
        outputTokens = 2_100,
        cacheReadTokens = 1_534_000,
        cacheWriteTokens = 48_000,
        model = "gpt-5.1-codex",
        contextTokens = 45_200,
        cost = UsageCost(amountMicros = 420_000, unit = "USD"),
    )

    /** A Claude Code session's usage: its tokens and how full its auto-compact window is, as it told it. */
    private val claude = SessionUsage(
        inputTokens = 10_200,
        outputTokens = 2_100,
        model = "claude-opus-4-7",
        contextTokens = 50_600,
        compactionWindowUsedPercent = 13,
    )

    private fun codex(usage: SessionUsage?): Session =
        TestFixtures.session("s").copy(provider = AgentProvider.Codex, usage = usage)

    private fun page(session: Session) =
        ChatPageModel.of(
            ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(session)))),
            SessionRef("e1", "s"),
        )!!

    // When the usage shows

    @Test
    fun `the usage shows only with something in it`() {
        assertEquals(full, page(codex(full)).usage)
        // Nothing reported yet, or an empty usage.
        assertNull(page(codex(null)).usage)
        assertNull(page(codex(SessionUsage())).usage)
        // Only a model is still something to show.
        assertEquals(SessionUsage(model = "m"), page(codex(SessionUsage(model = "m"))).usage)
    }

    @Test
    fun `the usage follows the session's patches, also the reset after a clear`() {
        val before = codex(SessionUsage(inputTokens = 1_000, outputTokens = 200))
        val grown = before.patched(
            rev = before.rev + 1,
            changes = SessionChanges.fromValue(KoeValue.Obj(mapOf("usage" to SessionUsage(inputTokens = 12_000, outputTokens = 300).toValue()))),
            unset = null,
        )
        assertEquals(12_000L, page(grown).usage?.inputTokens)
        // A clear: the engine takes the field away, and the usage goes.
        val cleared = grown.patched(rev = grown.rev + 1, changes = SessionChanges.fromValue(KoeValue.Obj(emptyMap())), unset = listOf("usage"))
        assertNull(page(cleared).usage)
        // Published at zero: still shown.
        val zero = grown.patched(
            rev = grown.rev + 1,
            changes = SessionChanges.fromValue(KoeValue.Obj(mapOf("usage" to SessionUsage(inputTokens = 0, outputTokens = 0).toValue()))),
            unset = null,
        )
        assertEquals(SessionUsage(inputTokens = 0, outputTokens = 0), page(zero).usage)
    }

    // The compact count

    @Test
    fun `counts in short`() {
        assertEquals("845", english.compact(845))
        assertEquals("1K", english.compact(1_000))
        assertEquals("12.3K", english.compact(12_345))
        assertEquals("999.9K", english.compact(999_940))
        // Rounding up to a thousand thousands goes to millions.
        assertEquals("1M", english.compact(999_960))
        assertEquals("1.5M", english.compact(1_534_000))
        assertEquals("12,3 mil", spanish.compact(12_345))
        assertEquals("1,5 M", spanish.compact(1_534_000))
    }

    // The context gauge

    @Test
    fun `the gauge is only the agent's own percentage of its auto-compact window`() {
        assertEquals(ContextGauge(0.13f, 13), TokenUsage.gauge(claude))
        assertEquals(ContextGauge(0.13f, 13), TokenUsage.gauge(SessionUsage(compactionWindowUsedPercent = 13)))
        assertNull("no usage", TokenUsage.gauge(null))
        assertNull("no context at all", TokenUsage.gauge(SessionUsage(inputTokens = 10)))
    }

    @Test
    fun `no gauge from the tokens alone, as Codex, ACP and OpenCode tell them`() {
        assertNull("the full Codex usage", TokenUsage.gauge(full))
        assertNull("the context's tokens alone", TokenUsage.gauge(SessionUsage(contextTokens = 4_500)))
    }

    @Test
    fun `the gauge's value is as told and its fill clamped`() {
        assertEquals(ContextGauge(1f, 104), TokenUsage.gauge(SessionUsage(compactionWindowUsedPercent = 104)))
        assertEquals(ContextGauge(0f, 0), TokenUsage.gauge(SessionUsage(compactionWindowUsedPercent = 0)))
        assertEquals(ContextGauge(1f, 100), TokenUsage.gauge(SessionUsage(compactionWindowUsedPercent = 100)))
        assertEquals("104%", english.percent(104))
    }

    @Test
    fun `the agent's percentage alone is something to show`() {
        val usage = SessionUsage(compactionWindowUsedPercent = 42)
        assertEquals(42L, page(codex(usage)).usage?.compactionWindowUsedPercent)
    }

    @Test
    fun `the gauge in words names the auto-compact window, with no zone`() {
        assertEquals("13% of the auto-compact window", english.gauge(ContextGauge(0.13f, 13)))
        assertEquals("13\u00A0% de la ventana de compactación", spanish.gauge(ContextGauge(0.13f, 13)))
        assertEquals("13%", english.percent(13))
        assertEquals("13\u00A0%", spanish.percent(13))
    }

    // The detail

    @Test
    fun `the detail lists every figure given, in order, the context as a count alone`() {
        assertEquals(
            listOf(
                UsageRow(R.string.usage_input, "10,200"),
                UsageRow(R.string.usage_output, "2,100"),
                UsageRow(R.string.usage_cache_read, "1,534,000"),
                UsageRow(R.string.usage_cache_write, "48,000"),
                UsageRow(R.string.usage_model, "gpt-5.1-codex"),
                UsageRow(R.string.usage_context, "45.2K"),
                UsageRow(R.string.usage_cost, "$0.42"),
            ),
            english.rows(full),
        )
        assertEquals(UsageRow(R.string.usage_context, "45,2 mil"), spanish.rows(full)[5])
        assertEquals(UsageRow(R.string.usage_input, "10.200"), spanish.rows(full)[0])
    }

    @Test
    fun `the auto-compact window's row and note only with the agent's percentage`() {
        val gauge = ContextGauge(0.13f, 13)
        assertEquals(
            listOf(
                UsageRow(R.string.usage_input, "10,200"),
                UsageRow(R.string.usage_output, "2,100"),
                UsageRow(R.string.usage_model, "claude-opus-4-7"),
                UsageRow(R.string.usage_context, "50.6K"),
                UsageRow(R.string.usage_compaction_window, "13% used", gauge),
            ),
            english.rows(claude),
        )
        assertEquals(
            listOf(
                UsageRow(R.string.usage_context, "50,6 mil"),
                UsageRow(R.string.usage_compaction_window, "13\u00A0% usado", gauge),
            ),
            spanish.rows(claude).takeLast(2),
        )
        assertEquals("The agent compacts before 100%, and also when the session has been idle for a while.", english.note(claude))
        assertEquals("El agente compacta antes del 100 %, y también cuando la sesión lleva un rato parada.", spanish.note(claude))
        // Codex: no row of the window, no note.
        assertFalse(english.rows(full).any { it.label == R.string.usage_compaction_window || it.gauge != null })
        assertNull(english.note(full))
        // The percentage alone still has its row.
        assertEquals(
            listOf(UsageRow(R.string.usage_compaction_window, "13% used", gauge)),
            english.rows(SessionUsage(compactionWindowUsedPercent = 13)),
        )
    }

    @Test
    fun `nothing in the detail is divided by a window`() {
        val old = SessionUsage(contextTokens = 45_200)
        assertEquals(listOf(UsageRow(R.string.usage_context, "45.2K")), english.rows(old))
        assertNull(english.note(old))
        assertTrue(english.rows(claude).none { "%" in it.value && it.label != R.string.usage_compaction_window })
    }

    @Test
    fun `a missing figure has no row, never a zero`() {
        assertEquals(
            listOf(UsageRow(R.string.usage_input, "500"), UsageRow(R.string.usage_output, "0")),
            english.rows(SessionUsage(inputTokens = 500, outputTokens = 0)),
        )
        // A blank model: no row.
        assertEquals(
            listOf(UsageRow(R.string.usage_context, "4.5K")),
            english.rows(SessionUsage(contextTokens = 4_500, model = " ")),
        )
    }

    /** The locale's own spacing (a no-break space) between amount and symbol, as `NumberFormat` writes it. */
    @Test
    fun `a cost in its currency or in credits`() {
        assertEquals("$0.42", english.cost(UsageCost(420_000, "USD")))
        assertEquals("€2.00", english.cost(UsageCost(2_000_000, "EUR")))
        assertEquals("2,00\u00A0€", spanish.cost(UsageCost(2_000_000, "eur")))
        // A few thousandths are kept.
        assertEquals("$0.0042", english.cost(UsageCost(4_200, "USD")))
        assertEquals("3.5 credits", english.cost(UsageCost(3_500_000, "credits")))
        assertEquals("3,5 créditos", spanish.cost(UsageCost(3_500_000, "credits")))
        // A unit that is not a currency goes as it came.
        assertEquals("7 points", english.cost(UsageCost(7_000_000, "points")))
    }
}
