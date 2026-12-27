// SPDX-License-Identifier: BSD-3-Clause
// Copyright © 2026 Think Big Labs S.L.

// Local change: a hostile relay or peer stays within the memory limits of VENDORED.md ("Memory limits").
package io.tailcat

import io.tailcat.stack.IPStack
import java.lang.management.ManagementFactory
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

class HostilePeerTest {
    private val threads = ManagementFactory.getThreadMXBean() as com.sun.management.ThreadMXBean
    private fun allocated(): Long = threads.getThreadAllocatedBytes(Thread.currentThread().id)

    /** A relay that sends [header] and then zeros for as long as it is read, counting what was taken. */
    private class Endless(private val header: ByteArray) {
        var taken = 0L
        fun read(target: ByteArray, offset: Int, length: Int): Int {
            for (i in 0 until length) target[offset + i] = if (taken + i < header.size) header[(taken + i).toInt()] else 0
            taken += length; return length
        }
    }

    @Test
    fun declaredLengthsAreRefusedBeforeAllocating() {
        val lengths = listOf(0xffffffffL, 0x80000000L, Limits.DERP_FRAME_MAXIMUM + 1L)
        // Warm up: the first refusal loads classes and fills a stack trace, which is not what is measured.
        runCatching { readDerpFrame(Endless(byteArrayOf(1) + be32(0xffffffffL))::read) }; runCatching { Cbor.decode(byteArrayOf(0x5b)) }
        // The first pass loads the classes on the way; the second is measured.
        for (measured in listOf(false, true)) for (type in listOf(1, 3, 5, 6, 0x12, 0x13, 0x15, 0x7f)) for (length in lengths) {
            val relay = Endless(byteArrayOf(type.toByte()) + be32(length))
            val before = allocated()
            assertFailsWith<IllegalArgumentException> { readDerpFrame(relay::read, larger = setOf(3)) }
            val cost = allocated() - before
            assertEquals(5, relay.taken, "type $type, length $length: only the header is read")
            assertTrue(!measured || cost < 64 * 1024, "type $type, length $length: $cost bytes allocated")
        }
        // Each type's own limit: a packet frame one byte past a full packet, a control frame past 8 KiB.
        for ((type, length) in listOf(5 to Limits.DERP_PACKET_FRAME + 1, 0x12 to Limits.DERP_CONTROL_FRAME + 1, 3 to Limits.DERP_SERVER_INFO + 1)) {
            val relay = Endless(byteArrayOf(type.toByte()) + be32(length.toLong()))
            assertFailsWith<IllegalArgumentException> { readDerpFrame(relay::read, larger = setOf(3)) }
            assertEquals(5, relay.taken)
        }
        // The CBOR of an address: a byte string, an array and a map declaring 2^63 - 1 elements.
        for (head in listOf(0x5b, 0x9b, 0xbb)) {
            val bytes = byteArrayOf(head.toByte(), 0x7f) + ByteArray(7) { -1 }
            val before = allocated()
            assertFailsWith<IllegalArgumentException> { Cbor.decode(bytes) }
            assertTrue(allocated() - before < 256 * 1024)
        }
    }

    /** 100 MB of frames at the largest lengths the relay may declare: no frame costs more than one packet. */
    @Test
    fun aFloodOfOneHundredMegabytesIsReadWithBoundedMemory() {
        val packet = DerpFrame(5, ByteArray(Limits.DERP_PACKET_FRAME) { it.toByte() }).encode()
        val unknown = byteArrayOf(0x7f) + be32(Limits.DERP_FRAME_MAXIMUM.toLong())
        var sent = 0L; var frame = 0; var at = 0
        var current = packet
        val flood = 100L * 1000 * 1000
        fun read(target: ByteArray, offset: Int, length: Int): Int {
            if (at == current.size + (if (current === unknown) Limits.DERP_FRAME_MAXIMUM else 0)) {
                if (sent >= flood) return -1
                frame++; at = 0; current = if (frame % 2 == 0) packet else unknown
            }
            val total = current.size + (if (current === unknown) Limits.DERP_FRAME_MAXIMUM else 0)
            val count = minOf(length, total - at)
            for (i in 0 until count) target[offset + i] = if (at + i < current.size) current[at + i] else 0
            at += count; sent += count; return count
        }
        var frames = 0; var worst = 0L
        try {
            while (true) {
                val before = allocated()
                readDerpFrame(::read)
                worst = maxOf(worst, allocated() - before); frames++
            }
        } catch (_: TailcatClosedException) { }
        assertTrue(sent >= flood, "the whole flood was read")
        assertTrue(frames > 100)
        // A packet frame holds one packet; a skipped 1 MiB frame only its 4 KiB scratch buffer (plus the JVM's own noise).
        assertTrue(worst <= 2 * Limits.DERP_PACKET_FRAME, "one frame allocated $worst bytes")
    }

    /**
     * Many flows whose application never reads, each sent 2.5 MB (100 MB in all): the stack buffers no more than
     * its budget, though each flow's own window (1 MiB) would let 40 MiB through.
     */
    @Test
    fun manyFlowsStayWithinTheStackBudget() {
        val a = ByteArray(16).also { it[0] = 0xfd.toByte(); it[15] = 1 }
        val b = a.copyOf().also { it[15] = 2 }
        val lock = Object(); val queue = ArrayDeque<Pair<Boolean, ByteArray>>(); var running = true
        lateinit var first: IPStack; lateinit var second: IPStack
        first = IPStack(a, { synchronized(lock) { if (queue.size < 8192) queue.addLast(true to it.copyOf()); lock.notifyAll() } })
        second = IPStack(b, { synchronized(lock) { if (queue.size < 8192) queue.addLast(false to it.copyOf()); lock.notifyAll() } })
        val link = Thread {
            while (true) {
                val next = synchronized(lock) { if (queue.isEmpty() && running) lock.wait(25); if (!running) return@Thread; queue.removeFirstOrNull() }
                if (next != null) (if (next.first) second else first).receive(next.second)
                first.tick(); second.tick()
            }
        }.apply { isDaemon = true; start() }
        val listener = second.listen(80)
        val flows = 40
        val writers = (0 until flows).map {
            val client = first.connect(b, 80, 10_000); listener.accept(10_000)
            Thread { try { client.write(ByteArray(2_500_000), timeoutMillis = 20_000) } catch (_: Exception) { } }.apply { isDaemon = true; start() }
        }
        try {
            var last = -1; var stableSince = System.currentTimeMillis(); val end = System.currentTimeMillis() + 60_000
            while (System.currentTimeMillis() < end) {
                Thread.sleep(200)
                val now = second.bufferedBytesForTests()
                assertTrue(now <= Limits.STACK_BUFFER_BYTES, "$now bytes buffered")
                if (now != last) { last = now; stableSince = System.currentTimeMillis() } else if (System.currentTimeMillis() - stableSince > 2_000) break
            }
            assertTrue(last > Limits.STACK_BUFFER_BYTES - flows * 65_536, "the flows filled the budget ($last bytes), so it is the budget that held them")
        } finally {
            synchronized(lock) { running = false; lock.notifyAll() }
            first.close(); second.close(); link.join(5_000); writers.forEach { it.join(1_000) }
        }
    }
}
