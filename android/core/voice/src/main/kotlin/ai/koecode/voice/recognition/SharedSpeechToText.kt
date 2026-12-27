// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.recognition

import java.util.Locale

/**
 * A recognizer lent to whoever needs it at once (voice mode, the voice test, the debug commands): each
 * [prepare] that returns is a loan, each [release] gives one back, and [inner] is freed only when the last
 * loan is given back. Leaving the voice test does not free the recognizer voice mode is using, and voice
 * mode's release, which comes late (off its thread), does not free the one the test has just prepared.
 *
 * The rule for its users: every [prepare] that returns is paired with exactly one [release]; a [prepare]
 * that throws or is cancelled takes no loan. A release with no loan out does nothing.
 *
 * A [prepare] in progress counts as a loan from its start, so a release can never free [inner] while it
 * loads; one that fails gives its loan back, and frees what it loaded if nobody else holds one. [close]
 * shuts [inner] down for good, whatever is lent.
 */
class SharedSpeechToText(private val inner: SpeechToText) : SpeechToText by inner {
    // Guarded by this object, as is every inner.release() it decides.
    private var loans = 0

    override suspend fun prepare(locale: Locale) {
        synchronized(this) { loans++ }
        try {
            inner.prepare(locale)
        } catch (e: Throwable) {
            giveBack()
            throw e
        }
    }

    override fun release() = giveBack()

    private fun giveBack() = synchronized(this) {
        if (loans == 0) return
        loans--
        // Under the lock: a prepare that starts now waits for this release, then loads again.
        if (loans == 0) inner.release()
    }

    override fun close() = inner.close()
}

/** These recognizers, each lent through a [SharedSpeechToText]. */
fun List<SpeechToText>.shared(): List<SpeechToText> = map(::SharedSpeechToText)
