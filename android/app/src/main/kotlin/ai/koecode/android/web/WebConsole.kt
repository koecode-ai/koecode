// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

/** A message the page wrote to its console, or an uncaught error (the wire's `ConsoleLogEntry`). */
data class ConsoleEntry(
    /** `log`, `info`, `warn`, `error`, `debug`… as the page's script sends it. */
    val level: String,
    val message: String,
    /** When the page wrote it, in milliseconds since 1970 (unix-ms). */
    val timestamp: Long,
)

/**
 * The console of one session's web view: the newest [capacity] entries, oldest
 * first, as the iPhone's buffer (`WebViewInterceptorScripts.maxConsoleEntries`), each message cut at
 * [MAX_MESSAGE_CHARS] (a page logging its whole state on each render would fill memory). The page's script
 * writes it from the WebView's JavaScript thread and `webview.console_logs` reads it from another, so the
 * entries are taken under its lock and filtered outside it.
 */
class WebConsole(private val capacity: Int = MAX_ENTRIES) {
    private val entries = ArrayDeque<ConsoleEntry>()

    init {
        require(capacity > 0) { "capacity must be positive: $capacity" }
    }

    fun add(entry: ConsoleEntry) {
        val kept = if (entry.message.length > MAX_MESSAGE_CHARS) entry.copy(message = entry.message.take(MAX_MESSAGE_CHARS) + "…") else entry
        synchronized(this) {
            if (entries.size == capacity) entries.removeFirst()
            entries.addLast(kept)
        }
    }

    /**
     * The entries of [level] (any when null) whose message matches [pattern] somewhere (a regular
     * expression; one that does not compile is ignored, as the iPhone's), the newest [limit] of them,
     * oldest first; then, if [clear], the buffer is emptied (all of it, as the iPhone's).
     *
     * A [pattern] that takes longer than [PATTERN_TIME_MS] over the buffer (one that backtracks without end,
     * `(.*a){20}$`) throws [PatternTooSlow], the buffer left as it was.
     */
    fun read(level: String? = null, pattern: String? = null, limit: Int = DEFAULT_LIMIT, clear: Boolean = false): List<ConsoleEntry> {
        val regex = pattern?.let { runCatching { Regex(it) }.getOrNull() }
        val taken = synchronized(this) { entries.toList() }
        val until = System.nanoTime() + PATTERN_TIME_MS * 1_000_000
        val matching = taken.filter { entry ->
            (level == null || entry.level == level) && (regex == null || regex.containsMatchIn(Timed(entry.message, until)))
        }
        if (clear) synchronized(this) { entries.clear() }
        return matching.takeLast(limit.coerceAtLeast(0))
    }

    /** A [pattern][read] that did not end in time. */
    class PatternTooSlow : RuntimeException("pattern too slow")

    /** [text] for a regular expression that must end by [until] ([System.nanoTime]): it reads it char by char. */
    private class Timed(private val text: CharSequence, private val until: Long) : CharSequence {
        override val length: Int get() = text.length

        override fun get(index: Int): Char {
            if (System.nanoTime() > until) throw PatternTooSlow()
            return text[index]
        }

        override fun subSequence(startIndex: Int, endIndex: Int): CharSequence = Timed(text.subSequence(startIndex, endIndex), until)

        override fun toString(): String = text.toString()
    }

    @get:Synchronized
    val size: Int get() = entries.size

    companion object {
        /** The iPhone's cap, so a noisy page does not grow it without end. */
        const val MAX_ENTRIES = 1000

        /** `webview.console_logs` without `limit`. */
        const val DEFAULT_LIMIT = 200

        /** The longest message kept (the iPhone keeps any): 200 of them still fit a frame. */
        const val MAX_MESSAGE_CHARS = 8_192

        /** How long a pattern may take over the whole buffer. */
        const val PATTERN_TIME_MS = 500L
    }
}
