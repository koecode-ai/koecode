// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.transport

import java.io.IOException
import java.io.InputStream
import java.net.ProtocolException

/**
 * The largest inbound WebSocket message of one connection, which the connection can raise after it
 * opened ([WebSocketConnection.setMaxFrameBytes]).
 */
internal class InboundFrameLimit(bytes: Int, val onRead: () -> Unit = {}) {
    @Volatile var bytes: Int = bytes
}

/** The host sent a message larger than the limit: the connection is closed before any of it is buffered. */
class FrameTooLargeException(val bytes: Long, val limit: Int) :
    IOException("Inbound message of $bytes bytes over the limit of $limit")

/**
 * Watches the bytes OkHttp reads from the TLS socket and fails the read as soon as a frame header
 * announces a message over [limit]: OkHttp buffers a whole message before handing it over, with no
 * size limit of its own, so the check has to happen below it.
 *
 * - The HTTP head (up to the blank line) passes untouched; from there on, after a `101`, the stream is
 *   WebSocket frames from the server, unmasked (RFC 6455 §5.2). Any other answer's body passes untouched
 *   too, so that OkHttp sees the refusal and its status.
 * - A message is its first data frame plus its continuations; control frames between them do not count
 *   (OkHttp refuses those over 125 bytes itself).
 * - Any RSV bit fails the read: the engine does not negotiate `permessage-deflate`, and a
 *   compressed message could inflate past the limit inside OkHttp.
 */
internal class FrameLimitInputStream(
    private val delegate: InputStream,
    private val limit: InboundFrameLimit,
) : InputStream() {
    private var inHttpHead = true
    private var headEndMatched = 0

    /** The start of the HTTP status line, as far as the status code. */
    private val statusLine = StringBuilder()

    /** The server did not switch to WebSocket: nothing more to watch. */
    private var passThrough = false
    private val header = ByteArray(MAX_HEADER_BYTES)
    private var headerFill = 0
    private var headerSize = 0
    private var payloadLeft = 0L
    private var messageBytes = 0L

    override fun read(): Int {
        val b = delegate.read()
        if (b >= 0) limit.onRead()
        if (b >= 0 && !passThrough) scan(b.toByte())
        return b
    }

    override fun read(b: ByteArray, off: Int, len: Int): Int {
        val n = delegate.read(b, off, len)
        if (n > 0) limit.onRead()
        var i = off
        val end = off + maxOf(n, 0)
        while (i < end && !passThrough) {
            if (payloadLeft > 0) {
                val skipped = minOf(payloadLeft, (end - i).toLong()).toInt()
                payloadLeft -= skipped
                i += skipped
            } else {
                scan(b[i++])
            }
        }
        return n
    }

    override fun available(): Int = delegate.available()

    override fun close() = delegate.close()

    private fun scan(byte: Byte) {
        when {
            inHttpHead -> {
                if (statusLine.length < STATUS_LINE_START) statusLine.append(byte.toInt().toChar())
                headEndMatched = when {
                    byte == HEAD_END[headEndMatched] -> headEndMatched + 1
                    byte == HEAD_END[0] -> 1
                    else -> 0
                }
                if (headEndMatched == HEAD_END.size) {
                    inHttpHead = false
                    // "HTTP/1.1 101 Switching Protocols"
                    passThrough = statusLine.split(' ').getOrNull(1) != SWITCHING_PROTOCOLS
                }
            }
            payloadLeft > 0 -> payloadLeft--
            else -> {
                header[headerFill++] = byte
                if (headerFill == 2) headerSize = 2 + extendedLengthBytes(header[1]) + if (header[1].toInt() and 0x80 != 0) 4 else 0
                if (headerFill >= 2 && headerFill == headerSize) frameHeader()
            }
        }
    }

    private fun frameHeader() {
        headerFill = 0
        val b0 = header[0].toInt()
        if (b0 and 0x70 != 0) throw ProtocolException("WebSocket frame with RSV bits (compression is not accepted)")
        val opcode = b0 and 0x0f
        val payload = payloadLength()
        if (opcode < CONTROL_OPCODES) {
            messageBytes = if (opcode == CONTINUATION) messageBytes + payload else payload
            if (messageBytes > limit.bytes) throw FrameTooLargeException(messageBytes, limit.bytes)
            if (b0 and 0x80 != 0) messageBytes = 0
        }
        payloadLeft = payload
    }

    private fun payloadLength(): Long {
        val short = header[1].toInt() and 0x7f
        val bytes = extendedLengthBytes(header[1])
        if (bytes == 0) return short.toLong()
        var length = 0L
        for (i in 0 until bytes) length = (length shl 8) or (header[2 + i].toLong() and 0xff)
        // A 64-bit length with its top bit set is invalid (RFC 6455 §5.2): treat it as over any limit.
        if (length < 0) throw FrameTooLargeException(Long.MAX_VALUE, limit.bytes)
        return length
    }

    private fun extendedLengthBytes(b1: Byte): Int = when (b1.toInt() and 0x7f) {
        126 -> 2
        127 -> 8
        else -> 0
    }

    private companion object {
        val HEAD_END = "\r\n\r\n".encodeToByteArray()
        const val SWITCHING_PROTOCOLS = "101"
        /** "HTTP/1.1 101 ", with room for a longer version. */
        const val STATUS_LINE_START = 16
        /** 2 bytes, an 8-byte length, a 4-byte mask (a server never masks, but the size is fixed by the header). */
        const val MAX_HEADER_BYTES = 14
        const val CONTINUATION = 0x0
        const val CONTROL_OPCODES = 0x8
    }
}
