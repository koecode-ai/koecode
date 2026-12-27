// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** A text file as the viewer lays it out. */
class ReadFileTest {
    @Test
    fun aMinifiedLineIsCutToWhatTheViewerShows() {
        val text = ReadFile.Text.of("short\n" + "x".repeat(2_000_000) + "\n")
        assertEquals("short", text.lines[0])
        assertTrue(text.lines[1].length <= ReadFile.Text.MAX_COLUMNS + 1)
        assertTrue(text.lines[1].endsWith("…"))
        assertEquals(ReadFile.Text.MAX_COLUMNS + 1, text.longest)
    }
}
