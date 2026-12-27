// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ClientDescription
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.DeviceRpcResponder
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.ProtocolTimeouts
import ai.koecode.connection.call
import ai.koecode.connection.tunnel.TunnelSocketOpener
import ai.koecode.koewire.DeviceUnpairParams
import ai.koecode.koewire.RpcMethods
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * One [EngineConnection] per paired engine, every one connected at once, following the [registry]: a host added
 * gets its connection (connected when [start] was asked to), a host removed loses it, a new pairing restarts it. Learned addresses apply on the next
 * attempt. A path change restarts every running connection. Foreground wakes waits.
 * The open Tailcat tunnels ([tunnels]) hear of both: `notifyNetworkChanged` on every change of the
 * device's network ([networkChanges]), `wake` on the return ([returnedToForeground]). The user's «Connect»,
 * «Retry» and «Disconnect» go through [connect] and [disconnect].
 */
class EngineConnections(
    private val registry: EngineRegistry,
    private val network: StateFlow<NetworkKind>,
    private val scope: CoroutineScope,
    /** The engines' Tailcat tunnels, if any. */
    private val tunnels: TailcatTunnels? = null,
    /**
     * Emits on every change of the device's default network (another network of the same kind too);
     * its first value is the current one. By default, the changes of [network]'s kind.
     */
    private val networkChanges: Flow<Any> = network,
    private val factory: (PairedEngine) -> EngineConnection,
) {
    private val lock = Any()
    private val _connections = MutableStateFlow<Map<String, EngineConnection>>(emptyMap())
    private data class Pairing(val pin: String, val device: String?, val added: Long)
    private fun PairedEngine.pairing() = Pairing(spkiPin, deviceId, addedAt)
    private val hidden = mutableMapOf<String, Pair<Pairing, ConnectionPresentation>>()
    private var known: Map<String, PairedEngine> = emptyMap()
    private var jobs: List<Job> = emptyList()
    private var suspended = false
    private val deferred = mutableSetOf<String>()
    private val stopped = mutableSetOf<String>()
    @Volatile private var autoConnect = true

    /** The connections by host id, in the registry's order. */
    val connections: StateFlow<Map<String, EngineConnection>> = _connections.asStateFlow()

    operator fun get(engineId: String): EngineConnection? = _connections.value[engineId]

    /** Whether host [engineId] has a connection here, and why not: the current answer first, then each change. */
    fun reach(engineId: String): Flow<EngineReach> = combine(registry.engines, connections) { paired, open ->
        when {
            paired.none { it.id == engineId } -> EngineReach.Unpaired
            engineId in open -> EngineReach.Shown
            else -> EngineReach.Hidden
        }
    }.distinctUntilChanged()

    /**
     * Follows the registry's [EngineRegistry.shown] from now on; with [connect], every host shown (those paired or
     * shown later too) is connected, and a host that stops being shown is closed. Idempotent.
     */
    fun start(connect: Boolean = true) {
        synchronized(lock) {
            autoConnect = connect
            if (jobs.isNotEmpty()) return
            sync(registry.shown.value)
            jobs = listOf(
                scope.launch { registry.shown.collect { sync(it) } },
                scope.launch(start = CoroutineStart.UNDISPATCHED) {
                    networkChanges.drop(1).collect { change ->
                        val affected = (change as? NetworkChange)?.engines
                        if (affected == null) tunnels?.notifyNetworkChanged()
                        val active = _connections.value
                        registry.shown.value.forEach {
                            if (affected == null || it.id in affected) active[it.id]?.networkChanged()
                        }
                    }
                },
            )
        }
    }

    /** Back to the foreground: every connection waiting to retry tries now. */
    fun wakeUpAll() = _connections.value.values.forEach { it.wakeUp() }

    /** The app is visible again: the open tunnels check their path, and [wakeUpAll]. */
    fun returnedToForeground() {
        tunnels?.wake()
        wakeUpAll()
    }

    /**
     * The user's «Connect» or «Retry» on host [engineId]: it alone tries now, also when its connection had stopped
     * (disconnected by hand, incompatible); the other engines stay as they are.
     */
    fun connect(engineId: String): Unit = synchronized(lock) {
        stopped.remove(engineId)
        _connections.value[engineId]?.connect()
    }

    /** The user's «Disconnect» on host [engineId]: it stays off until [connect]. */
    fun disconnect(engineId: String): Unit = synchronized(lock) {
        stopped.add(engineId)
        deferred.remove(engineId)
        _connections.value[engineId]?.let {
            it.disconnect()
            it.presentation.stopped()
        }
    }

    /**
     * Hosts that get their connection from now on wait for [resumeAfterBackground], also those of [start]: the app is
     * not in use (after the background grace, or in a process a push started).
     */
    fun deferNewConnections() = synchronized(lock) { suspended = true }

    /** The hosts waiting for [resumeAfterBackground]. */
    fun deferred(): Set<String> = synchronized(lock) { deferred.toSet() }

    fun resumeAfterBackground(ids: Set<String>) = synchronized(lock) {
        suspended = false
        for (id in (ids + deferred) - stopped) {
            _connections.value[id]?.let { if (!it.isRunning) it.connect() }
        }
        deferred.clear()
    }

    /** Unpairs host [engineId] only, on this device; the others stay as they are. */
    suspend fun unpair(engineId: String): Boolean {
        _connections.value[engineId]?.disconnect()
        return registry.remove(engineId)
    }

    /**
     * The user unpairs host [engineId]: told first when connected (`device.unpair`, as the iPhone does),
     * so it does not keep this device paired; waiting at most [UNPAIR_NOTICE_MS]. Then [unpair], told or
     * not. It completes even when its caller is cancelled meanwhile (the user left the screen): the user
     * asked for it.
     */
    suspend fun unpairTellingHost(engineId: String): Boolean = withContext(NonCancellable) {
        _connections.value[engineId]?.leave { it.call(RpcMethods.DeviceUnpair, DeviceUnpairParams(), UNPAIR_NOTICE_MS) }
        unpair(engineId)
    }

    /** Stops following the registry and closes every connection. */
    fun stop() {
        synchronized(lock) {
            jobs.forEach { it.cancel() }
            jobs = emptyList()
            _connections.value.values.forEach { it.close() }
            _connections.value = emptyMap()
            known = emptyMap()
            hidden.clear()
            stopped.clear()
            deferred.clear()
            suspended = false
        }
    }

    private fun sync(engines: List<PairedEngine>) {
        synchronized(lock) {
            val paired = registry.engines.value.mapTo(mutableSetOf()) { it.id }
            hidden.keys.retainAll(paired)
            stopped.retainAll(paired)
            deferred.retainAll(paired)
            val current = _connections.value
            val next = LinkedHashMap<String, EngineConnection>()
            for (engine in engines) {
                val previous = hidden.remove(engine.id)
                val replaced = (previous?.first ?: known[engine.id]?.pairing())?.let { it != engine.pairing() } == true
                if (replaced) {
                    current[engine.id]?.close()
                    stopped.remove(engine.id)
                }
                val existing = current[engine.id].takeUnless { replaced }
                if (existing == null) {
                    val created = factory(engine)
                    if (previous != null && !replaced) created.presentation.restore(previous.second)
                    next[engine.id] = created
                    if (autoConnect && engine.id !in stopped) {
                        if (suspended) deferred.add(engine.id) else created.connect()
                    }
                } else {
                    next[engine.id] = existing
                    val before = known[engine.id]
                    if (before != null && before.dialsDifferently(engine)) {
                        if (existing.isRunning) existing.restart()
                    } else if (before != null && before.routes.snapshot().isEmpty() && before.tailcat == null &&
                        (engine.routes.snapshot().isNotEmpty() || engine.tailcat != null)
                    ) existing.wakeUp()
                }
            }
            current.filterKeys { it !in next }.forEach { (id, connection) ->
                // Hiding a terminal engine must not turn a later Pro change into a manual retry.
                if (id in paired && connection.isTerminal) stopped.add(id)
                connection.close()
                if (id in paired) hidden[id] = known.getValue(id).pairing() to connection.presentation
            }
            known = engines.associateBy { it.id }
            _connections.value = next
        }
    }

    companion object {
        /** How long the user's unpair waits for the host to take it. */
        const val UNPAIR_NOTICE_MS = 3_000L

        /** The usual wiring: every host's connection with the same dialer, opener and client description. */
        fun create(
            registry: EngineRegistry,
            dialer: EngineDialer,
            opener: ProtocolOpener,
            client: () -> ClientDescription,
            network: StateFlow<NetworkKind>,
            scope: CoroutineScope,
            timeouts: ProtocolTimeouts = ProtocolTimeouts(),
            logger: ConnectionLogger = ConnectionLogger.NONE,
            /** Who answers every host's calls to the device. */
            deviceRpc: DeviceRpcResponder = DeviceRpcResponder.NONE,
            /** The engines' Tailcat tunnels (the same [dialer] dials through), told of network changes and returns. */
            tunnels: TailcatTunnels? = null,
            /** Every change of the device's default network ([EngineConnections.networkChanges]). */
            networkChanges: Flow<Any> = network,
            /** How every engine's loopback tunnels reach it (the app's: the same [dialer]); none: no tunnels. */
            tunnelSockets: TunnelSocketOpener = TunnelSocketOpener.NONE,
        ): EngineConnections = EngineConnections(registry, network, scope, tunnels, networkChanges) { engine ->
            EngineConnection(
                engineId = engine.id,
                registry = registry,
                dialer = dialer,
                opener = opener,
                client = client,
                network = network,
                parentScope = scope,
                timeouts = timeouts,
                logger = logger,
                deviceRpc = deviceRpc,
                tunnelSockets = tunnelSockets,
            )
        }
    }
}

/** What this device can do with a host ([EngineConnections.reach]). */
enum class EngineReach {
    /** Not paired with this device. */
    Unpaired,

    /** Paired, with no connection: hidden without Pro, or until the account says there is. */
    Hidden,

    /** It has its connection, open or not. */
    Shown,
}

/** A split route can change for a subset of engines while the default path stays up. */
class NetworkChange(val revision: Long, val engines: Set<String>? = null)
