// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.testing

import ai.koecode.connection.ClientDescription
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.DeviceRpcResponder
import ai.koecode.connection.PairingCertificates
import ai.koecode.connection.PairingClaim
import ai.koecode.connection.PairingCredential
import ai.koecode.connection.PairingOutcome
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.ProtocolTimeouts
import ai.koecode.connection.SessionContext
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionEvent
import ai.koecode.connection.SessionMode
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.transport.Endpoint
import ai.koecode.connection.transport.TlsInfo
import ai.koecode.connection.transport.TransportConfig
import ai.koecode.connection.transport.TransportException
import ai.koecode.connection.transport.WebSocketConnection
import ai.koecode.connection.transport.WebSocketTransport
import ai.koecode.koewire.Message
import ai.koecode.koewire.TerminalOut
import java.io.Closeable
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeout

/** The app as the tests describe it to every host. */
val CLIENT = ClientDescription(
    deviceName = "Pixel 9",
    appVersion = "0.1.0",
    osVersion = "Android 16 (API 36)",
    deviceModel = "Pixel 9",
    isTablet = false,
)

/**
 * The app's side against a fake host over real mutual TLS on the loopback: one software identity, the
 * transport of core:connection, the protocol opener and the host's [SessionContinuity] (as a
 * EngineConnection keeps them). The fake engine's tests (EngineHarness) subclass it with their host.
 */
abstract class ClientHarness(
    transportConfig: TransportConfig,
    val identity: SoftwareIdentity,
) : Closeable {
    val transport = WebSocketTransport(config = transportConfig)
    val continuity = SessionContinuity()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val sessions = mutableListOf<ProtocolSession>()

    /** The host's port, read at every connection. */
    protected abstract val hostPort: Int

    /** The SHA-256 of the host's SPKI, as stored after pairing. */
    protected abstract val hostSpkiSha256: ByteArray

    /** Closes the fake hosts, after the harness's own sessions and transport. */
    protected abstract fun closeHosts()

    /** The TLS facts of the last connection opened by [open] (the certificate captured by trust on first use). */
    @Volatile var lastTls: TlsInfo? = null
        private set

    val endpoint: Endpoint get() = Endpoint("127.0.0.1", hostPort)

    /** The host's pin, as stored after pairing. */
    val pinned: ServerTrustPolicy get() = ServerTrustPolicy.Pinned(hostSpkiSha256)

    /** Opens the WebSocket; a failed attempt is thrown as the common [ConnectionError]. */
    suspend fun connectSocket(trust: ServerTrustPolicy = pinned, to: Endpoint = endpoint): WebSocketConnection =
        try {
            transport.connect(to, identity, trust)
        } catch (e: TransportException) {
            throw ConnectionError.fromTransport(e)
        }

    /** Connects (to [port], the host's by default) and opens the protocol session. */
    suspend fun open(
        trust: ServerTrustPolicy = pinned,
        mode: SessionMode = SessionMode.Paired,
        port: Int = hostPort,
        continuity: SessionContinuity = this.continuity,
        /** What the app tells the host, with the capabilities it announces. */
        client: ClientDescription = CLIENT,
        /** Who answers the host's device calls (none by default). */
        deviceRpc: DeviceRpcResponder = DeviceRpcResponder.NONE,
    ): ProtocolSession {
        val socket = connectSocket(trust, Endpoint("127.0.0.1", port))
        lastTls = socket.tls
        val context = SessionContext(
            client = client,
            mode = mode,
            continuity = continuity,
            serverCertificate = socket.tls.serverCertificate,
            timeouts = ProtocolTimeouts(handshakeMs = 5_000),
            engineId = if (mode == SessionMode.Paired) HOST_ID else null,
            deviceRpc = deviceRpc,
        )
        return ProtocolOpener().open(socket, context).also { synchronized(sessions) { sessions += it } }
    }

    /** The certificates of the last connection opened by [open], as a PIN claim binds them ([PairingClaim]). */
    val lastCertificates: PairingCertificates
        get() = PairingCertificates(server = lastTls?.serverCertificate ?: error("no certificate captured"), client = identity.certificate)

    /**
     * A pairing connection (trust on first use, as when pairing by PIN) and its
     * claim by [pin], bound to that connection's certificates; the pairing session is closed after.
     */
    suspend fun claimByPin(pin: String): PairingOutcome {
        val session = open(ServerTrustPolicy.TrustOnFirstUse, SessionMode.Pairing)
        val captured = lastTls?.serverSpkiSha256 ?: error("no certificate captured")
        try {
            return PairingClaim.claim(session, PairingCredential.Pin(pin), CLIENT, captured, lastCertificates)
        } finally {
            session.close()
        }
    }

    /** The session's events, collected from now on into a channel. */
    fun collect(session: ProtocolSession): Channel<SessionEvent> {
        val channel = Channel<SessionEvent>(Channel.UNLIMITED)
        scope.launch {
            session.events.collect { channel.send(it) }
            channel.close()
        }
        return channel
    }

    override fun close() {
        synchronized(sessions) { sessions.forEach { it.close() } }
        scope.cancel()
        transport.shutdown()
        closeHosts()
    }
}

/** The id the harness gives the host it pairs with, as a EngineConnection would (`SessionContext.engineId`). */
const val HOST_ID = "test-host"

/** The next event, within [timeoutMs]. */
suspend fun Channel<SessionEvent>.next(timeoutMs: Long = 5_000): SessionEvent = withTimeout(timeoutMs) { receive() }

/** The next message, an event's or a stream frame's (a resync is skipped). */
suspend fun Channel<SessionEvent>.message(): Message = when (val event = next()) {
    is SessionEvent.Event -> event.frame.message
    is SessionEvent.Stream -> event.frame.message
    is SessionEvent.Resynced -> message()
}

/** The next messages until one is a [T]; the terminal's output in between, joined, comes with it. */
suspend inline fun <reified T : Message> Channel<SessionEvent>.until(): Pair<T, String> {
    val output = StringBuilder()
    while (true) {
        when (val message = message()) {
            is T -> return message to output.toString()
            is TerminalOut -> output.append(message.data.decodeToString())
            else -> Unit
        }
    }
}

/** Waits until [condition] holds, polling. */
suspend fun waitUntil(timeoutMs: Long = 5_000, what: String = "condition", condition: () -> Boolean) {
    try {
        withTimeout(timeoutMs) {
            while (!condition()) delay(10)
        }
    } catch (e: TimeoutCancellationException) {
        throw AssertionError("Timed out waiting for $what", e)
    }
}
