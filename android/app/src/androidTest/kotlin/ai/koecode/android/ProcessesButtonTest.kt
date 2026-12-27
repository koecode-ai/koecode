// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.processes.ProcessSummary
import ai.koecode.android.feature.sessions.ProcessesButton
import ai.koecode.ui.theme.KoeCodeTheme
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The processes icon of a project's bar: its badge is drawn whole. */
@RunWith(AndroidJUnit4::class)
class ProcessesButtonTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun theBadgeIsWholeWithOneAndTwoDigits() {
        var running by mutableIntStateOf(3)
        var badge = Color.Unspecified
        compose.setContent {
            KoeCodeTheme(darkTheme = false) {
                badge = MaterialTheme.colorScheme.error
                Box(Modifier.testTag(ROOT).background(MaterialTheme.colorScheme.surface).padding(8.dp)) {
                    ProcessesButton(ProcessSummary(running = running), onClick = {})
                }
            }
        }
        for (shown in listOf(3, 12)) {
            running = shown
            compose.waitForIdle()
            val pixels = compose.onNodeWithTag(ROOT).captureToImage().toPixelMap()
            // Whole, a capsule is as wide in its upper half as in its lower one.
            val rows = (0 until pixels.height).filter { y -> (0 until pixels.width).any { x -> pixels[x, y] == badge } }
            fun rightEnd(y: Int) = (0 until pixels.width).last { x -> pixels[x, y] == badge }
            val inset = rows.size / 5
            assertEquals("$shown", rightEnd(rows.last() - inset).toFloat(), rightEnd(rows.first() + inset).toFloat(), 1f)
        }
    }

    private companion object {
        const val ROOT = "root"
    }
}
