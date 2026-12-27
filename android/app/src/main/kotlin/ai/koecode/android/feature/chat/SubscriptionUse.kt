// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.feature.sessions.SessionAgent
import ai.koecode.android.feature.sessions.agentId
import ai.koecode.koewire.Session
import ai.koecode.koewire.SubscriptionUsage
import ai.koecode.koewire.SubscriptionWarning
import ai.koecode.koewire.Text
import ai.koecode.koewire.UsageWindow
import ai.koecode.state.EngineView
import java.text.NumberFormat
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.time.temporal.ChronoUnit
import java.util.Locale

/**
 * The use of one agent's subscription as the chat shows it: the compact indicator shows the window the engine marks as
 * the one that limits the agent now ([binding]: `binding_window`, never picked by the app), the usage sheet every
 * window, the warning when one is near or at its limit, the [account] the windows are of (its label: the user's data,
 * shown and never logged) and when the engine last asked the agent ([checkedAt], ms); each null while the engine does
 * not tell it.
 */
data class SubscriptionStatus(
    val agent: SessionAgent,
    val windows: List<UsageWindow>,
    val binding: UsageWindow?,
    val alert: SubscriptionAlert?,
    val account: String? = null,
    val checkedAt: Long? = null,
) {
    /** How the indicator is coloured: used up at 100 % of the window that limits it, warning near a limit. */
    val level: SubscriptionLevel
        get() = when {
            (binding?.usedPercent ?: 0) >= SubscriptionUse.FULL_PERCENT -> SubscriptionLevel.Exhausted
            alert != null -> SubscriptionLevel.Warning
            else -> SubscriptionLevel.Normal
        }
}

/** The colour of the subscription indicator: neutral, amber near a limit, red used up. */
enum class SubscriptionLevel { Normal, Warning, Exhausted }

/** The warning of the status line: the engine's own, or the app's from [SubscriptionUse.WARNING_PERCENT]. */
sealed interface SubscriptionAlert {
    /** The engine's last `agents.subscription_warning` for the agent, while its window's period is still published. */
    data class Engine(val message: Text) : SubscriptionAlert

    /** No warning from the engine, but [window] is at [SubscriptionUse.WARNING_PERCENT] or past it. */
    data class Own(val window: UsageWindow) : SubscriptionAlert
}

/**
 * The subscription meter in the chat (`agents.subscription_usage`). Only what the engine publishes shows: nothing
 * while the agent has no window.
 */
object SubscriptionUse {
    /** From this percentage of a window the app warns by itself, as the engine does. */
    const val WARNING_PERCENT = 90L

    /** At this percentage the window is used up. */
    const val FULL_PERCENT = 100L

    /** The status of [session]'s agent on [engine]; null while there is nothing to show. */
    fun shown(engine: EngineView, session: Session): SubscriptionStatus? {
        val agentId = session.agentId ?: return null
        return all(engine, session).firstOrNull { it.agent.id == agentId }
    }

    /**
     * Every agent's status on [engine], as the usage sheet lists them: [session]'s agent first, then by catalogue id.
     * Empty until the meter is loaded.
     */
    fun all(engine: EngineView, session: Session): List<SubscriptionStatus> {
        val meter = engine.state.subscription ?: return emptyList()
        val catalog = engine.state.agentCatalog
        val first = session.agentId
        return meter.agents.keys.sortedWith(compareBy({ it != first }, { it }))
            .mapNotNull { id ->
                val agent = (if (id == first) SessionAgent.of(session, catalog) else null) ?: SessionAgent.named(id, catalog)
                status(agent, meter.of(id), meter.warningFor(id))
            }
    }

    /**
     * The status of [agent] with its [usage] and the engine's current [warning]; null when there is nothing true to
     * show: no window, or none with a percentage and no warning. Never a 0 % nor an estimate.
     */
    fun status(agent: SessionAgent, usage: SubscriptionUsage?, warning: SubscriptionWarning?): SubscriptionStatus? {
        val windows = usage?.windows.orEmpty()
        val alert = alert(windows, warning)
        if (windows.none { it.usedPercent != null } && alert == null) return null
        val binding = windows.firstOrNull { it.id == usage?.bindingWindow && it.usedPercent != null }
        return SubscriptionStatus(agent, windows, binding, alert, usage?.account?.label, usage?.checkedAt)
    }

    /**
     * The warning rule: the engine's warning when it still applies (it also covers an agent that says it is close
     * below 90 %); without it, the most used window at [WARNING_PERCENT] or past it; else none.
     */
    fun alert(windows: List<UsageWindow>, warning: SubscriptionWarning?): SubscriptionAlert? {
        if (warning != null) return SubscriptionAlert.Engine(warning.message)
        return windows.filter { (it.usedPercent ?: 0) >= WARNING_PERCENT }.maxByOrNull { it.usedPercent ?: 0 }
            ?.let { SubscriptionAlert.Own(it) }
    }
}

/**
 * The subscription's texts in [locale] and [zone], at [now], with the app's strings ([string]: `Resources.getString`) and
 * the engine's texts ([render]: the window labels and the engine's warning). Pure, so the JVM tests check them
 * against the real strings.xml.
 */
