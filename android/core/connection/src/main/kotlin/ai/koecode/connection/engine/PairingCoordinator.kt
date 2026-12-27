// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ClientDescription
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ConnectionInfo
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.PairingCertificates
import ai.koecode.connection.PairingClaim
import ai.koecode.connection.PairingCredential
import ai.koecode.connection.PairingOutcome
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.ProtocolTimeouts
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionMode
import ai.koecode.connection.log
import ai.koecode.connection.monotonicMs
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.tls.Spki
import ai.koecode.connection.tls.toHex
import ai.koecode.koewire.EngineInfo
import java.io.Closeable
import java.io.IOException
import java.security.cert.X509Certificate
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.withContext

/**
 * Pairing with an engine: it leaves the engine in the [registry], pinned
 * by its SPKI; [EngineConnections] then connects it.
 *
 * - **Link** ([pair]): the link's hosts in order, the `fp` pinned from the first byte
 *   (no trust on first use), `pairing.claim` with the token.
 * - **PIN** ([startPin], on the LAN): the first certificate is accepted
 *   (trust on first use) and its short fingerprint shown ([PinPairing.fingerprint]) for the user to
 *   compare with the host's; then [PinPairing.claim] with the PIN, which the engine checks with the PIN
 *   exchange bound to the connection's two certificates ([PairingClaim]).
 *
 * Every pairing claims, also with a host whose `welcome` says it already knows this device: that is only
 * the host's word, and the certificate is pinned only after the token or the PIN (engine/docs/protocol.md
 * «Pairing»). Errors are [ConnectionError]s, each with its localized text in the screens.
 */
