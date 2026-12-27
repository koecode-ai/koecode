// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** [AudioFeed]: queued audio replaces a live source's frames, one for one, and then the source is heard again. */
class AudioFeedTest {
    /** A microphone of [count] frames, each filled with its number. */
    private class CountingSource(private val count: Int) : AudioFrameSource {
        var stopped = false
        override val label = "mic:test"

        override fun run(isActive: () -> Boolean, onStarted: (Map<String, Any?>) -> Unit, onFrame: (ShortArray) -> Unit) {
            onStarted(mapOf("source" to label))
            for (i in 1..count) {
                if (!isActive()) return
                onFrame(ShortArray(Pcm.FRAME_SAMPLES) { i.toShort() })
            }
        }

        override fun stop() {
            stopped = true
        }
    }

    @Test
    fun queuedFramesReplaceTheSourcesOnesUntilTheyRunOut() {
        val feed = AudioFeed()
        feed.push(ShortArray(Pcm.FRAME_SAMPLES + 10) { 500 })
        assertEquals(2, feed.pendingFrames)

        val mic = CountingSource(4)
        val wrapped = feed.wrap(mic)
        val heard = mutableListOf<ShortArray>()
        var started: Map<String, Any?>? = null
        wrapped.run({ true }, { started = it }) { heard += it }

        assertEquals(mapOf<String, Any?>("source" to "mic:test"), started)
        assertEquals("mic:test+feed", wrapped.label)
        assertEquals(4, heard.size)
        assertTrue(heard[0].all { it == 500.toShort() })
        // The last queued frame is zero-padded.
        assertContentEquals(ShortArray(Pcm.FRAME_SAMPLES) { if (it < 10) 500 else 0 }, heard[1])
        assertTrue(heard[2].all { it == 3.toShort() })
        assertTrue(heard[3].all { it == 4.toShort() })
        assertEquals(0, feed.pendingFrames)

        wrapped.stop()
        assertTrue(mic.stopped)
    }

    @Test
    fun clearDropsWhatIsQueued() {
        val feed = AudioFeed()
        feed.push(ShortArray(Pcm.FRAME_SAMPLES * 3))
        feed.clear()
        assertEquals(0, feed.pendingFrames)
    }
}