class SubscriptionTexts(
    private val locale: Locale,
    private val zone: ZoneId,
    private val now: Instant,
    private val string: (Int) -> String,
    private val render: (Text) -> String,
) {
    /**
     * The compact indicator: the limiting window's percentage and the time until it resets, «36% 6d 7h» (in Spanish
     * «36 % 6 d 7 h»); the percentage alone once the reset has passed or without one; null without a limiting window.
     */
    fun compact(status: SubscriptionStatus): String? {
        val window = status.binding ?: return null
        val used = window.usedPercent ?: return null
        val left = window.resetsAt?.let(::timeLeft) ?: return percent(used)
        return string(R.string.subscription_compact).format(locale, percent(used), left)
    }

    /** What TalkBack reads for the indicator: «Subscription usage: 36% 6d 7h». */
    fun compactDescription(status: SubscriptionStatus): String =
        string(R.string.subscription_compact_accessibility).format(locale, compact(status) ?: string(R.string.subscription_usage_title))

    /** «6d 7h», «3h 20m», «5m»: the two largest units until [millis], at least a minute; null once it has passed. */
    fun timeLeft(millis: Long): String? {
        val seconds = ChronoUnit.SECONDS.between(now, Instant.ofEpochMilli(millis))
        if (seconds <= 0) return null
        val minutes = maxOf(1L, seconds / SECONDS_A_MINUTE)
        val units = listOf(
            minutes / MINUTES_A_DAY to R.string.subscription_left_days,
            minutes / MINUTES_AN_HOUR % HOURS_A_DAY to R.string.subscription_left_hours,
            minutes % MINUTES_AN_HOUR to R.string.subscription_left_minutes,
        )
        return units.dropWhile { it.first == 0L }.take(2).filter { it.first > 0 }
            .joinToString(" ") { (value, unit) -> string(unit).format(locale, value) }
    }

    /**
     * A window's reset in the sheet, as the iPhone's: «Resets in 2d 13h · Thu, 26 Nov, 11:47 PM», the time alone when
     * it is today; «resets at…» alone once it has passed.
     */
    fun reset(window: UsageWindow): String? {
        val at = window.resetsAt ?: return null
        val left = timeLeft(at) ?: return resets(at)
        return string(R.string.usage_resets_in).format(locale, left, moment(at))
    }

    /** A moment in the sheet: the time alone today, «Thu, 26 Nov, 11:47 PM» another day. */
    fun moment(millis: Long): String {
        val at = Instant.ofEpochMilli(millis).atZone(zone)
        val time = DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).withLocale(locale).format(at)
        if (at.toLocalDate() == now.atZone(zone).toLocalDate()) return time
        return DateTimeFormatter.ofPattern(DAY_PATTERN, locale).format(at) + ", " + time
    }

    /** The warning: the engine's text, or the app's own with the window, its percentage and when it resets. */
    fun alert(alert: SubscriptionAlert): String = when (alert) {
        is SubscriptionAlert.Engine -> render(alert.message)
        is SubscriptionAlert.Own -> {
            val window = alert.window
            val used = window.usedPercent ?: 0
            val head = if (used >= SubscriptionUse.FULL_PERCENT) {
                string(R.string.subscription_limit_reached).format(locale, render(window.label))
            } else {
                string(R.string.subscription_warning_near).format(locale, render(window.label), percent(used))
            }
            listOfNotNull(head, window.resetsAt?.let(::resets)).joinToString(SEPARATOR)
        }
    }

    /** A window's name in the sheet: «5 h limit», «Weekly limit». */
    fun label(window: UsageWindow): String =
        string(R.string.subscription_window).format(locale, render(window.label)).replaceFirstChar { it.titlecase(locale) }

    /**
     * When the engine last asked the agent, as the iPhone's: «Checked just now», «Checked 3 min ago», «Checked 2 h
     * ago» within the day, else the moment.
     */
    fun checked(millis: Long): String {
        val minutes = maxOf(0L, ChronoUnit.MINUTES.between(Instant.ofEpochMilli(millis), now))
        return when {
            minutes < 1 -> string(R.string.subscription_checked_now)
            minutes < MINUTES_AN_HOUR -> string(R.string.subscription_checked_minutes).format(locale, minutes)
            minutes < MINUTES_A_DAY -> string(R.string.subscription_checked_hours).format(locale, minutes / MINUTES_AN_HOUR)
            else -> string(R.string.subscription_checked).format(locale, moment(millis))
        }
    }

    /** A whole percentage in the language: «45%» (in Spanish «45 %»). */
    fun percent(value: Long): String = NumberFormat.getPercentInstance(locale).format(value / 100.0)

    /**
     * When a window starts again: «resets at 6:00 PM» today, «resets Monday at 6:00 PM» within the week, with the date
     * further on.
     */
    fun resets(millis: Long): String {
        val at = Instant.ofEpochMilli(millis).atZone(zone)
        val time = DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).withLocale(locale).format(at)
        val days = ChronoUnit.DAYS.between(now.atZone(zone).toLocalDate(), at.toLocalDate())
        if (days <= 0) return string(R.string.subscription_resets_today).format(locale, time)
        val day = if (days < WEEK) {
            DateTimeFormatter.ofPattern("EEEE", locale).format(at)
        } else {
            DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale).format(at)
        }
        return string(R.string.subscription_resets_on).format(locale, day, time)
    }

    private companion object {
        const val SEPARATOR = " · "
        const val WEEK = 7L
        const val SECONDS_A_MINUTE = 60L
        const val MINUTES_AN_HOUR = 60L
        const val HOURS_A_DAY = 24L
        const val MINUTES_A_DAY = MINUTES_AN_HOUR * HOURS_A_DAY
        const val DAY_PATTERN = "EEE, d MMM"
    }
}
