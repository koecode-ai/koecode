// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.connection.koewire.KoeWireSession
import ai.koecode.koewire.AuthStatus
import ai.koecode.koewire.Frame
import ai.koecode.koewire.Close
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.KoeWireException
import ai.koecode.koewire.Message
import ai.koecode.koewire.MessageType
import kotlinx.coroutines.flow.firstOrNull
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Opens a connection from the host's first frame, `auth_status`, read with koewire:
 * `protocol_version` ≥ 4 is an engine, spoken to in KoeWire ([KoeWireSession]); anything older is
 * [ConnectionError.ProtocolIncompatible], which does not reconnect.
 */
class ProtocolOpener {
    /**
     * Reads `auth_status` from [channel], opens the session of its protocol and suspends until its
     * handshake is done. Throws [ConnectionError]; the channel is closed then, and with any other failure too.
     */
    suspend fun open(channel: FrameChannel, context: SessionContext): KoeWireSession {
        try {
            // Wrapped so that a channel closed before any frame (null inside) is told from the timeout. A
            // handshake that stalls is a lost connection (a weak network as likely as the host), not a
            // host's fault: it keeps the usual backoff.
            // The race owns one deadline across both frames.
            val received = if (context.deferAdoption) listOf(channel.incoming.firstOrNull())
            else withTimeoutOrNull(context.timeouts.handshakeMs) { listOf(channel.incoming.firstOrNull()) }
                ?: throw ConnectionError.ConnectionLost("No auth_status within ${context.timeouts.handshakeMs} ms")
            val first = received.single() ?: throw ConnectionError.ConnectionLost("Closed before auth_status")
            val status = readAuthStatus(first)
            val version = status.protocolVersion
            context.logger.log("protocol_choice", "protocol_version" to version)
            if (status.full == null) incompatibleVersion(version, status.minimum)?.let { throw it }
            return KoeWireSession.open(
                channel,
                status.full ?: throw ConnectionError.ProtocolViolation("Unreadable KoeWire auth_status: ${status.error}"),
                context,
            )
        } catch (e: Throwable) {
            // Whatever ends the opening (a ConnectionError, cancellation, anything unexpected) leaves no channel
            // open: not every caller closes it.
            channel.close()
            throw e
        }
    }

    /** What the first frame says: its version always, the whole `auth_status` when it reads as KoeWire. */
    internal class FirstFrame(val protocolVersion: Long, val full: AuthStatus?, val error: String?, val minimum: Long? = null)

    internal companion object {
        /**
         * Reads the `auth_status` of any host with koewire. An older host's may not read as KoeWire: then its
         * `protocol_version` is taken from the raw fields, so that it is refused as incompatible.
         */
        fun readAuthStatus(bytes: ByteArray): FirstFrame {
            val frame = try {
                Frame.decode(bytes)
            } catch (e: KoeWireException) {
                throw ConnectionError.ProtocolViolation("First frame unreadable: ${e.message}")
            }
            val message = frame.message
            if (message is Close) throw ConnectionError.fromClose(message.code, message.message)
            if (message is AuthStatus) return FirstFrame(message.protocolVersion, message, null)
            if (message is Message.Unknown && message.messageType == MessageType.AuthStatus) {
                fun number(key: String) = (message.raw[key] as? KoeValue.Int)?.value
                    ?: (message.raw[key] as? KoeValue.Double)?.value?.takeIf { it % 1.0 == 0.0 }?.toLong()
                val version = number("protocol_version")
                if (version != null) return FirstFrame(version, null, frame.decodeError?.message, number("min_protocol_version"))
            }
            throw ConnectionError.ProtocolViolation("First frame is ${frame.type}, not auth_status")
        }
    }
}
