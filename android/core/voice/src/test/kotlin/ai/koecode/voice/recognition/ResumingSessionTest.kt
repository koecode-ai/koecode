// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.recognition

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertTrue

class ResumingSessionTest {
    /** A recognizer's session that ends when told ([end]) or at its finish, with the result it is given. */
    private class Inner(val callback: RecognitionCallback) : RecognitionSession {
        val audio = mutableListOf<Short>()
        var finished = false
        var cancelled = false
        var onFinish: RecognitionResult = RecognitionResult.Failed(RecognitionResult.EMPTY)

        override fun write(samples: ShortArray) { audio += samples.toList() }
        override fun finish() {
            finished = true
            callback.onResult(onFinish)
        }
        override fun cancel() { cancelled = true }
        fun end(result: RecognitionResult) = callback.onResult(result)
    }

    private class Rig {
        val inners = mutableListOf<Inner>()
        val partials = mutableListOf<String>()
        val results = mutableListOf<RecognitionResult>()
        var released = false
        var now = 0L

        /** Runs inside each opening, before the session is returned (the recognizer's start). */
        var onOpen: () -> Unit = {}

        /** Runs inside the caller's onResult. */
        var onDelivered: () -> Unit = {}
        val session = ResumingSession(
            nowMs = { now },
            open = { cb ->
                check(!released) { "released" }
                onOpen()
                Inner(cb).also { inners += it }
            },
            callback = object : RecognitionCallback {
                override fun onPartial(text: String) { partials += text }
                override fun onResult(result: RecognitionResult) {
                    results += result
                    onDelivered()
                }
            },
        )
        val current get() = inners.last()
    }

    /** Whether [block] can finish on another thread now: false if it waits for a lock held by this one. */
    private fun runsElsewhere(block: () -> Unit): Boolean {
        val thread = Thread(block).apply { start() }
        thread.join(OTHER_THREAD_WAIT_MS)
        return !thread.isAlive
    }

    private fun t(text: String) = RecognitionResult.Transcribed(text)
    private val noMatch = RecognitionResult.Failed("NO_MATCH")

    @Test
    fun `a session that ends mid-dictation keeps its text and the rest goes to a new one`() {
        val rig = Rig()
        rig.session.write(shortArrayOf(1, 2))
        rig.current.callback.onPartial("primera parte")
        rig.current.end(t("primera parte"))
        // Nothing goes out yet: the user is still talking.
        assertTrue(rig.results.isEmpty())
        assertEquals(2, rig.inners.size)

        rig.session.write(shortArrayOf(3))
        assertEquals(listOf<Short>(3), rig.current.audio)
        rig.current.callback.onPartial("segunda")
        assertEquals("primera parte segunda", rig.partials.last())
        rig.current.onFinish = t("segunda parte")
        rig.session.finish()

        val result = assertIs<RecognitionResult.Transcribed>(rig.results.single())
        assertEquals("primera parte segunda parte", result.text)
        assertEquals(2, result.facts["pieces"])
    }

    @Test
    fun `a pause with no match in the middle loses nothing of what came before`() {
        val rig = Rig()
        rig.current.end(t("uno"))
        rig.current.end(noMatch)
        rig.current.callback.onPartial("dos")
        rig.current.onFinish = t("dos")
        rig.session.finish()
        assertEquals("uno dos", (rig.results.single() as RecognitionResult.Transcribed).text)
    }

    @Test
    fun `an utterance with no early end is the recognizer's result as it is`() {
        val rig = Rig()
        rig.current.onFinish = t("hola")
        rig.session.finish()
        assertEquals(t("hola"), rig.results.single())
        assertEquals(1, rig.inners.size)
    }

    @Test
    fun `after three quick failures in a row the rest is dropped and what was kept is the result at the end`() {
        val rig = Rig()
        rig.current.end(t("algo"))
        repeat(ResumingSession.MAX_QUICK_FAILURES_IN_A_ROW) { rig.current.end(noMatch) }
        val opened = rig.inners.size
        rig.session.write(shortArrayOf(9))
        assertTrue(rig.results.isEmpty())
        rig.session.finish()
        assertEquals(opened, rig.inners.size)
        assertEquals("algo", (rig.results.single() as RecognitionResult.Transcribed).text)
    }

    @Test
    fun `failures after long pauses to think do not use up the budget`() {
        val rig = Rig()
        rig.current.end(t("antes"))
        repeat(5) {
            rig.now += 6_000
            rig.current.end(noMatch)
        }
        rig.current.callback.onPartial("después")
        rig.current.onFinish = t("después")
        rig.session.finish()
        assertEquals("antes después", (rig.results.single() as RecognitionResult.Transcribed).text)
    }

    @Test
    fun `a session that heard nothing when the utterance ends is not waited for`() {
        val rig = Rig()
        rig.current.end(t("todo dicho"))
        val silent = rig.current
        rig.session.finish()
        assertTrue(silent.cancelled)
        assertEquals("todo dicho", (rig.results.single() as RecognitionResult.Transcribed).text)
    }

    @Test
    fun `a recognizer released mid-dictation gives what was kept at the end`() {
        val rig = Rig()
        rig.released = true
        rig.current.end(t("antes"))
        rig.session.finish()
        assertEquals("antes", (rig.results.single() as RecognitionResult.Transcribed).text)
    }

    @Test
    fun `a cancelled utterance gives no result, and a late one from its session is ignored`() {
        val rig = Rig()
        val inner = rig.current
        rig.session.cancel()
        assertTrue(inner.cancelled)
        inner.end(t("tarde"))
        rig.session.finish()
        assertTrue(rig.results.isEmpty())
    }

    @Test
    fun `the result goes out with the lock released, so the caller can call back from another thread`() {
        val rig = Rig()
        var free = false
        rig.onDelivered = { free = runsElsewhere { rig.session.write(shortArrayOf(1)) } }
        rig.current.onFinish = t("hola")
        rig.session.finish()
        assertEquals(t("hola"), rig.results.single())
        assertTrue(free, "the caller's onResult ran with the session's lock held")
    }

    @Test
    fun `the next session opens with the lock released`() {
        val rig = Rig()
        var free = true
        rig.onOpen = { free = free && runsElsewhere { rig.session.write(shortArrayOf(1)) } }
        rig.current.end(t("uno"))
        assertEquals(2, rig.inners.size)
        assertTrue(free, "the recognizer was opened with the session's lock held")
    }

    @Test
    fun `a finish while the next session opens gives what was kept and cancels it once open`() {
        val rig = Rig()
        rig.onOpen = { assertTrue(runsElsewhere { rig.session.finish() }) }
        rig.current.end(t("uno"))
        assertEquals("uno", (rig.results.single() as RecognitionResult.Transcribed).text)
        assertTrue(rig.current.cancelled)
    }

    @Test
    fun `a cancel while the next session opens cancels it once open, with no result`() {
        val rig = Rig()
        rig.onOpen = { assertTrue(runsElsewhere { rig.session.cancel() }) }
        rig.current.end(t("uno"))
        assertTrue(rig.current.cancelled)
        rig.session.finish()
        assertTrue(rig.results.isEmpty())
    }

    private companion object {
        const val OTHER_THREAD_WAIT_MS = 2_000L
    }
}
