// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.testing

import ai.koecode.connection.FrameChannel
import ai.koecode.koewire.Frame
import ai.koecode.koewire.Message
import java.io.IOException
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.receiveAsFlow

/**
 * A connection in memory: [client] is the app's [FrameChannel], the rest is the host's end. For
 * protocol tests that need no TLS (the transport has its own tests).
 */
class FramePipe {
    private val toClient = Channel<ByteArray>(Channel.UNLIMITED)
    private val fromClient = Channel<ByteArray>(Channel.UNLIMITED)
    private val closedFlag = AtomicBoolean(false)

    /** Whether either end closed. */
    val isClosed: Boolean get() = closedFlag.get()

    /** The inbound limit the session set on [client] ([FrameChannel.setMaxFrameBytes]); null while none. */
    @Volatile var maxFrameBytes: Int? = null
        private set

    val client: FrameChannel = object : FrameChannel {
        override val incoming: Flow<ByteArray> = toClient.receiveAsFlow()

        override suspend fun send(frame: ByteArray) {
            if (closedFlag.get()) throw IOException("closed")
            fromClient.send(frame)
        }


        override fun close() = this@FramePipe.close()

        override fun setMaxFrameBytes(bytes: Int) {
            maxFrameBytes = bytes
        }
    }

    /** The host sends raw bytes. */
    suspend fun sendBytes(bytes: ByteArray) = toClient.send(bytes)

    /** The host sends a KoeWire frame (MessagePack). */
    suspend fun send(frame: Frame) = sendBytes(frame.encode())

    /** The host sends a KoeWire message, with [seq] when it is an event. */
    suspend fun send(message: Message, seq: Long? = null) = send(Frame(message, seq))

    /** The next frame the app sent, raw. */
    suspend fun receiveBytes(): ByteArray = fromClient.receive()

    /** The next KoeWire frame the app sent. */
    suspend fun receive(): Frame = Frame.decode(receiveBytes())

    /** The next frame the app sent, if one is already there. */
    fun poll(): Frame? = fromClient.tryReceive().getOrNull()?.let { Frame.decode(it) }

    /** Either end closes the connection. */
    fun close() {
        if (!closedFlag.compareAndSet(false, true)) return
        toClient.close()
        fromClient.close()
    }
}
