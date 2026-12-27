// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.CallException
import ai.koecode.connection.ClientDescription
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ConnectionInfo
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.DeviceRpcResponder
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.ProtocolTimeouts
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionState
import ai.koecode.connection.log
import ai.koecode.connection.monotonicMs
import ai.koecode.connection.tunnel.LoopbackTunnelDialer
import ai.koecode.connection.tunnel.TunnelSocketOpener
import ai.koecode.connection.tunnel.TunnelTimeouts
import ai.koecode.connection.tunnel.TunnelWay
import ai.koecode.koewire.Capability
import ai.koecode.koewire.EngineInfo
import ai.koecode.koewire.EngineChanged
import java.io.IOException
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.filterIsInstance
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** The connection state of one paired engine, as the screens show it. */
sealed interface ConnectionState {
    /** Not connecting. [error] says why it stopped when it was not the app's choice (the host unpaired this device). */
    data class Disconnected(val error: ConnectionError? = null) : ConnectionState

    /** Trying [route] (one of the engine's hosts, or its Tailcat tunnel). */
    data class Connecting(val route: ConnectionRoute) : ConnectionState

    /** Open through [route]; [info] is what the handshake told. */
    data class Connected(val route: ConnectionRoute, val info: ConnectionInfo) : ConnectionState

    /** The last attempt failed with [error] (or the connection dropped); the next one in [retryInMs]. */
    data class Unreachable(val error: ConnectionError, val retryInMs: Long, val exhausted: Boolean = true) : ConnectionState

    /** The host cannot be spoken to ([error]: an incompatible protocol, a host older than KoeWire…): no retry until the user asks. */
    data class Incompatible(val error: ConnectionError) : ConnectionState
}

/**
 * The last attempt is over, and failed: every route of the engine, or a refusal. A connection that dropped has not
 * been tried again yet, and one the app stopped was not a failure.
 */
val ConnectionState.attemptFailed: Boolean
    get() = when (this) {
        is ConnectionState.Unreachable -> exhausted
        is ConnectionState.Incompatible -> true
        is ConnectionState.Disconnected -> error != null
        is ConnectionState.Connecting, is ConnectionState.Connected -> false
    }

/** How a connection reaches its engine: one of its hosts, or its Tailcat tunnel. */
sealed interface ConnectionRoute {
    /** [host]: a name or address of the engine (the LAN, Tailscale, a pairing link's host). */
    data class Host(val host: String) : ConnectionRoute {
        override fun toString(): String = host
    }

    /** The engine's Tailcat tunnel. */
    data object Tailcat : ConnectionRoute
}

/** The route this state is connected through or trying; null when neither. */
val ConnectionState.currentRoute: ConnectionRoute?
    get() = when (this) {
        is ConnectionState.Connecting -> route
        is ConnectionState.Connected -> route
        else -> null
    }

/**
 * The connection to one paired engine: several live at once, one per engine, each with its
 * own [state] and its own [SessionContinuity] (last `seq`, `chat.watch`, outbox) kept across its
 * reconnections.
 *
 * The loop job identifies a generation. Every explicit retry and network change
 * invalidates the previous generation before closing it. Foreground wakes only waits.
 */
