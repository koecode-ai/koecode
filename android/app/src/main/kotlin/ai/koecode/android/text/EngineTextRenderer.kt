// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.text

import ai.koecode.android.R
import ai.koecode.koewire.CatalogText
import ai.koecode.koewire.Text
import androidx.annotation.StringRes
import androidx.annotation.VisibleForTesting
import java.text.NumberFormat
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

/** An argument of a catalog text, by its kind in texts.yaml. */
internal sealed interface EngineTextArg {
    /** `string`: free text (a command, a name, what an agent wrote), shown as it came. */
    data class Plain(val value: String) : EngineTextArg

    /** `int`: in the digits of the language, without grouping (an exit status, a task number). */
    data class Number(val value: Long) : EngineTextArg

    /** `duration_ms`: a duration in milliseconds, in the units of the language. */
    data class Duration(val millis: Long) : EngineTextArg

    /** `time_ms`: a time (unix ms), as a date and time of the language in the phone's time zone. */
    data class Time(val millis: Long) : EngineTextArg

    /** `text`: a nested text, resolved in the same language. */
    data class Nested(val text: CatalogText) : EngineTextArg

    /** `text_list`: nested texts, each resolved and joined with the separator of the language. */
    data class NestedList(val texts: List<CatalogText>) : EngineTextArg
}

/** A known code: its string resource (engine_text_<code>) and its arguments in the order of their markers. */
internal class EngineTextTemplate(@StringRes val resource: Int, val args: List<EngineTextArg>) {
    constructor(@StringRes resource: Int, vararg args: EngineTextArg) : this(resource, args.toList())

    companion object
}

/**
 * Turns a [Text] into what a person reads, in the language of [locale]: the translation of its code (a string
 * resource, read through [string]) with its arguments formatted for that language, or its English fallback
 * (`text`) for a code this app does not know or whose arguments do not fit the catalog. A nested text whose code
 * is unknown, or whose arguments do not fit, is its own fallback inside its translated parent. It never throws.
 *
 * Pure Kotlin over [string] so that the JVM tests resolve texts with the real strings and the engine's texts the
 * build generated.
 */
internal class EngineTextRenderer(
    private val locale: Locale,
    private val zone: ZoneId,
    /** The string resource [Int] as written for the language (a format, not yet formatted). */
    private val string: (Int) -> String,
) {
    /**
     * [text] in the language, or [generic] (the place's own text, e.g. «Error») when it comes out blank: an unknown
     * code whose fallback is empty must not leave the place empty.
     */
    fun render(text: Text, generic: (() -> String)? = null): String {
        val rendered = try {
            render(CatalogText.of(text))
        } catch (_: RuntimeException) {
            // A translation that does not format (the coverage test keeps them right) or a resource that is
            // missing: the English the engine wrote.
            text.text
        }
        return if (generic != null && rendered.isBlank()) generic() else rendered
    }

    /** [text] in the language, or the string [generic] (the place's own text) when it comes out blank. */
    fun render(text: Text, @StringRes generic: Int): String = render(text) { string(generic) }

    /** [text], already typed by the catalog, in the language (a nested text of an alert, for instance). */
    fun render(text: CatalogText): String {
        if (text is CatalogText.Unknown) return text.text.text
        val template = checkNotNull(EngineTextTemplate.of(text)) { "no template for ${text.code}" }
        val args = template.args.map(::format)
        return String.format(locale, string(template.resource), *args.toTypedArray())
    }

    /** [arg] as it fills its marker. */
    @VisibleForTesting
    internal fun format(arg: EngineTextArg): String = when (arg) {
        is EngineTextArg.Plain -> arg.value
        is EngineTextArg.Number -> integer(arg.value)
        is EngineTextArg.Duration -> duration(arg.millis)
        is EngineTextArg.Time -> DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT)
            .withLocale(locale).withZone(zone).format(Instant.ofEpochMilli(arg.millis))
        is EngineTextArg.Nested -> render(arg.text)
        is EngineTextArg.NestedList -> arg.texts.joinToString(string(R.string.engine_list_separator)) { render(it) }
    }

    /**
     * Like the engine's English fallback, in the units of the language: milliseconds under a second, otherwise
     * the days, hours, minutes and seconds that are not zero, truncated to the second («2 min 30 s»).
     */
    private fun duration(millis: Long): String {
        val sign = if (millis < 0) "-" else ""
        if (millis > -1000 && millis < 1000) return sign + unit(R.string.engine_duration_milliseconds, Math.abs(millis))
        var seconds = Math.abs(millis / 1000)
        val parts = DURATION_UNITS.mapNotNull { (unitSeconds, resource) ->
            val count = seconds / unitSeconds
            seconds -= count * unitSeconds
            if (count > 0) unit(resource, count) else null
        }
        return sign + parts.joinToString(" ")
    }

    private fun unit(@StringRes resource: Int, count: Long): String = String.format(locale, string(resource), integer(count))

    /** [value] in the digits of the language, without a thousands separator («exit status 12345», «Step #1234»). */
    private fun integer(value: Long): String =
        NumberFormat.getIntegerInstance(locale).apply { isGroupingUsed = false }.format(value)

    private companion object {
        val DURATION_UNITS = listOf(
            86_400L to R.string.engine_duration_days,
            3_600L to R.string.engine_duration_hours,
            60L to R.string.engine_duration_minutes,
            1L to R.string.engine_duration_seconds,
        )
    }
}
