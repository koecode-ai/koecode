// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.pairing

import android.util.Size
import androidx.camera.core.FocusMeteringAction
import androidx.camera.core.SurfaceOrientedMeteringPointFactory
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.click
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

class QrScannerTest {
    @get:Rule val compose = createComposeRule()

    @Test fun requestsHdAnalysis() {
        assertEquals(Size(1280, 720), qrAnalysis().resolutionSelector?.resolutionStrategy?.boundSize)
    }

    @Test fun focusesAtTheTappedPreviewPoint() {
        val factory = SurfaceOrientedMeteringPointFactory(400f, 200f)
        val actions = mutableListOf<FocusMeteringAction>()
        compose.setContent {
            Box(Modifier.fillMaxSize().tapToFocus(factory) { actions.add(it) })
        }
        compose.onRoot().performTouchInput { click(Offset(100f, 150f)) }
        compose.runOnIdle {
            val point = actions.single().meteringPointsAf.single()
            assertEquals(0.25f, point.x, 0.001f)
            assertEquals(0.75f, point.y, 0.001f)
        }
    }
}
