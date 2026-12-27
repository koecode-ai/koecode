// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ClientDescription
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.DeviceRpcResponder
import ai.koecode.connection.FrameChannel
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.ProtocolTimeouts
import ai.koecode.connection.SessionContext
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionMode
import ai.koecode.connection.SessionState
import ai.koecode.connection.identity.ClientIdentityStore
import ai.koecode.connection.log
import ai.koecode.connection.koewire.KoeWireSession
import ai.koecode.connection.tls.MutualTls
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.transport.Endpoint
import ai.koecode.connection.transport.TailcatSocket
import ai.koecode.connection.transport.TailcatTunnel
import ai.koecode.connection.transport.TransportException
import ai.koecode.connection.transport.WebSocketTransport
import ai.koecode.connection.tunnel.TunnelException
import ai.koecode.connection.tunnel.TunnelSocketOpener
import ai.koecode.connection.tunnel.TunnelWay
import ai.koecode.koewire.Frame
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Socket
import java.security.cert.X509Certificate
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.filterIsInstance
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.yield

/**
 * An open connection to a host, before its protocol: the frames, the server's certificate and this
 * device's own (the one offered in the handshake), which a PIN pairing binds the PIN to.
 */
class DialedChannel(
    val channel: FrameChannel,
    val serverCertificate: X509Certificate?,
    val clientCertificate: X509Certificate? = null,
    internal val peer: java.net.InetAddress? = null,
    internal val path: (() -> EnginePath)? = null,
)

/** Opens the connections of [EngineConnection] and [PairingCoordinator] (a fake in the unit tests). */
fun interface EngineDialer {
    /**
     * Connects to [endpoint], judging the server by [trust], and suspends until the connection is
     * open. Throws [ConnectionError] ([ConnectionError.PinRejected], [ConnectionError.Unreachable]…).
     * Cancelling it abandons the attempt.
     */
    suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy): DialedChannel

    /**
     * Connects to [port] of the engine inside its Tailcat tunnel ([route]), judging the server by [trust]
     * as [dial] does. A tunnel that cannot start or reach the engine is [ConnectionError.Unreachable].
     * A dialer without Tailcat has no such route.
     */
    suspend fun dialTailcat(route: TailcatRoute, port: Int, trust: ServerTrustPolicy): DialedChannel =
        throw ConnectionError.Unreachable(IOException("No Tailcat route"))

    /**
     * No connection needs [route]'s tunnel any more (connected by a host, or stopped): it is closed, if
     * open. The next [dialTailcat] starts it again.
     */
    suspend fun releaseTailcat(route: TailcatRoute) = Unit
}

/**
 * The way into an engine through its Tailcat tunnel: its address ([tailcat], a secret) and this device's
 * node key for it. [toString] shows neither.
 */
class TailcatRoute(val tailcat: String, val nodeKey: NodeKey) {
    internal val startLock = kotlinx.coroutines.sync.Mutex()
    override fun toString(): String = "TailcatRoute(<redacted>)"
}

/**
 * Opens (or reuses) the Tailcat tunnel of a [TailcatRoute], one per engine: the app's real ones
 * ([TailcatClients]), or a fake in the tests. Its lifecycle: opened by the first
 * dial that needs it, closed by [release] when the connection no longer needs it;
 * the open ones hear of network changes and of the return to the foreground.
 */
fun interface TailcatTunnels {
    /** The tunnel to the engine of [route], started if needed. Throws [IOException] when it cannot start. */
    suspend fun tunnel(route: TailcatRoute): TailcatTunnel

    /** Closes [route]'s tunnel, if open. */
    suspend fun release(route: TailcatRoute) = Unit

    /**
     * [route]'s tunnel if it is open now, never starting it: the loopback tunnels ride the tunnel of the live KoeWire
     * connection, and must not keep one alive that the connection released.
     */
    fun opened(route: TailcatRoute): TailcatTunnel? = null

    /** The device's network changed: every open tunnel looks for its path again. */
    fun notifyNetworkChanged() = Unit

    /** The app came back to the foreground: every open tunnel checks its path now. */
    fun wake() = Unit
}

/**
 * The real dialer: mutual TLS WebSocket ([WebSocketTransport]) as the app's one identity, which it reads on
 * [io] (the first dial creates the key in the Keystore).
 *
 * It also opens the loopback tunnels' TLS connections ([TunnelSocketOpener]): the same identity, the same
 * [MutualTls] and pin, by the way the KoeWire connection went.
 */
