// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.transport

import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.net.ProtocolException
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

/** The inbound limit below OkHttp: it reads WebSocket frame headers as they pass and stops an oversized message. */
class FrameLimitInputStreamTest {
    private val head = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n\r\n".encodeToByteArray()

    private fun stream(limit: Int, vararg parts: ByteArray, chunk: Int = 7, head: ByteArray = this.head): InputStream {
        val bytes = ByteArrayOutputStream().apply { write(head); parts.forEach { write(it) } }.toByteArray()
        // Small reads, so headers and lengths arrive split across them, as on a slow socket.
        val source = object : InputStream() {
            private val all = ByteArrayInputStream(bytes)
            override fun read(): Int = all.read()
            override fun read(b: ByteArray, off: Int, len: Int): Int = all.read(b, off, minOf(len, chunk))
        }
        return FrameLimitInputStream(source, InboundFrameLimit(limit))
    }

    private fun InputStream.drain(): ByteArray = readBytes()

    @Test
    fun framesUpToTheLimitPassUntouched() {
        val frames = arrayOf(frame(BINARY, 100), frame(TEXT, 1_000), frame(PING, 4), frame(BINARY, 70_000))
        val expected = ByteArrayOutputStream().apply { write(head); frames.forEach { write(it) } }.toByteArray()
        assertContentEquals(expected, stream(70_000, *frames).drain())
    }

    @Test
    fun aMessageOverTheLimitFailsAtItsHeader() {
        val error = assertFailsWith<FrameTooLargeException> { stream(1_000, frame(TEXT, 10), frame(BINARY, 1_001)).drain() }
        assertEquals(1_001L, error.bytes)
        assertEquals(1_000, error.limit)
    }

    @Test
    fun anAnnouncedLengthFailsWithoutItsPayload() {
        // Only the header of a 1 TiB message: nothing waits for, or buffers, the payload.
        val error = assertFailsWith<FrameTooLargeException> { stream(1 shl 20, header(BINARY, 1L shl 40)).drain() }
        assertEquals(1L shl 40, error.bytes)
    }

    @Test
    fun anInvalidSixtyFourBitLengthFails() {
        assertFailsWith<FrameTooLargeException> { stream(1 shl 20, header(BINARY, -1L)).drain() }
    }

    @Test
    fun continuationsAddUpAndControlFramesBetweenThemDoNot() {
        val fits = arrayOf(frame(BINARY, 400, fin = false), frame(PING, 100), frame(CONTINUATION, 600), frame(TEXT, 1_000))
        stream(1_000, *fits).drain()
        assertFailsWith<FrameTooLargeException> {
            stream(1_000, frame(BINARY, 600, fin = false), frame(CONTINUATION, 300, fin = false), frame(CONTINUATION, 101)).drain()
        }
    }

    @Test
    fun aCompressedFrameFails() {
        assertFailsWith<ProtocolException> { stream(1 shl 20, frame(TEXT, 10, rsv1 = true)).drain() }
    }

    @Test
    fun aRaisedLimitAppliesToTheNextHeader() {
        val limit = InboundFrameLimit(1_000)
        val bytes = ByteArrayOutputStream().apply { write(head); write(frame(BINARY, 2_000)) }.toByteArray()
        val input = FrameLimitInputStream(ByteArrayInputStream(bytes), limit)
        limit.bytes = 2_000
        assertEquals(bytes.size, input.drain().size)
    }

    @Test
    fun singleByteReadsAreWatchedToo() {
        val input = stream(1_000, frame(BINARY, 1_001))
        assertFailsWith<FrameTooLargeException> { while (input.read() >= 0) Unit }
    }

    @Test
    fun aRefusedUpgradesBodyPassesUntouched() {
        // A 403 with a JSON body was read as frames ("{" has RSV bits set), and OkHttp lost the status it
        // reports as the refusal.
        val refused = "HTTP/1.1 403 Forbidden\r\nContent-Type: application/json\r\nContent-Length: 17\r\n\r\n".encodeToByteArray()
        val body = """{"error":"nope"}
""".encodeToByteArray()
        assertContentEquals(refused + body, stream(1_000, body, head = refused).drain())
    }

    companion object {
        const val CONTINUATION = 0x0
        const val TEXT = 0x1
        const val BINARY = 0x2
        const val PING = 0x9

        /** A server frame header (unmasked) announcing [length] bytes. */
        fun header(opcode: Int, length: Long, fin: Boolean = true, rsv1: Boolean = false): ByteArray {
            val out = ByteArrayOutputStream()
            out.write((if (fin) 0x80 else 0) or (if (rsv1) 0x40 else 0) or opcode)
            when {
                length in 0..125 -> out.write(length.toInt())
                length in 126..0xffff -> {
                    out.write(126)
                    out.write((length shr 8).toInt() and 0xff)
                    out.write(length.toInt() and 0xff)
                }
                else -> {
                    out.write(127)
                    for (shift in 56 downTo 0 step 8) out.write((length shr shift).toInt() and 0xff)
                }
            }
            return out.toByteArray()
        }

        /** A whole server frame of [length] bytes. */
        fun frame(opcode: Int, length: Int, fin: Boolean = true, rsv1: Boolean = false): ByteArray =
            header(opcode, length.toLong(), fin, rsv1) + ByteArray(length) { 'x'.code.toByte() }
    }
}
