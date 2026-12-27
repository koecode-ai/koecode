// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.feature.agents.modelName
import ai.koecode.android.feature.sessions.agentId
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionUsage
import ai.koecode.koewire.UsageCost
import ai.koecode.state.EngineView
import androidx.annotation.StringRes
import java.math.BigDecimal
import java.math.RoundingMode
import java.text.NumberFormat
import java.util.Currency
import java.util.Locale

/**
 * The tokens of a session's conversation (`Session.usage`): the context gauge under
 * the chat, and their detail in the usage sheet. Only what the agent reports shows; a missing figure is never a zero.
 */
object TokenUsage {

    /**
     * [session]'s usage as its chat shows it: null while the agent has reported
     * nothing yet (also after a clear: the engine takes the field away) or reported nothing to show.
     */
    fun shown(engine: EngineView, session: Session): SessionUsage? {
        val usage = session.usage?.takeIf { it.hasAnything } ?: return null
        val model = usage.model ?: return usage
        return usage.copy(model = engine.state.agentCatalog.modelName(session.agentId, model))
    }

    /**
     * The context gauge of [usage]: how full the agent's auto-compact window is, as the agent tells it
     * (`compaction_window_used_percent`, only Claude Code). Nothing else makes a gauge: never the tokens over a
     * window, so Codex, ACP and OpenCode sessions have none, and neither has Claude Code after `/compact` until its
     * next answer. No thresholds nor zones of ours: the figure shows as it came, neutral.
     */
    fun gauge(usage: SessionUsage?): ContextGauge? {
        val told = usage?.compactionWindowUsedPercent ?: return null
        return ContextGauge((told / FULL.toFloat()).coerceIn(0f, 1f), told)
    }

    private const val FULL = 100L

    private val SessionUsage.hasAnything: Boolean
        get() = inputTokens != null || outputTokens != null || cacheReadTokens != null || cacheWriteTokens != null ||
            !model.isNullOrBlank() || contextTokens != null || cost != null || compactionWindowUsedPercent != null
}

/**
 * How full the agent's auto-compact window is: [fraction] 0…1 for the bar (clamped), [percent] as the agent told it
 * for its text.
 */
data class ContextGauge(val fraction: Float, val percent: Long)

/**
 * One row of the usage detail: its label and its value, already formatted, and the [gauge] the sheet draws under it
 * (only the auto-compact window's row has one).
 */
data class UsageRow(@StringRes val label: Int, val value: String, val gauge: ContextGauge? = null)

/**
 * The usage's texts in [locale], with the app's strings ([string]: `Resources.getString`); pure, so the JVM tests
 * check them against the real strings.xml.
 */
class UsageTexts(private val locale: Locale, private val string: (Int) -> String) {

    /** The context gauge in words, as TalkBack reads it: «13% of the auto-compact window». */
    fun gauge(gauge: ContextGauge): String =
        string(R.string.usage_compaction_window_help).format(locale, percent(gauge.percent))

    /** A whole percentage in the language: «42%» (in Spanish «42 %»). */
    fun percent(value: Long): String = NumberFormat.getPercentInstance(locale).format(value / 100.0)

    /**
     * The detail's rows, in order: input, output, cache read, cache write, model, context, auto-compact window, cost;
     * only those given. The context is its count alone: nothing is divided by a window.
     */
    fun rows(usage: SessionUsage): List<UsageRow> = buildList {
        usage.inputTokens?.let { add(UsageRow(R.string.usage_input, exact(it))) }
        usage.outputTokens?.let { add(UsageRow(R.string.usage_output, exact(it))) }
        usage.cacheReadTokens?.let { add(UsageRow(R.string.usage_cache_read, exact(it))) }
        usage.cacheWriteTokens?.let { add(UsageRow(R.string.usage_cache_write, exact(it))) }
        usage.model?.takeIf { it.isNotBlank() }?.let { add(UsageRow(R.string.usage_model, it)) }
        usage.contextTokens?.let { add(UsageRow(R.string.usage_context, compact(it))) }
        TokenUsage.gauge(usage)?.let { gauge ->
            val used = string(R.string.usage_compaction_window_used).format(locale, percent(gauge.percent))
            add(UsageRow(R.string.usage_compaction_window, used, gauge))
        }
        usage.cost?.let { add(UsageRow(R.string.usage_cost, cost(it))) }
    }

    /** The note under the detail's rows when the auto-compact window shows: when the agent compacts. */
    fun note(usage: SessionUsage): String? =
        TokenUsage.gauge(usage)?.let { string(R.string.usage_compaction_window_note) }

    /** A count in short: «845», «12.3K», «1.2M» (in Spanish «12,3 mil»). */
    fun compact(count: Long): String {
        if (count < 1_000) return exact(count)
        val thousands = round1(count / 1_000.0)
        if (thousands < 1_000) return string(R.string.usage_count_thousands).format(locale, decimal(thousands))
        return string(R.string.usage_count_millions).format(locale, decimal(round1(count / 1_000_000.0)))
    }

    /** A count in full, grouped: «12,345» (in Spanish «12.345»). */
    fun exact(count: Long): String = NumberFormat.getIntegerInstance(locale).format(count)

    /**
     * A cost: in its currency («$0.42», «0,42 US$»), or in credits («3.5 credits»). A unit that is neither goes after
     * the amount as it came.
     */
    fun cost(cost: UsageCost): String {
        val amount = BigDecimal.valueOf(cost.amountMicros, 6)
        if (cost.unit.equals(CREDITS, ignoreCase = true)) {
            return string(R.string.usage_credits).format(locale, plain(amount))
        }
        val currency = runCatching { Currency.getInstance(cost.unit.uppercase(Locale.ROOT)) }.getOrNull()
            ?: return "${plain(amount)} ${cost.unit}"
        val format = NumberFormat.getCurrencyInstance(locale).apply {
            this.currency = currency
            val digits = currency.defaultFractionDigits.coerceAtLeast(0)
            minimumFractionDigits = digits
            // A cost of a few thousandths keeps them: «$0.0042», not «$0.00».
            maximumFractionDigits = maxOf(digits, SMALL_COST_DIGITS)
        }
        return format.format(amount)
    }

    private fun decimal(value: Double): String = NumberFormat.getNumberInstance(locale).apply {
        minimumFractionDigits = 0
        maximumFractionDigits = 1
    }.format(value)

    private fun plain(amount: BigDecimal): String = NumberFormat.getNumberInstance(locale).apply {
        minimumFractionDigits = 0
        maximumFractionDigits = SMALL_COST_DIGITS
    }.format(amount)

    private fun round1(value: Double): Double = BigDecimal.valueOf(value).setScale(1, RoundingMode.HALF_UP).toDouble()

    private companion object {
        const val CREDITS = "credits"
        const val SMALL_COST_DIGITS = 4
    }
}
