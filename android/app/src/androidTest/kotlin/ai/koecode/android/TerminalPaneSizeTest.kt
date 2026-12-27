// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.terminal.EmulatorScreen
import ai.koecode.android.feature.terminal.TerminalPane
import ai.koecode.android.feature.terminal.TerminalScreen
import ai.koecode.koewire.PromptImage
import androidx.compose.foundation.layout.size
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The terminal's first size: with input, the key row is there from the
 * first layout, so the view measures itself once, at the size it keeps. If the row waited for
 * the view, the terminal would open 4 rows taller and the process would get a resize right after.
 */
@RunWith(AndroidJUnit4::class)
class TerminalPaneSizeTest {

    @get:Rule
    val compose = createComposeRule()

    @Test
    fun theTerminalIsMeasuredOnceWithItsKeyRow() {
        val measured = mutableListOf<Pair<Int, Int>>()
        val screen = EmulatorScreen(
            object : TerminalScreen.Input {
                override fun viewMeasured(cols: Int, rows: Int) {
                    measured += cols to rows
                }

                override fun typed(bytes: ByteArray) = Unit

                override val takesImages = false

                override fun pasted(count: Int, load: suspend () -> List<PromptImage>) = Unit
            },
        )
        compose.setContent {
            TerminalPane(screen = screen, input = true, onLink = {}, modifier = Modifier.size(360.dp, 600.dp))
        }
        compose.waitForIdle()

        assertEquals("one size, the one with the key row: $measured", 1, measured.size)
    }
}
