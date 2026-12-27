// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.speech

import kotlin.test.assertEquals
import kotlin.test.Test

/** Swift's `MarkdownSanitizer.stripTagsForSpeech`: tags lose their brackets, the rest reads as written. */
class SpeechTextTest {
    @Test
    fun `tags keep their name without the brackets`() {
        assertEquals("Usa el componente Button y cierra con /div.", SpeechText.stripTags("Usa el componente <Button> y cierra con </div>."))
    }

    @Test
    fun `comparisons are left as they are`() {
        val text = "Si a < b y b > 3, mira esto."
        assertEquals(text, SpeechText.stripTags(text))
    }

}
