// SPDX-License-Identifier: BSD-3-Clause
// Copyright © 2026 Think Big Labs S.L.

// Local change: the fuzz targets of the fork (VENDORED.md, "Fuzzing"). Each target feeds arbitrary bytes to a
// parser a peer or a QR code reaches. A refusal (the exceptions in [expected]) is the parser doing its job; any
// other throwable (an index out of bounds, a negative size, OutOfMemoryError, StackOverflowError) is a finding.
package io.tailcat

import io.tailcat.crypto.NaClBox
import io.tailcat.crypto.TailcatCrypto
import io.tailcat.wireguard.WireGuard
import java.nio.charset.CharacterCodingException

internal object FuzzTargets {
    /** Fixed keys, so that a corpus file means the same on every run. */
    private val clientKey = ByteArray(32) { (it + 1).toByte() }
    private val serverKey = ByteArray(32) { (it + 101).toByte() }
    private val serverPublic = TailcatCrypto.publicKey(serverKey)
    private val clientPublic = TailcatCrypto.publicKey(clientKey)

    val names = listOf("address", "derp", "disco", "wireguard")

    fun run(name: String, input: ByteArray) = when (name) {
        "address" -> address(input)
        "derp" -> derp(input)
        "disco" -> disco(input)
        "wireguard" -> wireguard(input)
        else -> error("Unknown fuzz target $name")
    }

    /** Whether [failure] is a refusal of the input rather than a defect of the parser. */
    fun expected(failure: Throwable): Boolean = failure is IllegalArgumentException || failure is IllegalStateException ||
        failure is TailcatException || failure is TailcatClosedException || failure is TailcatCrypto.CryptoException ||
        failure is WireGuard.WireGuardException || failure is CharacterCodingException

    private inline fun refused(block: () -> Unit) {
        try { block() } catch (failure: Throwable) { if (!expected(failure)) throw failure }
    }

    /** The CBOR decoder, then the same bytes as a `tc` address, then the input read as the text of a link. */
    private fun address(input: ByteArray) {
        refused { Cbor.decode(input) }
        refused { TailcatAddress.parse("tc" + Base64Url.encode(input)) }
        refused { TailcatAddress.parse(input.decodeToString()) }
    }

    /** The input is what the relay sends: first the handshake (both modes), then a stream of frames. */
    private fun derp(input: ByteArray) {
        val identity = NodePrivateKey(clientKey)
        for (fast in listOf(false, true)) refused {
            val stream = Stream(input)
            val metadata = if (fast) DerpTlsMetadata(NodePublicKey(serverPublic), 1) else null
            DerpHandshake(identity, "relay.test", metadata, null, stream::read, {}).authenticate()
        }
        refused {
            val stream = Stream(input)
            while (true) {
                val frame = readDerpFrame(stream::read)
                // The checks of DerpTransport's reader, per type.
                when (frame.type) {
                    5 -> { require(frame.payload.size in 32..Limits.DERP_PACKET_FRAME); NodePublicKey(frame.payload.copyOfRange(0, 32)) }
                    6 -> require(frame.payload.isEmpty())
                    0x12, 0x13 -> require(frame.payload.size == 8)
                    8 -> require(frame.payload.size >= 32)
                    0x15 -> { require(frame.payload.size == 8); frame.payload.be32(0) }
                }
            }
        }
    }

    /** Disco messages in clear and sealed, and STUN responses. */
    private fun disco(input: ByteArray) {
        refused { DiscoveryMessage.decode(input) }
        refused { Discovery.open(input, serverKey) }
        // A sealed message whose plaintext is the input reaches the decoder after authentication.
        refused {
            val nonce = ByteArray(24) { it.toByte() }
            val packet = Discovery.magic + clientPublic + nonce + NaClBox.seal(input, nonce, serverPublic, clientKey)
            Discovery.open(packet, serverKey)
        }
        refused { Stun.response(input, if (input.size >= 20) input.copyOfRange(8, 20) else ByteArray(12)) }
    }

    /** WireGuard messages to a fresh peer and to one with an established session. */
    private fun wireguard(input: ByteArray) {
        refused { WireGuard(serverKey, clientPublic).receive(input, 1_000) }
        refused {
            val (client, server) = establishedPair()
            server.receive(input, 2_000)
            client.receive(input, 2_000)
        }
    }

    fun establishedPair(): Pair<WireGuard, WireGuard> {
        val client = WireGuard(clientKey, serverPublic); val server = WireGuard(serverKey, clientPublic)
        val initiation = client.initiate(1_000)
        val response = server.receive(initiation, 1_000).response ?: error("No handshake response")
        client.receive(response, 1_000)
        return client to server
    }

    /** Valid inputs the mutations start from; a corpus folder adds to them. */
    fun seeds(name: String): List<ByteArray> = when (name) {
        "address" -> {
            val address = TailcatAddress(NodePublicKey(serverPublic), clientPublic, PresharedKey(ByteArray(32) { 7 }),
                listOf(DERPRegion(1, listOf(DERPNode("relay.test", "1a", 1, "", "192.0.2.1", "2001:db8::1", 3478, 443)), "r", "Region")), 1)
            listOf(Base64Url.decode(address.encode().substring(2)), address.encode().encodeToByteArray())
        }
        "derp" -> {
            val greeting = DerpFrame(1, "DERP🔑".encodeToByteArray() + serverPublic + ByteArray(8)).encode()
            val nonce = ByteArray(24) { 3 }
            val info = DerpFrame(3, nonce + NaClBox.seal("{\"version\":2}".encodeToByteArray(), nonce, clientPublic, serverKey)).encode()
            val upgrade = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: DERP\r\nConnection: Upgrade\r\n\r\n".encodeToByteArray()
            listOf(upgrade + greeting + info, greeting + info,
                DerpFrame(5, clientPublic + ByteArray(100)).encode() + DerpFrame(0x12, ByteArray(8)).encode() +
                    DerpFrame(0x15, ByteArray(8)).encode() + DerpFrame(6, ByteArray(0)).encode())
        }
        "disco" -> listOf(
            DiscoveryMessage.Ping(ByteArray(12) { 1 }, clientPublic).encode(),
            DiscoveryMessage.CallMeMaybe(listOf(io.tailcat.platform.Endpoint("192.0.2.1", 41641))).encode(),
            Discovery.seal(DiscoveryMessage.Pong(ByteArray(12), io.tailcat.platform.Endpoint("2001:db8::1", 1)), serverPublic, clientKey),
            Stun.request(ByteArray(12) { 9 }),
        )
        "wireguard" -> {
            val (client, _) = establishedPair()
            listOf(WireGuard(clientKey, serverPublic).initiate(1_000), client.encrypt(ByteArray(60) { 0x45 }, 1_000))
        }
        else -> error("Unknown fuzz target $name")
    }

    /** A relay connection that hands out the input and then reports the end of the stream. */
    private class Stream(private val bytes: ByteArray) {
        private var at = 0
        fun read(target: ByteArray, offset: Int, length: Int): Int {
            if (at >= bytes.size) return -1
            val count = minOf(length, bytes.size - at)
            bytes.copyInto(target, offset, at, at + count); at += count
            return count
        }
    }
}
