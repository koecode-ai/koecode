// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.ui.theme.SystemColor
import android.animation.ValueAnimator
import androidx.compose.animation.core.*
import androidx.compose.foundation.Canvas
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.unit.dp

@Composable
fun AttemptArc(modifier: Modifier, moving: Boolean = ValueAnimator.areAnimatorsEnabled()) {
    val rotation = if (moving) rememberInfiniteTransition(label = "connection").animateFloat(
        0f, 360f, infiniteRepeatable(tween(1100, easing = LinearEasing)), label = "rotation",
    ) else null
    val gray = SystemColor.Gray.current
    Canvas(modifier) {
        val width = 2.dp.toPx()
        val diameter = size.minDimension - width
        drawCircle(gray.copy(alpha = 0.18f), radius = diameter / 2, style = Stroke(width))
        drawArc(gray, (rotation?.value ?: 0f) - 90f, 360f * 0.38f, false, Offset(width / 2, width / 2),
            Size(diameter, diameter), style = Stroke(width, cap = StrokeCap.Round))
    }
}
