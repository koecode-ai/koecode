// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.ui

import androidx.compose.ui.graphics.Color
import kotlin.math.floor
import kotlin.math.roundToInt
import kotlin.math.roundToLong
import kotlinx.coroutines.delay

/**
 * Koe's pixel art: the fox's grid, its layers and its palette, the Mac's `KoePixelArt`
 * (apple/Shared/Views/KoePixelView.swift), the one source of the fox of every app; KoePixelArtTest reads that file and
 * checks every layer, row and colour here is the same. One row of headroom on top for the perked ears.
 */
object KoePixelArt {
    const val COLUMNS = 16

    val palette: Map<Char, Color> = mapOf(
        'O' to Color(0xFFF2873A),
        'P' to Color(0xFFF7B98A),
        'W' to Color(0xFFFFF3E6),
        'K' to Color(0xFF2B1D14),
    )

    // Rows are art rows 0…14 shifted down by one (row 0 is headroom).
    internal val head = listOf(
        ".OOPOOOOOOOOPOO.",
        ".OOOOOOOOOOOOOO.",
        ".OOOOOOOOOOOOOO.",
        ".OOOOOOOOOOOOOO.",
        ".OOOOOOOOOOOOOO.",
        "..OOOWWWWWWOOO..",
        "..OWWWWWWWWWWO..",
        "...WWWWKKWWWW...",
        "....WWWKKWWW....",
        ".....WWWWWW.....",
        ".......WW.......",
    )
    internal const val HEAD_TOP = 5

    internal val leftEar = listOf(".O......", ".OO.....", ".OPO....", ".OPPO...")
    internal val leftEarFlicked = listOf("........", ".O......", ".OOO....", ".OPPO...")
    internal val rightEar = listOf("..............O.", ".............OO.", "............OPO.", "...........OPPO.")
    internal val rightEarFlicked = listOf("................", "..............O.", "............OOO.", "...........OPPO.")
    internal val earsPerked = listOf(".O............O.", ".OO..........OO.", ".OPO........OPO.", ".OPPO......OPPO.", ".OPPO......OPPO.")
    internal const val EARS_TOP = 1

    // Art rows 14-15 of the icon: paws beside the chin, cream toes below.
    internal val pawsRows = listOf("...OOO....OOO...", "...WWW....WWW...")
    internal const val PAWS_TOP = 15

    internal val eyesOpen = listOf("...KK......KK...", "...KK......KK...")
    internal val eyesShut = listOf("...KK......KK...")
    internal const val EYES_TOP = 8

    /** Headroom row + 15 head rows, plus the paws' bottom row when shown. */
    fun rows(paws: Boolean): Int = if (paws) 17 else 16

    /**
     * The grid of [pose], its rows top to bottom, a letter of [palette] per cell or «.» for nothing. With [paws], a
     * pose that waves lifts the paw on the viewer's right beside the cheek, the grid as wide as it reaches.
     */
    fun compose(pose: KoeFoxPose, paws: Boolean): List<String> {
        val lifted = if (paws) pose.wave?.let { KoePixelWave.frames[it] } else null
        val width = if (lifted == null) COLUMNS else KoePixelWave.reach
        val grid = Array(rows(paws)) { CharArray(width) { '.' } }
        stamp(head, HEAD_TOP, grid)
        if (paws) stamp(pawsRows, PAWS_TOP, grid)
        if (lifted != null) {
            // The paw that waves is lifted from under the chin.
            for (row in PAWS_TOP until PAWS_TOP + pawsRows.size) {
                for (column in KoePixelWave.restingPaw) grid[row][column] = '.'
            }
            stamp(lifted.rows.map { ".".repeat(lifted.left) + it }, lifted.top, grid)
        }
        if (pose.earsUp) {
            stamp(earsPerked, EARS_TOP - 1, grid)
        } else {
            stamp(if (pose.leftEarFlick) leftEarFlicked else leftEar, EARS_TOP, grid)
            stamp(if (pose.rightEarFlick) rightEarFlicked else rightEar, EARS_TOP, grid)
        }
        if (pose.eyesClosed) stamp(eyesShut, EYES_TOP + 1, grid) else stamp(eyesOpen, EYES_TOP, grid)
        return grid.map { String(it) }
    }

    /** Draws a layer over the grid; «.» cells are transparent. */
    private fun stamp(layer: List<String>, top: Int, grid: Array<CharArray>) {
        layer.forEachIndexed { offset, line ->
            val row = grid.getOrNull(top + offset) ?: return@forEachIndexed
            line.forEachIndexed { column, cell -> if (cell != '.' && column < row.size) row[column] = cell }
        }
    }
}

/** What the fox is doing: its eyes, its ears and, waving, the frame of [KoePixelWave.frames] its paw is in. */
data class KoeFoxPose(
    val eyesClosed: Boolean = false,
    val earsUp: Boolean = false,
    val leftEarFlick: Boolean = false,
    val rightEarFlick: Boolean = false,
    val wave: Int? = null,
) {
    companion object {
        val AtRest = KoeFoxPose()
    }
}

/**
 * The wave of the home's greeting, the Mac's `KoePixelWave`: the paw on the viewer's right lifted beside the cheek and
 * swung between two frames, the paw it rests on gone from under the chin meanwhile. The swing reaches past the art's
 * 16 columns, so a fox that waves is drawn in a box [MARGIN] columns wider on each side, the fox still in its middle.
 * Times in seconds, as the Swift; KoePixelArtTest checks each of them there.
 */
object KoePixelWave {
    /** The lifted paw in one frame: its rows, from the column and the row of its top-left cell. */
    data class Frame(val top: Int, val left: Int, val rows: List<String>)

