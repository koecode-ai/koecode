// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.connection.PairingOutcome
import ai.koecode.connection.testing.ClientHarness
import ai.koecode.connection.testing.SoftwareIdentity
import ai.koecode.connection.transport.TransportConfig

/**
 * The app's side against a [FakeEngine] over real mutual TLS on the loopback ([ClientHarness]): KoeWire,
 * TLS 1.3 by default.
 */
class EngineHarness(
    val engine: FakeEngine = FakeEngine().start(),
    transportConfig: TransportConfig = TransportConfig(),
    identity: SoftwareIdentity = SoftwareIdentity.generate("Pixel 9"),
) : ClientHarness(transportConfig, identity) {
    override val hostPort: Int get() = engine.port
    override val hostSpkiSha256: ByteArray get() = engine.spkiSha256

    /** Pairs through a new window of the engine by its PIN (trust on first use); the pairing session is closed after. */
    suspend fun pairByPin(): PairingOutcome = claimByPin(engine.openPairing().pin)

    override fun closeHosts() = engine.close()
}
