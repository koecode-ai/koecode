// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import kotlinx.coroutines.flow.Flow

/**
 * The raw frames of one connection to a host, in its own protocol and encoding
 * (`transport.WebSocketConnection` over mTLS; an in-memory pair in tests).
 */
interface FrameChannel {
    /**
     * Frames received from the host, in order (a text frame as its UTF-8 bytes); completes when the
     * connection closes. One collector only.
     */
    val incoming: Flow<ByteArray>

    /** Sends one binary frame to the host; throws an `IOException` when the connection is closed. */
    suspend fun send(frame: ByteArray)

    /** Closes the connection. */
    fun close()

    /**
     * Sets the largest inbound message accepted from here on; a larger one closes the connection
     * ([ai.koecode.connection.koewire.KoeWireSession.maxInboundFrameBytes]).
     */
    fun setMaxFrameBytes(bytes: Int) {}
}
