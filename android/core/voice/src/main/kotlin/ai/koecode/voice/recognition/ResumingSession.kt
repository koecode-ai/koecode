// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.recognition

/**
 * One utterance for a recognizer whose session can end on its own before the audio does (the system recognizer: an
 * error, or `NO_MATCH` in a pause to think, mid-dictation). Its result then is kept, a new session [open]s for the
 * audio that follows, and at [finish] the results go out as one ([RecognitionResult.join]); partials show what was
 * kept followed by the current session's.
 *
 * - At [finish], a session opened after an early end that has heard nothing yet (no partial) and follows some kept
 *   text is cancelled and the kept text goes out at once: it would only add the silence at the end, after its
 *   recognizer's own wait.
 * - A session that fails within [quickFailureMs] of opening (a broken recognizer, not a pause) counts towards
 *   [MAX_QUICK_FAILURES_IN_A_ROW]: after that many in a row the rest of the audio is dropped and what was kept is the
 *   result at [finish]. A failure after a pause to think, however long, does not count.
 *
 * The audio between the end of a session and the opening of the next (a callback's hop, and the opening itself) is
 * lost: in the usual case, a pause, it is silence.
 *
 * **Threads.** The state is decided under [lock]; what that decides (opening, finishing or cancelling a session,
 * and [callback]) runs after the lock is released, so neither the recognizer nor the caller is ever called with it
 * held (they may call back into this session from another thread).
 */
class ResumingSession(
    private val open: (RecognitionCallback) -> RecognitionSession,
    private val callback: RecognitionCallback,
    private val quickFailureMs: Long = QUICK_FAILURE_MS,
    private val nowMs: () -> Long = { System.nanoTime() / 1_000_000 },
) : RecognitionSession {
    private val lock = Any()
    private val results = mutableListOf<RecognitionResult>()
    private var current: Piece? = null
    private var quickFailures = 0
    private var finished = false
    private var over = false

    init {
        val first = Piece(nowMs())
        synchronized(lock) { current = first }
        opening(first)
    }

    override fun write(samples: ShortArray) {
        val session = synchronized(lock) { current?.session?.takeIf { !over } } ?: return
        session.write(samples)
    }

    override fun finish() {
        val action: () -> Unit = synchronized(lock) {
            if (over || finished) return
            finished = true
            val piece = current ?: return@synchronized deliver()
            if (!piece.heard && RecognitionResult.transcribed(results).isNotEmpty()) {
                current = null
                val delivery = deliver()
                // Still opening: the opening cancels it, since it is no longer the current one.
                val session = piece.session
                return@synchronized {
                    delivery()
                    session?.cancel()
                }
            }
            // Still opening: the opening finishes it.
            val session = piece.session ?: return
            session::finish
        }
        action()
    }

    override fun cancel() {
        val session = synchronized(lock) {
            over = true
            current?.session.also { current = null }
        }
        session?.cancel()
    }

    /**
     * Opens [piece]'s session, already the current one, out of the lock; then, under it, catches up with what came
     * meanwhile: a [finish] (it finishes the session), a [cancel] or a [finish] that dropped it (it cancels it).
     * A session that cannot open (the recognizer was released, or could not start) leaves none current.
     */
    private fun opening(piece: Piece) {
        val session = try {
            open(piece)
        } catch (_: Exception) {
            null
        }
        val action: (() -> Unit)? = synchronized(lock) {
            when {
                session == null -> {
                    if (current !== piece) return@synchronized null
                    current = null
                    // A finish came while it was opening and waits for this session: what was kept goes out.
                    if (finished && !over) deliver() else null
                }
                else -> {
                    piece.session = session
                    when {
                        current !== piece -> if (piece.ended) null else session::cancel
                        finished -> session::finish
                        else -> null
                    }
                }
            }
        }
        action?.invoke()
    }

    /** Under [lock]: the utterance is over, and its result goes out (once) when the returned action runs. */
    private fun deliver(): () -> Unit {
        over = true
        val result = RecognitionResult.join(results)
        return { callback.onResult(result) }
    }

    private inner class Piece(private val openedMs: Long) : RecognitionCallback {
        /** Null while it opens. Under [lock]. */
        var session: RecognitionSession? = null

        /** It gave a partial: it heard speech. Under [lock]. */
        var heard = false

        /** It gave its result. Under [lock]. */
        var ended = false

        override fun onPartial(text: String) {
            val shown = synchronized(lock) {
                if (over || current !== this) return
                heard = true
                RecognitionResult.joined(RecognitionResult.transcribed(results).map { it.text } + text)
            }
            callback.onPartial(shown)
        }

        override fun onResult(result: RecognitionResult) {
            val action: () -> Unit = synchronized(lock) {
                ended = true
                if (over || current !== this) return
                results += result
                current = null
                if (finished) return@synchronized deliver()
                val quick = result is RecognitionResult.Failed && nowMs() - openedMs < quickFailureMs
                quickFailures = if (quick) quickFailures + 1 else 0
                // Ended before the audio did: the rest goes to a new session (or is dropped, see the class).
                if (quickFailures >= MAX_QUICK_FAILURES_IN_A_ROW) return
                val next = Piece(nowMs())
                current = next
                return@synchronized { opening(next) }
            }
            action()
        }
    }

    companion object {
        const val MAX_QUICK_FAILURES_IN_A_ROW = 3
        const val QUICK_FAILURE_MS = 1_000L
    }
}
