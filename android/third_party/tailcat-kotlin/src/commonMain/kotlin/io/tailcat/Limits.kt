// SPDX-License-Identifier: BSD-3-Clause
// Copyright © 2026 Think Big Labs S.L.

// Local change: the memory limits against a hostile peer or relay, in one place (VENDORED.md, "Memory limits").
// Every length a peer declares is checked against these before anything is allocated for it.
package io.tailcat

internal object Limits {
    /** The largest packet a peer may send through a relay (Tailscale's `MaxPacketSize`). */
    const val PACKET = 64 shl 10

    /** A DERP frame that carries a packet: the 32-byte peer key, then the packet. */
    const val DERP_PACKET_FRAME = 32 + PACKET

    /**
     * Every other DERP frame we read into memory (greeting, server info, pings, health). A frame of a
     * type we do not use is skipped without being stored, but still no longer than [DERP_FRAME_MAXIMUM].
     */
    const val DERP_CONTROL_FRAME = 8 shl 10

    /** The largest length a DERP frame header may declare at all; past it the connection is dropped. */
    const val DERP_FRAME_MAXIMUM = (1 shl 20) + 64

    /** The relay's encrypted server info (handshake frame type 3). */
    const val DERP_SERVER_INFO = 64 shl 10

    /** The largest WireGuard message accepted: a transport message holding a full relayed packet. */
    const val WIREGUARD_MESSAGE = PACKET + 32

    /** Bytes of received packets waiting for the network thread to decrypt them. */
    const val NETWORK_QUEUE_BYTES = 4 shl 20

    /** Bytes of decrypted packets waiting for the engine thread to hand them to the IP stack. */
    const val ENGINE_QUEUE_BYTES = 4 shl 20

    /** Bytes buffered for the application across all the flows of one IP stack (each flow also has its window). */
    const val STACK_BUFFER_BYTES = 16 shl 20

    /** CBOR input of an address, and the size of its strings and collections. */
    const val CBOR_INPUT = 64 shl 10
}