class EngineConnection(
    val engineId: String,
    private val registry: EngineRegistry,
    private val dialer: EngineDialer,
    private val opener: ProtocolOpener,
    /** What the app tells the host in its `hello`, read at every connection (the device name may change). */
    client: () -> ClientDescription,
    private val network: StateFlow<NetworkKind>,
    parentScope: CoroutineScope,
    timeouts: ProtocolTimeouts = ProtocolTimeouts(),
    /** Milliseconds since 1970 for [PairedEngine.lastConnectedAt]. */
    private val wallClock: () -> Long = System::currentTimeMillis,
    /** Monotonic milliseconds for the stagger and welcome deadline. */
    private val clock: () -> Long = ::monotonicMs,
    /** Where the protocol sessions run their own coroutines. */
    sessionContext: CoroutineContext = Dispatchers.Default,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    /** Who answers this host's calls to the device. */
    deviceRpc: DeviceRpcResponder = DeviceRpcResponder.NONE,
    /** How the loopback tunnels reach the engine ([tunnels]); none: they never open. */
    tunnelSockets: TunnelSocketOpener = TunnelSocketOpener.NONE,
    tunnelTimeouts: TunnelTimeouts = TunnelTimeouts(),
) {
    private val lock = Any()
    private val scope = CoroutineScope(parentScope.coroutineContext + SupervisorJob(parentScope.coroutineContext[Job]))
    private val rounds = java.util.concurrent.atomic.AtomicLong()
    private val contexts = SessionContexts(client, timeouts, logger, sessionContext, deviceRpc)
    @Volatile private var loop: Job? = null
    private var adopting: ProtocolSession? = null
    @Volatile var directPeer: java.net.InetAddress? = null
        private set
    private var terminal = false

    /** While [leave] tells the host: [connect] does nothing. */
    private var leaving = false

    /** What survives this host's reconnections. */
    val continuity: SessionContinuity = SessionContinuity()

    /**
     * The engine's one tunnel dialer: streams to its computer's loopback, by the way of the open session and only
     * while it is open with `localhost_tunnel`; its tunnels close when the session ends.
     */
    val tunnels: LoopbackTunnelDialer = LoopbackTunnelDialer(engineId, tunnelSockets, tunnelTimeouts, logger)

    val presentation = ConnectionPresentation()
    private val _state = MutableStateFlow<ConnectionState>(ConnectionState.Disconnected())
    val state: StateFlow<ConnectionState> = _state.asStateFlow()

    private val _session = MutableStateFlow<ProtocolSession?>(null)

    /** The open protocol session, null while not connected. */
    val session: StateFlow<ProtocolSession?> = _session.asStateFlow()

    private val _opened = MutableSharedFlow<ProtocolSession>(replay = 1, extraBufferCapacity = Int.MAX_VALUE)

    /**
     * Every protocol session this host opened, in order, none skipped however fast they come and go
     * ([session] keeps only the current one); a new collector starts with the last one. The state
     * applies each one's events in turn, so every event received is applied ([SessionContinuity]).
     */
    val opened: SharedFlow<ProtocolSession> = _opened.asSharedFlow()

    internal val isTerminal: Boolean get() = synchronized(lock) { terminal }

    /** Whether it is trying to keep the host connected (connected, connecting or waiting to retry). */
    val isRunning: Boolean get() = synchronized(lock) { !terminal && loop?.isActive == true }

    /**
     * Starts keeping the host connected (the user's «Connect», or the app starting). Already running,
     * it retries now. Also leaves [ConnectionState.Incompatible].
     */
    fun connect() = synchronized(lock) {
        if (!leaving) replaceLoop()
    }

    fun networkChanged() = synchronized(lock) {
        if (!leaving && !terminal && loop?.isActive == true) replaceLoop()
    }

    fun wakeUp() = synchronized(lock) {
        if (!leaving && !terminal && loop?.isActive == true &&
            (_state.value is ConnectionState.Unreachable || _state.value is ConnectionState.Disconnected)
        ) replaceLoop()
    }

    // Count outcomes under the generation lock. Even identical failures can follow one another
    // without a collector ever seeing Connecting, and the visible notice stays failed throughout.
    private val outcomes = MutableStateFlow(0L)

    /** Wake a waiting connection or join the current attempt. Stopped engines stay stopped. */
    suspend fun wakeUpAndWait() {
        val before = synchronized(lock) {
            if (leaving || terminal || loop?.isActive != true || _state.value is ConnectionState.Connected) return
            val count = outcomes.value
            wakeUp()
            count
        }
        outcomes.first { it != before }
    }

    private fun replaceLoop() {
        val old = loop
        val next = scope.launch(start = CoroutineStart.LAZY) { run() }
        terminal = false
        loop = next
        if (old?.isActive == true) logger.log("route_restart", "round" to rounds.get())
        old?.cancel()
        closeCurrent()
        next.start()
    }

    private fun closeCurrent() {
        presentation.history.lost(wallClock)
        directPeer = null
        adopting?.close()
        adopting = null
        _session.value?.let {
            presentation.settings.detach(it)
            _session.value = null
            tunnels.detach(it)
            it.close()
        }
    }

    fun disconnect() = synchronized(lock) {
        val old = loop
        loop = null
        if (old?.isActive == true) logger.log("route_stop", "round" to rounds.get())
        old?.cancel()
        closeCurrent()
        if (_state.value !is ConnectionState.Disconnected) _state.value = ConnectionState.Disconnected()
        outcomes.value++
    }

    /**
     * The user unpairs this host: [tell] it on the open session, if there is one, then [disconnect]. The
     * session stops being this host's first, so the close the host answers with (`revoked`) is not taken
     * for the host forgetting this device, and nothing connects it again meanwhile. A host that cannot be
     * told is left as it is. It ends disconnected however [tell] ends, also cancelled.
     */
    suspend fun leave(tell: suspend (ProtocolSession) -> Unit) {
        val job = synchronized(lock) {
            leaving = true
            loop.also { loop = null }
        }
        try {
            _session.value?.let { session ->
                try {
                    tell(session)
                } catch (e: CallException) {
                    logger.log("host_unpair_unanswered", "engine_id" to engineId, "error" to e::class.simpleName)
                }
            }
        } finally {
            job?.cancel()
            disconnect()
            synchronized(lock) { leaving = false }
        }
    }

    /** Disconnects and connects again (the host's pin, addresses or port changed). */
    fun restart() {
        disconnect()
        connect()
    }

    /** Disconnects for good (the host left the registry). */
    fun close() {
        disconnect()
        scope.cancel()
    }

    // --- The loop ----------------------------------------------------------------------------------

    private suspend fun run() {
        val job = currentCoroutineContext().job
        val backoff = Backoff()
        val generation = CoroutineScope(currentCoroutineContext())
        while (job.isActive) {
            val engine = registry.get(engineId) ?: return publish(job, ConnectionState.Disconnected())
            val route = if (network.value.isOnline) tailcatRoute(engine) else null
            val hosts = engine.routes.snapshot()
            val round = rounds.incrementAndGet()
            if (hosts.isEmpty() && route == null && engine.tailcat == null) {
                logger.log("route_idle", "round" to round)
                publish(job, ConnectionState.Disconnected())
                awaitCancellation()
            }
            var exhausted = true
            lateinit var learning: RouteLearning
            val error = try {
                val winner = dialer.race(
                    hosts, engine.trust, route, opener, contexts, logger, round, clock, engineId,
                    onDial = { publish(job, ConnectionState.Connecting(it)) },
                    onEvent = { frame ->
                        if (job.isActive) {
                            learning.event(frame)
                            (frame.message as? EngineChanged)?.let { generation.launch { storeName(it.engine) } }
                        }
                    },
                )
                val viaTunnel = winner.route == ConnectionRoute.Tailcat
                val way = TunnelWay(winner.route, winner.port, engine.trust, if (viaTunnel) route else null)
                val lifetime = Job(job)
                try {
                    learning = RouteLearning(winner.session, engine, registry, way, tunnels, CoroutineScope(currentCoroutineContext() + lifetime), logger, presentation.settings) {
                        loop === job && lifetime.isActive
                    }
                    if (!adopt(job, winner, backoff, learning)) return
                    winner.session.resumeWinner()
                    exhausted = false
                    serve(winner, job, way, learning) ?: return publish(job, ConnectionState.Disconnected())
                } finally {
                    presentation.settings.detach(winner.session)
                    lifetime.cancel()
                    synchronized(lock) {
                        if (loop === job) directPeer = null
                        if (adopting === winner.session) adopting = null
                    }
                    winner.session.close()
                    if (viaTunnel && route != null) withContext(NonCancellable) { dialer.releaseTailcat(route) }
                }
            } catch (e: ConnectionError) {
                e
            }
            job.ensureActive()
            synchronized(lock) {
                if (loop !== job) return
                terminal = error is ConnectionError.PinRejected || !error.reconnect
            }
            if (error is ConnectionError.PinRejected) {
                logger.log("route_untrusted", "round" to round)
                return publish(job, ConnectionState.Disconnected(error))
            }
            if (stopsOn(error, job)) return
            val wait = backoff.next()
            logger.log("host_retry", "round" to round, "engine_id" to engineId, "error" to error::class.simpleName, "wait_ms" to wait)
            publish(job, ConnectionState.Unreachable(error, wait, exhausted))
            try {
                delay(wait)
            } catch (e: CancellationException) {
                logger.log("route_cancel_wait", "round" to round)
                throw e
            }
        }
    }

    // Keep the monitor out of the coroutine's suspending finally path for Android's DEX verifier.
    private fun adopt(job: Job, winner: Winner, backoff: Backoff, learning: RouteLearning): Boolean = synchronized(lock) {
        if (loop !== job) return@synchronized false
        job.ensureActive()
        directPeer = winner.peer
        adopting = winner.session
        winner.session.adopt(continuity)
        learning.attach()
        backoff.reset()
        true
    }

    /** The way through the engine's tunnel, with its node key (made once, the same for every attempt); null without an address. */
    private suspend fun tailcatRoute(engine: PairedEngine): TailcatRoute? {
        val address = engine.tailcat ?: return null
        val key = try {
            registry.nodeKey(engineId)
        } catch (e: IOException) {
            logger.log("engine_store_failed", "engine_id" to engineId, "error" to e::class.simpleName)
            null
        } ?: return null
        return TailcatRoute(address, key)
    }

    /** The engine's new name and colour (`engine.changed`), kept as on the next `welcome`. */
    private suspend fun storeName(engine: EngineInfo) {
        try {
            registry.rename(engineId, engine.engineName, engine.engineColor)
        } catch (e: IOException) {
            logger.log("engine_store_failed", "engine_id" to engineId, "error" to e::class.simpleName)
        }
    }

    /** Publishes the open session and waits for its end: its error, or null when the app closed it. */
    private suspend fun serve(opened: Winner, job: Job, way: TunnelWay, learning: RouteLearning): ConnectionError? {
        val session = opened.session
        val info = session.host
        try {
            synchronized(lock) {
                if (loop !== job) return null
                job.ensureActive()
                tunnels.attach(session, way, Capability.LocalhostTunnel in info.capabilities)
                adopting = null
                _session.value = session
                _opened.tryEmit(session)
            }
            try {
                registry.markConnected(engineId, wallClock(), info.engine?.engineName, info.engine?.engineColor)
            } catch (e: IOException) {
                logger.log("engine_store_failed", "engine_id" to engineId, "error" to e::class.simpleName)
            }
            logger.log("host_connected", "engine_id" to engineId, "route" to opened.route.label(way.port), "protocol_version" to info.protocolVersion)
            job.ensureActive()
            synchronized(lock) {
                if (loop !== job) return null
                presentation.history.connected(opened)
                publish(job, ConnectionState.Connected(opened.route, info))
            }
            learning.start()
            val error = session.state.filterIsInstance<SessionState.Closed>().first().error
            learning.drain()
            logger.log("host_disconnected", "engine_id" to engineId, "error" to error?.let { it::class.simpleName })
            return error
        } finally {
            synchronized(lock) {
                if (loop === job) presentation.history.lost(wallClock)
            }
            tunnels.detach(session)
            _session.compareAndSet(session, null)
            session.close()
        }
    }

    /** Whether [error] ends the loop; if so, publishes why (and unpairs the host when it forgot us). */
    private suspend fun stopsOn(error: ConnectionError, job: Job?): Boolean = when {
        error.forgetsHost -> {
            publish(job, ConnectionState.Disconnected(error))
            try {
                // Only while this is still the host's loop: an old one must not remove a host just re-paired.
                if (synchronized(lock) { job == null || loop === job }) registry.remove(engineId, error)
            } catch (e: IOException) {
                logger.log("engine_store_failed", "engine_id" to engineId, "error" to e::class.simpleName)
            }
            true
        }
        !error.reconnect -> {
            publish(job, ConnectionState.Incompatible(error))
            true
        }
        else -> false
    }

    /** Sets the state, unless [job] is no longer this host's loop (disconnected meanwhile). */
    private fun publish(job: Job?, state: ConnectionState) {
        synchronized(lock) {
            if (job == null || loop === job) {
                presentation.accept(state, abandoned = state is ConnectionState.Disconnected && state.error == null)
                _state.value = state
                if (state !is ConnectionState.Connecting) outcomes.value++
            }
        }
    }
}