class TransportDialer(
    private val transport: WebSocketTransport,
    private val identity: ClientIdentityStore,
    private val io: CoroutineDispatcher = Dispatchers.IO,
    /** Where the Tailcat tunnels come from; none: no engine is dialled through Tailcat. */
    private val tunnels: TailcatTunnels? = null,
    private val directPath: (java.net.InetAddress, java.net.InetAddress) -> EnginePath.Direct = { _, _ -> EnginePath.UnknownDirect },
) : EngineDialer, TunnelSocketOpener {
    override fun openTls(way: TunnelWay, timeoutMs: Long): Socket {
        val attempt = MutualTls.newAttempt(identity.getOrCreate(), way.trust)
        val timeout = timeoutMs.coerceIn(1, Int.MAX_VALUE.toLong()).toInt()
        val (raw, host) = try {
            when (val route = way.route) {
                is ConnectionRoute.Host -> Socket().apply { connect(InetSocketAddress(route.host, way.port), timeout) } to route.host
                ConnectionRoute.Tailcat -> {
                    val tunnel = way.tailcat?.let { tunnels?.opened(it) }
                        ?: throw TunnelException.Unreachable(IOException("The Tailcat tunnel is not open"))
                    TailcatSocket(tunnel, way.port).apply { connect(null, timeout) } to Endpoint.TAILCAT_HOST
                }
            }
        } catch (e: TunnelException) {
            throw e
        } catch (e: IOException) {
            throw TunnelException.Unreachable(e)
        }
        return try {
            MutualTls.handshake(raw, host, way.port, attempt, listOf("http/1.1"), timeoutMs)
        } catch (e: IOException) {
            runCatching { raw.close() }
            if (attempt.trustManager.rejectedServer) throw TunnelException.PinRejected(e)
            throw TunnelException.Unreachable(e)
        }
    }

    override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy): DialedChannel {
        val clientIdentity = withContext(io) { identity.getOrCreate() }
        val connection = try {
            transport.connect(endpoint, clientIdentity, trust)
        } catch (e: TransportException) {
            throw ConnectionError.fromTransport(e)
        }
        val path = connection.capture.endpoints?.let { (local, remote) -> directPath(local, remote) } ?: EnginePath.UnknownDirect
        return DialedChannel(connection, connection.tls.serverCertificate, clientIdentity.certificate, connection.capture.endpoints?.second) { path }
    }

    override suspend fun dialTailcat(route: TailcatRoute, port: Int, trust: ServerTrustPolicy): DialedChannel {
        val source = tunnels ?: return super.dialTailcat(route, port, trust)
        val tunnel = try {
            source.tunnel(route)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // A relay down, a map that leads nowhere, a start that timed out: never the engine's answer.
            throw ConnectionError.Unreachable(IOException("Tailcat tunnel did not start (${e::class.simpleName})", e))
        }
        val clientIdentity = withContext(io) { identity.getOrCreate() }
        val connection = try {
            transport.connect(Endpoint.tailcat(port), clientIdentity, trust, tunnel)
        } catch (e: TransportException) {
            throw ConnectionError.fromTransport(e)
        }
        return DialedChannel(connection, connection.tls.serverCertificate, clientIdentity.certificate) {
            EnginePath.Tunnel((tunnel as? ai.koecode.connection.transport.TailcatTunnelClient)?.path)
        }
    }

    override suspend fun releaseTailcat(route: TailcatRoute) {
        tunnels?.release(route)
    }
}

/** [host]:[port] as an [Endpoint]; one it cannot be (a blank host, a port out of range) is unreachable. */
internal fun endpointOf(host: String, port: Int): Endpoint = try {
    Endpoint(host, port)
} catch (e: IllegalArgumentException) {
    throw ConnectionError.Unreachable(e)
}

/**
 * The [SessionContext] of every session opened over a dialed channel: the same client, timings, logger
 * and coroutines for a host's connection ([EngineConnection]) and a pairing ([PairingCoordinator]).
 */
