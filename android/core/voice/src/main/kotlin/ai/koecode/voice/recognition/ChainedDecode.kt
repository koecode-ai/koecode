// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.recognition

import ai.koecode.voice.audio.Pcm
import ai.koecode.voice.audio.ShortList

/**
 * A long utterance for a recognizer that decodes whole clips (Parakeet), in pieces that follow each other: [write]
 * gives a piece once [pieceSec] of audio came in, cut at the quietest [windowSec] of its last [searchSec] (a pause
 * between words), so the recognizer decodes it while the user keeps talking; [rest] gives what is left at the end.
 * A dictation of minutes then costs one short decode at its end, and no decode sees more than [pieceSec].
 * [RecognitionResult.join] puts the pieces' results back together.
 *
 * Not thread-safe: one session writes, then takes the rest.
 */
class ChainedDecode(
    pieceSec: Double = PIECE_SEC,
    searchSec: Double = SEARCH_SEC,
    windowSec: Double = WINDOW_SEC,
) {
    private val pieceSamples = Pcm.secondsToSamples(pieceSec)
    private val searchSamples = Pcm.secondsToSamples(searchSec).coerceAtMost(pieceSamples)
    private val windowSamples = Pcm.secondsToSamples(windowSec).coerceAtLeast(1)

    private val buffer = ShortList(pieceSamples * 2)

    /** Takes [samples]; returns the pieces now complete, in order (usually none). */
    fun write(samples: ShortArray): List<ShortArray> {
        buffer.add(samples)
        if (buffer.size < pieceSamples) return emptyList()
        val pieces = mutableListOf<ShortArray>()
        while (buffer.size >= pieceSamples) pieces += buffer.takeFirst(quietest(pieceSamples - searchSamples, pieceSamples))
        return pieces
    }

    /** What came after the last piece (maybe nothing): the last piece. */
    fun rest(): ShortArray = buffer.takeFirst(buffer.size)

    /** Where the quietest window between [from] and [to] has its middle: the cut point. */
    private fun quietest(from: Int, to: Int): Int {
        var best = to
        var bestEnergy = Long.MAX_VALUE
        var energy = 0L
        for (i in from until to) {
            energy += square(buffer[i])
            if (i - from >= windowSamples) energy -= square(buffer[i - windowSamples])
            if (i - from + 1 >= windowSamples && energy < bestEnergy) {
                bestEnergy = energy
                best = i + 1 - windowSamples / 2
            }
        }
        return best
    }

    private fun square(s: Short) = s.toLong() * s

    companion object {
        /** Under the ~30 s the model was trained on, and a decode of a second or two on the Pixel. */
        const val PIECE_SEC = 25.0
        const val SEARCH_SEC = 5.0
        const val WINDOW_SEC = 0.2
    }
}
