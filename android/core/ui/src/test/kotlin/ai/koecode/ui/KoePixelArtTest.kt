// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.ui

import java.io.File
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.currentTime
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Koe's pixel fox is the Mac's `KoePixelView` (apple/Shared/Views/KoePixelView.swift), the one source of every app's
 * fox: its art (`KoePixelArt`'s layers, their rows and its palette), its beats and the home's wave (`KoePixelWave`'s
 * frames, the paw it lifts, its box and its times) are read from the Swift here and compared with Android's, as the
 * desktop's KoeFox.test.tsx does, so no app's fox drifts from it. Then the grids it composes and its life, on virtual
 * time.
 */
class KoePixelArtTest {
    private val swift = File(checkNotNull(System.getProperty("koecode.koePixelView")) { "-Dkoecode.koePixelView (core/ui/build.gradle.kts)" })
        .readText()
    private val art = swift.between("enum KoePixelArt {", "enum KoePixelWave {")
    private val wave = swift.between("enum KoePixelWave {", "public struct KoeAppTileView")
    private val life = swift.between("private func liveLoop()", "enum KoePixelArt {")

    @Test
    fun `has every layer of the Mac's KoePixelArt, with its rows, and no other`() {
        val layers = Regex("""static let (\w+) = \[([^\]]*)]""").findAll(art)
            .associate { it.groupValues[1] to Regex("\"([^\"]*)\"").findAll(it.groupValues[2]).map { s -> s.groupValues[1] }.toList() }
        val rows = Regex("""static let (\w+) = (\d+)\s*$""", RegexOption.MULTILINE).findAll(art)
            .associate { it.groupValues[1] to it.groupValues[2].toInt() }
        assertTrue("the Swift's layers were not read: ${layers.keys}", layers.size > 8)
        assertEquals(
            layers,
            mapOf(
                "head" to KoePixelArt.head,
                "leftEar" to KoePixelArt.leftEar,
                "leftEarFlicked" to KoePixelArt.leftEarFlicked,
                "rightEar" to KoePixelArt.rightEar,
                "rightEarFlicked" to KoePixelArt.rightEarFlicked,
                "earsPerked" to KoePixelArt.earsPerked,
                "pawsRows" to KoePixelArt.pawsRows,
                "eyesOpen" to KoePixelArt.eyesOpen,
                "eyesShut" to KoePixelArt.eyesShut,
            ),
        )
        assertEquals(
            rows,
            mapOf(
                "headTop" to KoePixelArt.HEAD_TOP,
                "earsTop" to KoePixelArt.EARS_TOP,
                "pawsTop" to KoePixelArt.PAWS_TOP,
                "eyesTop" to KoePixelArt.EYES_TOP,
            ),
        )
        assertTrue(Regex("""static let columns: CGFloat = ${KoePixelArt.COLUMNS}\s""").containsMatchIn(art))
    }

    @Test
    fun `has the Mac's palette`() {
        val palette = Regex(""""(\w)": Color\(red: 0x(\w\w) / 255, green: 0x(\w\w) / 255, blue: 0x(\w\w) / 255\)""").findAll(art)
            .associate { it.groupValues[1].single() to "#" + it.groupValues.drop(2).joinToString("").uppercase() }
        assertEquals(4, palette.size)
        assertEquals(palette, KoePixelArt.palette.mapValues { (_, color) -> "#%06X".format((color.value shr 32).toLong() and 0xFFFFFF) })
    }

    @Test
    fun `has the Mac's wave, its frames, the paw it lifts, its box and its times`() {
        val number = """(\d+(?:\.\d+)?)"""
        val numbers = Regex("""static let (\w+) = $number\s*$""", RegexOption.MULTILINE).findAll(wave)
            .associate { it.groupValues[1] to it.groupValues[2].toDouble() }
        assertEquals(mapOf("margin" to KoePixelWave.MARGIN.toDouble(), "delay" to KoePixelWave.DELAY, "swing" to KoePixelWave.SWING), numbers)
        val ranges = Regex("""static let (\w+) = $number(\.\.\.|\.\.<)$number\s*$""", RegexOption.MULTILINE).findAll(wave)
            .associate { it.groupValues[1] to Triple(it.groupValues[2].toDouble(), it.groupValues[3], it.groupValues[4].toDouble()) }
        assertEquals(
            mapOf(
                "restingPaw" to Triple(KoePixelWave.restingPaw.first.toDouble(), "..<", (KoePixelWave.restingPaw.last + 1).toDouble()),
                "earsUp" to Triple(KoePixelWave.earsUp.start, "...", KoePixelWave.earsUp.endInclusive),
                "waving" to Triple(KoePixelWave.waving.start, "...", KoePixelWave.waving.endInclusive),
            ),
            ranges,
        )
        val frames = Regex("""Frame\(top: (\d+), left: (\d+), rows: \[([^\]]*)]\)""").findAll(wave).map {
            KoePixelWave.Frame(it.groupValues[1].toInt(), it.groupValues[2].toInt(), Regex("\"([^\"]*)\"").findAll(it.groupValues[3]).map { s -> s.groupValues[1] }.toList())
        }.toList()
        assertEquals(2, frames.size)
        assertEquals(frames, KoePixelWave.frames)
    }

    @Test
    fun `has the Mac's beats, its pauses and the ranges of its random pauses`() {
        val pauses = Regex("""pause\(([\d.]+)\)""").findAll(life).map { it.groupValues[1].toDouble() }.toList()
        val ranges = Regex("""Double\.random\(in: ([\d.]+)\.\.\.([\d.]+)\)""").findAll(life)
            .map { it.groupValues[1].toDouble()..it.groupValues[2].toDouble() }.toList()
        // liveLoop: the greeting, the double blink's gap, the flick; blink: the eyes shut.
        assertEquals(listOf(KoeFoxBeats.GREETING, KoeFoxBeats.DOUBLE_BLINK_GAP, KoeFoxBeats.FLICK, KoeFoxBeats.BLINK), pauses)
        // liveLoop: the first flick's wait, the idle wait, the next flick's wait.
        assertEquals(listOf(KoeFoxBeats.firstFlick, KoeFoxBeats.idle, KoeFoxBeats.nextFlick), ranges)
    }

    @Test
    fun `at rest is the Mac's grid, and the static fox its 15 rows in a 16 x 16 square`() {
        assertEquals(AT_REST_WITH_PAWS, KoePixelArt.compose(KoeFoxPose.AtRest, paws = true))
        assertEquals(AT_REST_WITH_PAWS.take(15) + ".......WW.......", KoePixelArt.compose(KoeFoxPose.AtRest, paws = false))
        assertEquals(AT_REST_WITH_PAWS.subList(1, 15) + ".......WW.......", RestingGrid)
    }

    @Test
    fun `lifts the paw on the viewer's right from under the chin and swings it past the 16 columns`() {
        val up = KoePixelArt.compose(KoeFoxPose(earsUp = true), paws = true)
        val first = KoePixelArt.compose(KoeFoxPose(earsUp = true, wave = 0), paws = true)
        assertEquals(19, KoePixelWave.reach)
        // Frame 0 beside the cheek, in columns 15 to 17 of rows 10 and 11; the resting paw (columns 10 to 12) gone.
        val expected = up.mapIndexed { row, line ->
            val padded = line + "..."
            when (row) {
                10 -> padded.replaceRange(15, 18, "OOO")
                11 -> padded.replaceRange(15, 18, "WWW")
                15, 16 -> padded.replaceRange(10, 13, "...")
                else -> padded
            }
        }
        assertEquals(expected, first)
        assertEquals("...OOO.WW..........", first[15])
        val second = KoePixelArt.compose(KoeFoxPose(wave = 1), paws = true)
        assertEquals("OOO", second[7].substring(16, 19))
        assertEquals("WWW", second[8].substring(16, 19))
        // Without paws there is no paw to lift.
        assertEquals(KoePixelArt.compose(KoeFoxPose.AtRest, paws = false), KoePixelArt.compose(KoeFoxPose(wave = 1), paws = false))
    }

    @Test
    fun `greets as the Mac's greeting, ears up, the paw in frames of 0_32 s, ears down before it rests`() {
        val greeting = KoePixelWave.greeting()
        val ears = { up: Boolean -> KoePixelWave.Change.EarsUp(up) }
        val frame = { index: Int -> KoePixelWave.Change.Frame(index) }
        assertEquals(
            listOf(
                400 to ears(true), 560 to frame(0), 670 to frame(1), 990 to frame(0), 1310 to frame(1), 1630 to frame(0),
                1950 to frame(1), 1960 to ears(false), 2270 to frame(0), 2590 to frame(1),
            ),
            greeting.steps.map { it.at to it.change },
        )
        assertEquals(2690, greeting.end)
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun `lives as the Mac's liveLoop after the greeting, a blink 2_5 to 5 s later and an ear flick once its time comes`() = runTest {
        // Dice: the first flick's wait (2 s, the shortest), the idle wait (2.5 s), one blink (tails), the left ear;
        // then the next flick's wait (9 s, 0.99) and the idle waits.
        val dice = ArrayDeque(listOf(0.0, 0.0, 0.9, 0.2, 0.99))
        val timeline = mutableListOf<Pair<Long, String>>()
        val job = launch {
            koeFoxLife(waves = true, dice = { dice.removeFirstOrNull() ?: 0.99 }, now = { currentTime }) { timeline += currentTime to named(it) }
        }
        advanceTimeBy(6_000)
        job.cancel()
        assertEquals(
            listOf(
                400L to "ears up", 560L to "ears up, wave 0", 670L to "ears up, wave 1", 990L to "ears up, wave 0",
                1310L to "ears up, wave 1", 1630L to "ears up, wave 0", 1950L to "ears up, wave 1", 1960L to "wave 1",
                2270L to "wave 0", 2590L to "wave 1", 2690L to "rest", 5190L to "eyes closed", 5310L to "rest",
                5310L to "left flick", 5460L to "rest",
            ),
            timeline,
        )
    }

    private fun named(pose: KoeFoxPose): String = listOfNotNull(
        "ears up".takeIf { pose.earsUp },
        "eyes closed".takeIf { pose.eyesClosed },
        "left flick".takeIf { pose.leftEarFlick },
        "right flick".takeIf { pose.rightEarFlick },
        pose.wave?.let { "wave $it" },
    ).joinToString(", ").ifEmpty { "rest" }

    private fun String.between(start: String, end: String): String {
        val from = indexOf(start)
        val to = indexOf(end, from)
        check(from >= 0 && to > from) { "KoePixelView.swift has no «$start» before «$end»" }
        return substring(from, to)
    }

    private companion object {
        // The Mac's `KoePixelArt.compose(eyesClosed: false, earsUp: false, leftEarFlick: false, rightEarFlick: false, paws: true)`.
        val AT_REST_WITH_PAWS = listOf(
            "................",
            ".O............O.",
            ".OO..........OO.",
            ".OPO........OPO.",
            ".OPPO......OPPO.",
            ".OOPOOOOOOOOPOO.",
            ".OOOOOOOOOOOOOO.",
            ".OOOOOOOOOOOOOO.",
            ".OOKKOOOOOOKKOO.",
            ".OOKKOOOOOOKKOO.",
            "..OOOWWWWWWOOO..",
            "..OWWWWWWWWWWO..",
            "...WWWWKKWWWW...",
            "....WWWKKWWW....",
            ".....WWWWWW.....",
            "...OOO.WW.OOO...",
            "...WWW....WWW...",
        )
    }
}