    /** The columns a waving fox's box adds on each side. */
    const val MARGIN = 6

    /** The lifted paw in each frame: beside the cheek, then higher and further out. */
    val frames = listOf(
        Frame(top = 10, left = 15, rows = listOf("OOO", "WWW")),
        Frame(top = 7, left = 16, rows = listOf("OOO", "WWW")),
    )

    /** The columns of the paws' rows the lifted paw leaves empty. */
    val restingPaw = 10 until 13

    /** The greeting starts [DELAY] after the fox appears, so the screen shows first. */
    const val DELAY = 0.35

    /** From the greeting's start, when the ears go up and when they come down. */
    val earsUp = 0.05..1.61

    /** From the greeting's start, when the paw lifts and when it rests again. */
    val waving = 0.21..2.34

    /** How long a frame of the swing lasts: the frames change every [SWING] from the greeting's start. */
    const val SWING = 0.32

    /** The columns a waving fox's grid needs: the art's and the lifted paw's furthest out. */
    val reach: Int get() = frames.maxOf { it.left + it.rows.maxOf(String::length) }

    sealed interface Change {
        data class EarsUp(val up: Boolean) : Change

        /** The lifted paw to this frame of [frames]. */
        data class Frame(val index: Int) : Change
    }

    /** A change of pose, [at] milliseconds after the fox appears. */
    data class Step(val at: Int, val change: Change)

    /** The greeting's changes of pose in their order, and when it ends (ms), both paws down again. */
    data class Greeting(val steps: List<Step>, val end: Int)

    /**
     * The greeting, as the Mac's `greeting()`: the frames change on the grid of [SWING] from the greeting's start, the
     * first and the last cut by [waving].
     */
    fun greeting(): Greeting {
        fun milliseconds(seconds: Double) = ((DELAY + seconds) * 1000).roundToInt()
        val first = floor(waving.start / SWING).toInt()
        val steps = mutableListOf(
            Step(milliseconds(earsUp.start), Change.EarsUp(true)),
            Step(milliseconds(earsUp.endInclusive), Change.EarsUp(false)),
            Step(milliseconds(waving.start), Change.Frame(first % frames.size)),
        )
        var frame = first + 1
        while (frame * SWING < waving.endInclusive) {
            steps += Step(milliseconds(frame * SWING), Change.Frame(frame % frames.size))
            frame++
        }
        return Greeting(steps.sortedBy { it.at }, milliseconds(waving.endInclusive))
    }
}

/**
 * The beats of a living fox, the Mac's `liveLoop`, in seconds: after the greeting it waits [idle], blinks for [BLINK]
 * (a second time [DOUBLE_BLINK_GAP] later, one time in four), and once its time has come ([firstFlick] after the
 * greeting, then every [nextFlick]) flicks an ear for [FLICK]. [GREETING] is how long the ears stay up on a fox that
 * does not wave.
 */
object KoeFoxBeats {
    const val GREETING = 1.2
    const val DOUBLE_BLINK_GAP = 0.15
    const val FLICK = 0.15
    const val BLINK = 0.12
    val firstFlick = 2.0..4.0
    val idle = 2.5..5.0
    val nextFlick = 5.0..9.0
}

/**
 * A living fox's poses, as the Mac's `liveLoop`, each passed to [show] when it begins, until the caller's coroutine is
 * cancelled: the greeting (with [waves], [KoePixelWave.greeting]; else the ears up for [KoeFoxBeats.GREETING]), then
 * blinks and ear flicks at the beats' times. [dice] gives each random choice, a number in [0, 1): a time within its
 * range, or heads below one half.
 */
suspend fun koeFoxLife(waves: Boolean, dice: () -> Double, now: () -> Long, show: (KoeFoxPose) -> Unit) {
    var pose = KoeFoxPose.AtRest
    fun set(next: KoeFoxPose) {
        pose = next
        show(next)
    }
    fun within(range: ClosedFloatingPointRange<Double>) = range.start + (range.endInclusive - range.start) * dice()
    suspend fun pause(seconds: Double) = delay((seconds * 1000).roundToLong())

    if (waves) {
        val greeting = KoePixelWave.greeting()
        var at = 0
        for (step in greeting.steps) {
            delay((step.at - at).toLong())
            at = step.at
            set(
                when (val change = step.change) {
                    is KoePixelWave.Change.EarsUp -> pose.copy(earsUp = change.up)
                    is KoePixelWave.Change.Frame -> pose.copy(wave = change.index)
                },
            )
        }
        delay((greeting.end - at).toLong())
        set(KoeFoxPose.AtRest)
    } else {
        set(pose.copy(earsUp = true))
        pause(KoeFoxBeats.GREETING)
        set(KoeFoxPose.AtRest)
    }

    var nextFlick = now() + (within(KoeFoxBeats.firstFlick) * 1000).roundToLong()
    while (true) {
        pause(within(KoeFoxBeats.idle))
        blink(::set)
        if (dice() < 0.5 && dice() < 0.5) {
            pause(KoeFoxBeats.DOUBLE_BLINK_GAP)
            blink(::set)
        }
        if (now() >= nextFlick) {
            set(if (dice() < 0.5) KoeFoxPose(leftEarFlick = true) else KoeFoxPose(rightEarFlick = true))
            pause(KoeFoxBeats.FLICK)
            set(KoeFoxPose.AtRest)
            nextFlick = now() + (within(KoeFoxBeats.nextFlick) * 1000).roundToLong()
        }
    }
}

private suspend fun blink(set: (KoeFoxPose) -> Unit) {
    set(KoeFoxPose(eyesClosed = true))
    delay((KoeFoxBeats.BLINK * 1000).roundToLong())
    set(KoeFoxPose.AtRest)
}
