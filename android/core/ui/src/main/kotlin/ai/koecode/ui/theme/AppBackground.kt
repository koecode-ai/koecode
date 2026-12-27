// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.ui.theme

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

/**
 * The app's background, as the iPhone draws it (apple/Shared/Views/AppBackground.swift): the theme's background
 * with a blue glow from the top-left corner (15 %, 400 pt) and a purple one from the bottom-right (10 %, 350 pt),
 * blue and purple being the scheme's primary and secondary (iOS's systemBlue and systemPurple).
 */
@Composable
fun Modifier.appBackground(): Modifier {
    val colors = MaterialTheme.colorScheme
    val base = colors.background
    val blue = colors.primary.copy(alpha = 0.15f)
    val purple = colors.secondary.copy(alpha = 0.10f)
    return drawBehind {
        drawRect(base)
        drawRect(Brush.radialGradient(listOf(blue, Color.Transparent), center = Offset.Zero, radius = 400.dp.toPx()))
        drawRect(
            Brush.radialGradient(listOf(purple, Color.Transparent), center = Offset(size.width, size.height), radius = 350.dp.toPx()),
        )
    }
}

/**
 * A screen of the app: Material's [Scaffold] on the [appBackground], the same on every screen (the iPhone puts
 * it under its whole navigation stack). Each screen draws it, so screens fading into each other never show
 * through.
 */
@Composable
fun KcScaffold(
    modifier: Modifier = Modifier,
    topBar: @Composable () -> Unit = {},
    bottomBar: @Composable () -> Unit = {},
    snackbarHost: @Composable () -> Unit = {},
    content: @Composable (PaddingValues) -> Unit,
) {
    Scaffold(
        modifier = modifier.appBackground(),
        topBar = topBar,
        bottomBar = bottomBar,
        snackbarHost = snackbarHost,
        containerColor = Color.Transparent,
        contentColor = MaterialTheme.colorScheme.onBackground,
        content = content,
    )
}