internal class SessionContexts(
    private val client: () -> ClientDescription,
    private val timeouts: ProtocolTimeouts,
    private val logger: ConnectionLogger,
    private val coroutineContext: CoroutineContext,
    /** Who answers the device calls of a paired engine's sessions. */
    private val deviceRpc: DeviceRpcResponder = DeviceRpcResponder.NONE,
) {
    /** [engineId]: the paired engine's, null while pairing (its sessions answer no device call). */
    fun of(
        dialed: DialedChannel,
        mode: SessionMode,
        continuity: SessionContinuity,
        engineId: String? = null,
        deferAdoption: Boolean = false,
        onEvent: (Frame) -> Unit = {},
    ) = SessionContext(
        // Read at every connection: the device name may change.
        client = client(),
        mode = mode,
        continuity = continuity,
        serverCertificate = dialed.serverCertificate,
        timeouts = timeouts,
        logger = logger,
        coroutineContext = coroutineContext,
        engineId = engineId,
        deferAdoption = deferAdoption,
        deviceRpc = if (engineId != null) deviceRpc else DeviceRpcResponder.NONE,
        onEvent = onEvent,
    )
}

internal class Winner(val route: ConnectionRoute, val port: Int, val session: KoeWireSession, val path: (() -> EnginePath)?, val peer: java.net.InetAddress?)

internal fun ConnectionRoute.label(port: Int): String = when (this) {
    ConnectionRoute.Tailcat -> "tunnel"
    is ConnectionRoute.Host -> Endpoint(host, port).logLabel
}

private class Candidate(val route: ConnectionRoute, val port: Int) {
    var worker: Job? = null
    var finished = false
}

private sealed interface Signal {
    class Start(val candidate: Candidate) : Signal
    class Ready(val candidate: Candidate, val session: KoeWireSession, val path: (() -> EnginePath)?, val peer: java.net.InetAddress?) : Signal
    class Failed(val candidate: Candidate, val error: ConnectionError, val timeout: Boolean = false) : Signal
    data object Expire : Signal
}

/**
 * Only this receiver decides. A worker owns its channel until it hands the
 * greeting to the queue. Cancellation discards queued and late greetings.
 * Worker cleanup may outlive this call (notably a blocking bridge startup).
 */