class PairingCoordinator(
    private val registry: EngineRegistry,
    private val dialer: EngineDialer,
    private val opener: ProtocolOpener,
    private val client: () -> ClientDescription,
    timeouts: ProtocolTimeouts = ProtocolTimeouts(),
    private val wallClock: () -> Long = System::currentTimeMillis,
    sessionContext: CoroutineContext = Dispatchers.Default,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    private val clock: () -> Long = ::monotonicMs,
) {
    private val contexts = SessionContexts(client, timeouts, logger, sessionContext)

    /** Only the winning welcome may spend the link token, even when already authenticated. */
    suspend fun pair(link: PairingLink): PairedEngine = registry.beginPairing().use {
        // The key the engine admits while its pairing window is open, kept as this engine's own once paired.
        val tailcat = link.tailcat?.let { TailcatRoute(it, NodeKey.generate()) }
        val routes = DirectRoutes.link(link.hosts, link.port)
        val winner = dialer.race(
            routes.snapshot(), ServerTrustPolicy.Pinned(link.spkiSha256),
            tailcat, opener, contexts, logger, 1, clock,
        )
        val viaTailcat = winner.route == ConnectionRoute.Tailcat
        val session = winner.session
        try {
            session.adopt()
            if (!registry.reserveClaim(link.token)) throw ConnectionError.PairingClosed("Link already claimed")
            val outcome = PairingClaim.claim(session, PairingCredential.Token(link.token), client(), link.spkiSha256, certificates = null, logger)
            val stored = store(
                outcome, session, routes = routes, port = link.port,
                remote = tailcat?.let { RemoteRoute(it.tailcat, it.nodeKey) },
            )
            // Paired through the tunnel: the key it used is the one the engine knows, also over an older one.
            return if (viaTailcat && tailcat != null && stored.remote?.nodeKey != tailcat.nodeKey) {
                registry.update(stored.id) { it.copy(remote = RemoteRoute(tailcat.tailcat, tailcat.nodeKey)) } ?: stored
            } else {
                stored
            }
        } finally {
            session.close()
            if (viaTailcat && tailcat != null) withContext(NonCancellable) { dialer.releaseTailcat(tailcat) }
        }
    }

    /**
     * Connects to [host]:[port] to pair by PIN, accepting its certificate on first use, and returns
     * the pairing open, with the fingerprint to show. Close it ([PinPairing.close]) when abandoned.
     */
    suspend fun startPin(host: String, port: Int): PinPairing {
        val guard = registry.beginPairing()
        try {
            val dialed = dialer.dial(endpointOf(host.trim(), port), ServerTrustPolicy.TrustOnFirstUse)
            val certificate = dialed.serverCertificate ?: run {
                dialed.channel.close()
                throw ConnectionError.HandshakeFailed(IOException("No server certificate captured"))
            }
            val session = opener.open(dialed.channel, pairingContext(dialed))
            logger.log("pairing_pin_open", "endpoint" to ConnectionRoute.Host(host).label(port), "protocol_version" to session.host.protocolVersion)
            return PinPairing(session, certificate, dialed.clientCertificate, host.trim(), port, guard)
        } catch (e: Throwable) {
            guard.close()
            throw e
        }
    }

    /**
     * A PIN pairing under way: the connection is open (trust on first use) and waits for the PIN.
     * The engine allows a few attempts on the same pairing; past them, [ConnectionError.TooManyAttempts].
     */
    inner class PinPairing internal constructor(
        private val session: ProtocolSession,
        private val certificate: X509Certificate,
        /** This device's certificate on the connection: with [certificate], what an engine's PIN exchange is bound to. */
        private val clientCertificate: X509Certificate?,
        val host: String,
        val port: Int,
        private val guard: AutoCloseable,
    ) : Closeable {
        /** The SHA-256 of the server's SPKI, as captured in the handshake. */
        val spkiSha256: ByteArray = Spki.sha256(certificate)

        /** The short fingerprint to compare with the one the host shows (`1A2B 3C4D 5E6F 7A8B`). */
        val fingerprint: String = Spki.shortFingerprint(spkiSha256)

        /** The host's name, as it is stored once paired ([nameOf]). */
        val hostName: String? get() = nameOf(session.host.engine, session.host)

        /**
         * Claims with [pin], checks the certificate the host returns against the one captured, stores
         * the host and closes the pairing. On failure it stays open (for another attempt where the host
         * allows it) and throws the [ConnectionError].
         */
        suspend fun claim(pin: String): PairedEngine {
            val certificates = clientCertificate?.let { PairingCertificates(server = certificate, client = it) }
            val outcome = PairingClaim.claim(session, PairingCredential.Pin(pin.trim()), client(), spkiSha256, certificates, logger)
            val stored = store(outcome, session, routes = DirectRoutes(RouteSource.Pin, listOf(DirectRoute(host, port))), port = port)
            close()
            return stored
        }

        override fun close() {
            session.close()
            guard.close()
        }
    }

    // --- Shared ------------------------------------------------------------------------------------

    // A new pairing starts a new continuity; the host's connection keeps its own.
    private fun pairingContext(dialed: DialedChannel) = contexts.of(dialed, SessionMode.Pairing, SessionContinuity())

    private suspend fun store(
        outcome: PairingOutcome,
        session: ProtocolSession,
        routes: DirectRoutes,
        port: Int,
        remote: RemoteRoute? = null,
    ): PairedEngine {
        val info = session.host
        val now = wallClock()
        val engine = PairedEngine(
            id = outcome.engine.engineId,
            name = nameOf(outcome.engine, info) ?: routes.rows.firstOrNull()?.host ?: outcome.engine.engineId,
            routes = routes,
            port = port,
            spkiPin = outcome.spkiSha256.toHex(),
            deviceId = outcome.deviceId.ifEmpty { null },
            addedAt = now,
            lastConnectedAt = now,
            remote = remote,
            // The engine's colour, so the lists show it from the start (the next `welcome` brings it again).
            color = outcome.engine.engineColor,
        )
        // An IOException from the store goes up as it is: the host is paired but could not be saved.
        return registry.upsert(engine)
    }
}

/**
 * A host's name: its engine's (`engine_name`), or else its machine's (`auth_status.hostname`). An engine's
 * machine may be named otherwise.
 */
private fun nameOf(engine: EngineInfo?, info: ConnectionInfo): String? = engine?.engineName?.takeIf { it.isNotBlank() } ?: info.hostName
