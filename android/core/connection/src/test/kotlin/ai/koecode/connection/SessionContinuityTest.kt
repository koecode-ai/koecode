// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import java.util.concurrent.CountDownLatch
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import kotlin.test.Test
import kotlin.test.assertEquals

class SessionContinuityTest {
    @Test
    fun eachSeqIsAdmittedOnceAcrossOverlappingConnections() {
        // Two connections to one host reading the same frames at once could both admit one.
        val continuity = SessionContinuity()
        val admitted = AtomicInteger()
        val start = CountDownLatch(1)
        val readers = List(4) {
            thread {
                start.await()
                for (seq in 1..SEQS) if (continuity.admit(seq)) admitted.incrementAndGet()
            }
        }
        start.countDown()
        readers.forEach { it.join() }
        assertEquals(SEQS.toInt(), admitted.get())
        assertEquals(SEQS, continuity.lastSeq)
    }

    private companion object {
        const val SEQS = 200_000L
    }
}
