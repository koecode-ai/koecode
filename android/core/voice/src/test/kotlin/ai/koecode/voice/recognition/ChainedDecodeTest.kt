// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.recognition

import ai.koecode.voice.adapter.FakeVoiceAudio
import ai.koecode.voice.audio.Pcm
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertTrue

/** A long dictation for a whole-clip recognizer: pieces of at most 25 s, cut in a pause, and their texts joined. */
class ChainedDecodeTest {
    /** [seconds] of capture frames of speech or of quiet. */
    private fun frames(seconds: Double, speech: Boolean) =
        List(Pcm.secondsToSamples(seconds) / Pcm.FRAME_SAMPLES) { if (speech) FakeVoiceAudio.SPEECH else FakeVoiceAudio.QUIET }

    @Test
    fun `a short utterance is one piece, given at the end`() {
        val chain = ChainedDecode()
        val written = frames(8.0, speech = true).onEach { assertEquals(emptyList(), chain.write(it)) }.sumOf { it.size }
        assertEquals(written, chain.rest().size)
    }

    @Test
    fun `a minute is cut in pieces of at most 25 s, each in the pause before its end, and nothing is lost`() {
        val chain = ChainedDecode()
        val pieces = mutableListOf<ShortArray>()
        var written = 0
        // Phrases of 6.5 s and pauses of 0.5 s, in the capture's frames: 70 s.
        repeat(10) {
            for (frame in frames(6.5, speech = true) + frames(0.5, speech = false)) {
                pieces += chain.write(frame)
                written += frame.size
            }
        }
        pieces += chain.rest()
        assertEquals(written, pieces.sumOf { it.size })
        assertTrue(pieces.size >= 3)
        for (piece in pieces.dropLast(1)) {
            assertTrue(piece.size <= Pcm.secondsToSamples(ChainedDecode.PIECE_SEC))
            // Cut in a pause: the piece ends in quiet.
            assertEquals(FakeVoiceAudio.QUIET.max(), piece.takeLast(Pcm.secondsToSamples(0.05)).max())
        }
    }

    @Test
    fun `the texts are joined in order, a failed piece left out, and all failed is a failure`() {
        val t = { text: String -> RecognitionResult.Transcribed(text) }
        val failed = RecognitionResult.Failed("decode failed")
        assertEquals("uno dos tres", (RecognitionResult.join(listOf(t("uno"), t("dos"), t("tres"))) as RecognitionResult.Transcribed).text)
        val partial = assertIs<RecognitionResult.Transcribed>(RecognitionResult.join(listOf(t("uno"), failed, t("tres"))))
        assertEquals("uno tres", partial.text)
        assertEquals(1, partial.facts["pieces_failed"])
        assertEquals("decode failed", assertIs<RecognitionResult.Failed>(RecognitionResult.join(listOf(failed, failed))).error)
        assertEquals(failed, RecognitionResult.join(listOf(failed)))
    }
}
