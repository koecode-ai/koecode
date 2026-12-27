// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.speech

import ai.koecode.text.MarkdownText

/**
 * The text that goes to the TTS, from what voice is asked to read (Swift's
 * `MarkdownSanitizer.stripTagsForSpeech`, which `SharedTTSService.speak` applies to everything it reads). The
 * agent's words lose their markdown first ([MarkdownText.plain]).
 */
object SpeechText {
    private val TAG = Regex("""<(/?[A-Za-z][^<>]*)>""")

    /**
     * [text] with every `<tag>`-like run reduced to its name (`<b>` → `b`, `</div>` → `/div`), as Swift does:
     * a TTS engine may stop at the first bracket, and keeping the name reads naturally.
     */
    fun stripTags(text: String): String = TAG.replace(text) { it.groupValues[1] }
}