internal suspend fun EngineDialer.race(
    hosts: List<DirectRoute>,
    trust: ServerTrustPolicy.Pinned,
    tailcat: TailcatRoute?,
    opener: ProtocolOpener,
    contexts: SessionContexts,
    logger: ConnectionLogger,
    round: Long,
    clock: () -> Long,
    engineId: String? = null,
    onDial: (ConnectionRoute) -> Unit = {},
    onEvent: (Frame) -> Unit = {},
): Winner {
    val origin = clock()
    val direct = hosts.map { Candidate(ConnectionRoute.Host(it.host), it.port) }
    val tunnel = tailcat?.let { Candidate(ConnectionRoute.Tailcat, 8765) }
    val candidates = direct + listOfNotNull(tunnel)
    val queue = Channel<Signal>(Channel.UNLIMITED, onUndeliveredElement = {
        if (it is Signal.Ready) it.session.close()
    })
    val scope = CoroutineScope(currentCoroutineContext())
    // A pairing caller can return while a cancelled blocking start unwinds.
    // The receiver cancels every worker in finally, including on parent cancellation.
    val workerJob = Job()
    val workers = CoroutineScope(currentCoroutineContext() + workerJob)
    fun record(c: Candidate, result: String) {
        logger.log("route", "round" to round, "engine_id" to engineId,
            "destination" to c.route.label(c.port), "result" to result)
    }
    fun schedule(at: Long, signal: Signal) = scope.launch {
        delay(at - clock())
        // Let greetings already runnable at the inclusive deadline enter the queue first.
        if (signal == Signal.Expire) yield()
        queue.trySend(signal)
    }
    val timers = direct.mapIndexed { i, c -> schedule(origin + i * 250L, Signal.Start(c)) }.toMutableList()
    if (tunnel != null && direct.isNotEmpty()) timers += schedule(origin + 400, Signal.Start(tunnel))
    var held: Signal.Ready? = null
    var deadline = Long.MAX_VALUE
    var watcher: Job? = null
    var winner: Winner? = null
    var failure: ConnectionError? = null

    fun start(c: Candidate) {
        if (c.worker != null) return
        onDial(c.route)
        record(c, "start")
        c.worker = workers.launch {
            var opened: KoeWireSession? = null
            try {
                val dialed = when (val route = c.route) {
                    is ConnectionRoute.Host -> dial(endpointOf(route.host, c.port), trust)
                    ConnectionRoute.Tailcat -> dialTailcat(checkNotNull(tailcat), c.port, trust)
                }
                if (!isActive) {
                    dialed.channel.close()
                    return@launch
                }
                val mode = if (engineId == null) SessionMode.Pairing else SessionMode.Paired
                val context = try {
                    contexts.of(dialed, mode, SessionContinuity(), engineId, deferAdoption = true, onEvent = onEvent)
                } catch (e: Throwable) {
                    dialed.channel.close()
                    throw e
                }
                val session = withTimeoutOrNull(context.timeouts.handshakeMs) {
                    opener.open(dialed.channel, context).also { opened = it }
                }
                if (session == null) {
                    queue.trySend(Signal.Failed(c, ConnectionError.ConnectionLost("Greeting timeout"), timeout = true))
                } else if (queue.trySend(Signal.Ready(c, session, dialed.path, dialed.peer)).isSuccess) {
                    opened = null
                }
            } catch (e: CancellationException) {
                if (isActive) queue.trySend(Signal.Failed(c, ConnectionError.Unreachable(e)))
                throw e
            } catch (e: Exception) {
                queue.trySend(Signal.Failed(c, e as? ConnectionError ?: ConnectionError.Unreachable(e)))
            } finally {
                opened?.close()
            }
        }
    }

    fun select(ready: Signal.Ready): Winner {
        val c = ready.candidate
        c.finished = true
        record(c, "win")
        return Winner(c.route, c.port, ready.session, ready.path, ready.peer).also { winner = it }
    }

    try {
        while (true) {
            currentCoroutineContext().ensureActive()
            if (direct.all { it.finished }) {
                held?.let { if (it.session.state.value == SessionState.Open) return select(it) }
                if (tunnel != null) start(tunnel)
                if (tunnel == null || tunnel.finished) throw failure ?: ConnectionError.Unreachable()
            }
            val signal = queue.receive()
            val now = clock()
            val live = held?.takeIf { it.session.state.value == SessionState.Open }
            if (live != null && (now > deadline || signal == Signal.Expire)) {
                if (signal is Signal.Ready) signal.session.close()
                return select(live)
            }
            when (signal) {
                is Signal.Start -> start(signal.candidate)
                is Signal.Ready -> {
                    val c = signal.candidate
                    val end = signal.session.state.value as? SessionState.Closed
                    if (end != null) {
                        queue.trySend(Signal.Failed(c, end.error ?: ConnectionError.ConnectionLost("Closed before selection")))
                        continue
                    }
                    if (c !== tunnel || direct.all { it.finished }) return select(signal)
                    held = signal
                    deadline = now + 150
                    timers += schedule(deadline, Signal.Expire)
                    watcher = scope.launch {
                        val end = signal.session.state.filterIsInstance<SessionState.Closed>().first()
                        queue.trySend(Signal.Failed(c, end.error ?: ConnectionError.ConnectionLost("Tunnel closed")))
                    }
                }
                is Signal.Failed -> {
                    val c = signal.candidate
                    c.finished = true
                    val error = signal.error
                    record(c, when {
                        signal.timeout -> "timeout"
                        c === held?.candidate -> "drop"
                        else -> error::class.simpleName ?: "failure"
                    })
                    if (c === held?.candidate) held = null
                    if (error !is ConnectionError.PinRejected && !error.reconnect) throw error
                    if (failure == null || error !is ConnectionError.PinRejected) failure = error
                }
                Signal.Expire -> Unit
            }
        }
    } finally {
        queue.cancel()
        watcher?.cancel()
        timers.forEach { it.cancel() }
        for (c in candidates) {
            if (c.worker != null && !c.finished) record(c, if (c === held?.candidate) "lost" else "cancel")
        }
        workerJob.cancel()
        held?.session?.takeUnless { it === winner?.session }?.close()
        if (tailcat != null && tunnel?.worker != null && winner?.route != ConnectionRoute.Tailcat) {
            scope.launch(NonCancellable) {
                tunnel.worker?.join()
                releaseTailcat(tailcat)
            }
        }
    }
}
