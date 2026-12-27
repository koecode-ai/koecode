// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.pairing

import ai.koecode.connection.engine.PairedEngine
import ai.koecode.connection.engine.PairingCoordinator
import ai.koecode.connection.engine.PairingLink
import java.io.Closeable

/** What the pairing screen asks of the connection layer ([PairingCoordinator]), as an interface for its tests. */
interface Pairer {
    /** Pairs with the engine of [link] (its `fp` pinned from the first byte). Throws ConnectionError. */
    suspend fun pair(link: PairingLink): PairedEngine

    /** Opens a PIN pairing with [host]:[port], trusting its certificate on first use. Throws ConnectionError. */
    suspend fun startPin(host: String, port: Int): PinSession
}

/** A PIN pairing open on a host, waiting for the PIN ([PairingCoordinator.PinPairing]). */
interface PinSession : Closeable {
    val host: String
    val port: Int

    /** The SHA-256 of the engine's SPKI, captured on first use: which engine it is. */
    val spkiSha256: ByteArray

    val hostName: String?

    suspend fun claim(pin: String): PairedEngine
}

/** The app's [Pairer]: the [PairingCoordinator] of the AppGraph. */
class CoordinatorPairer(private val coordinator: PairingCoordinator) : Pairer {
    override suspend fun pair(link: PairingLink): PairedEngine = coordinator.pair(link)

    override suspend fun startPin(host: String, port: Int): PinSession {
        val pairing = coordinator.startPin(host, port)
        return object : PinSession {
            override val host: String get() = pairing.host
            override val port: Int get() = pairing.port
            override val spkiSha256: ByteArray get() = pairing.spkiSha256
            override val hostName: String? get() = pairing.hostName

            override suspend fun claim(pin: String): PairedEngine = pairing.claim(pin)

            override fun close() = pairing.close()
        }
    }
}
