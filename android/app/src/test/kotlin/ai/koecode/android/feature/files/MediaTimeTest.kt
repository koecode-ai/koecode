// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import org.junit.Assert.assertEquals
import org.junit.Test

/** The times of the video and audio players. */
class MediaTimeTest {
    @Test
    fun minutesAndSeconds() {
        assertEquals("0:00", mediaTime(0))
        assertEquals("0:07", mediaTime(7_999))
        assertEquals("12:34", mediaTime((12 * 60 + 34) * 1000L))
    }

    @Test
    fun hoursWhenThereAreAny() {
        assertEquals("1:02:03", mediaTime((3600 + 2 * 60 + 3) * 1000L))
    }

    @Test
    fun neverNegative() {
        // MediaPlayer gives -1 for a length it does not know.
        assertEquals("0:00", mediaTime(-1))
    }
}
