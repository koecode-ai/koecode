// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.ui

import android.os.SystemClock
import android.provider.Settings
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlin.math.floor
import kotlin.random.Random

/**
 * Koe, KoeCode's mascot: the pixel fox, static, in its own orange, drawn from [KoePixelArt], the Mac's art: at rest, its 15 rows at the top of a 16 x 16 square.
 *
 * Decorative: the text next to it says what matters. Any [size] stays crisp: each cell is the whole screen pixels
 * that fit, the grid centred in [size].
 */
@Composable
fun KoeFox(modifier: Modifier = Modifier, size: Dp = 96.dp) {
    Canvas(modifier = modifier.size(size)) {
        val cell = floor(this.size.minDimension / KoePixelArt.COLUMNS).coerceAtLeast(1f)
        val side = cell * KoePixelArt.COLUMNS
        drawGrid(RestingGrid, cell, Offset(floor((this.size.width - side) / 2), floor((this.size.height - side) / 2)))
    }
}

/** The static fox: at rest without paws, its headroom row left out. */
internal val RestingGrid: List<String> = KoePixelArt.compose(KoeFoxPose.AtRest, paws = false).drop(1)

/**
 * The home's fox, as the Mac's and the iPhone's `KoePixelView(scale:).waving()`: with its paws, it greets a moment
 * after it appears, ears up while the paw on the viewer's right swings beside its cheek ([KoePixelWave]), then lives
 * with the Mac's beats, blinking and flicking an ear ([koeFoxLife]). It is drawn in a box [KoePixelWave.MARGIN]
 * columns wider on each side, so the fox stays in its middle while it waves. [cell] is an art pixel, rounded down to
 * whole screen pixels so every one stays square and sharp. With the system's animations off it stays at rest.
 * Decorative.
 */
@Composable
fun KoeFoxWaving(cell: Dp, modifier: Modifier = Modifier) {
    val density = LocalDensity.current
    val pixel = with(density) { floor(cell.toPx()).coerceAtLeast(1f) }
    val columns = KoePixelArt.COLUMNS + 2 * KoePixelWave.MARGIN
    val rows = KoePixelArt.rows(paws = true)
    var pose by remember { mutableStateOf(KoeFoxPose.AtRest) }
    val lives = animationsOn()
    LaunchedEffect(lives) {
        pose = KoeFoxPose.AtRest
        if (lives) koeFoxLife(waves = true, dice = { Random.nextDouble() }, now = SystemClock::uptimeMillis) { pose = it }
    }
    val width = with(density) { (pixel * columns).toDp() }
    val height = with(density) { (pixel * rows).toDp() }
    Canvas(modifier = modifier.size(width, height)) {
        drawGrid(KoePixelArt.compose(pose, paws = true), pixel, Offset(pixel * KoePixelWave.MARGIN, 0f))
    }
}

/** Whether the system animates: «Remove animations» (an animator duration scale of 0) keeps the fox still. */
@Composable
private fun animationsOn(): Boolean {
    val resolver = LocalContext.current.contentResolver
    return remember(resolver) { Settings.Global.getFloat(resolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) != 0f }
}

/** [grid]'s cells as squares of [cell] pixels from [origin], one rectangle per run of a colour in a row. */
private fun DrawScope.drawGrid(grid: List<String>, cell: Float, origin: Offset) {
    grid.forEachIndexed { row, line ->
        var column = 0
        while (column < line.length) {
            val letter = line[column]
            var end = column + 1
            while (end < line.length && line[end] == letter) end++
            KoePixelArt.palette[letter]?.let { color ->
                drawRect(color, Offset(origin.x + column * cell, origin.y + row * cell), Size((end - column) * cell, cell))
            }
            column = end
        }
    }
}
