// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.identity.ClientIdentityStore
import ai.koecode.connection.log
import ai.koecode.connection.tls.toHex
import ai.koecode.koewire.DirectAddress
import ai.koecode.koewire.EngineColor
import java.security.MessageDigest
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.withContext

/** An engine that left the registry, and why ([reason] null: the user unpaired it). */
data class EngineRemoved(val engine: PairedEngine, val reason: ConnectionError?)

/**
 * The paired engines (`MacRegistry` on iOS), kept in [store].
 *
 * - Pairing a host again updates it, never duplicates it: the same `id`, or the same pinned SPKI
 *   (the same server under another id), is the same host.
 * - Unpairing is per host and never global: a rejected pin, an unauthenticated
 *   answer or the host revoking this device remove that host only.
 * - The client identity is one for every host and is never regenerated while any host is paired
 *   (an engine knows a device by its exact certificate): it is deleted only when the last host
 *   leaves, with no pending pairing ([beginPairing]) or registry recovery copy.
 *
 * Thread safe; every change is saved before [engines] shows it, on [io]: the changes suspend, and the file
 * is never written (nor the identity deleted from the Keystore) on the caller's thread. The file is read
 * once, when the registry is made: [engines] starts with what is paired, which the connections, the
 * notifications and the screens take as the truth (an empty first value would drop them all).
 *
 * [shown] is what the app uses: every engine while several are allowed (the
 * account has Pro, [allowSeveral]), otherwise the first one paired. The others stay paired, with their keys, and
 * come back as they were when several are allowed again: they are hidden, never removed.
 */
class EngineRegistry(
    private val store: PairedEngineStore,
    private val identity: ClientIdentityStore,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    private val io: CoroutineDispatcher = Dispatchers.IO,
) {
    private val lock = Any()
    private val pairings = AtomicInteger()
    private val claimedTokens = mutableSetOf<String>()

    /** Another pairing flow can reopen a link after a lost reply. Keep only its digest in memory. */
    internal fun reserveClaim(token: String): Boolean {
        val digest = MessageDigest.getInstance("SHA-256").digest(token.toByteArray()).toHex()
        return synchronized(claimedTokens) { claimedTokens.add(digest) }
    }

    private val _engines = MutableStateFlow(store.load())
    private val _removed = MutableSharedFlow<EngineRemoved>(extraBufferCapacity = 16, onBufferOverflow = BufferOverflow.DROP_OLDEST)

    /** Every paired engine, in the order they were added. */
    val engines: StateFlow<List<PairedEngine>> = _engines.asStateFlow()

    private var several = false
    private val _shown = MutableStateFlow(shownOf(_engines.value, several))

    /**
     * The engines the app connects to and shows: all of [engines] while several are allowed, otherwise the first
     * paired. Everything that opens a connection, lists the engines or follows their state reads this.
     */
    val shown: StateFlow<List<PairedEngine>> = _shown.asStateFlow()

    private val _hidden = MutableStateFlow(hiddenOf(_engines.value, _shown.value))

    /** The paired engines [shown] leaves out, in the order they were added: still paired, never connected. */
    val hidden: StateFlow<List<PairedEngine>> = _hidden.asStateFlow()

    /** Whether more than one engine is shown: the account's Pro, which the app sets as it changes. */
    fun allowSeveral(allowed: Boolean) = synchronized(lock) {
        several = allowed
        show(_engines.value)
    }

    /**
     * Whether pairing the engine whose SPKI hash is [spkiSha256] would show it: always with several allowed, while
     * none is paired, or when it is the engine shown now (pairing it again).
     */
    fun admits(spkiSha256: ByteArray): Boolean = synchronized(lock) {
        several || _engines.value.isEmpty() || _shown.value.any { it.spkiSha256.contentEquals(spkiSha256) }
    }

    /** Hosts as they leave, for the screens to tell the user why. */
    val removed: SharedFlow<EngineRemoved> = _removed.asSharedFlow()

    fun get(id: String): PairedEngine? = _engines.value.firstOrNull { it.id == id }

    /**
     * Adds [engine], or updates the host it already is (same id or same pinned SPKI): the update keeps
     * the first [PairedEngine.addedAt], and the remote host typed by hand and the engine's colour when [engine]
     * brings none. Returns what was stored.
     */
    suspend fun upsert(engine: PairedEngine): PairedEngine = changing {
        val current = _engines.value
        val existing = current.firstOrNull { it.id == engine.id } ?: current.firstOrNull { it.spkiPin.equals(engine.spkiPin, ignoreCase = true) }
        val stored = if (existing == null) {
            engine.copy(color = engine.color.known())
        } else {
            engine.copy(
                addedAt = existing.addedAt,
                color = engine.color.known() ?: existing.color,
                routes = engine.routes.copy(additional = engine.routes.additional ?: existing.routes.additional),
                // Pairing again never makes another node key; a link's address replaces the stored one.
                remote = merge(existing.remote, engine.remote),
            )
        }
        val next = if (existing == null) current + stored else current.map { if (it === existing) stored else it }
        commit(next)
        logger.log(if (existing == null) "host_added" else "host_updated", "engine_id" to stored.id)
        stored
    }

    /** Changes host [id] with [transform]; null when it is not paired. The id cannot change. */
    suspend fun update(id: String, transform: (PairedEngine) -> PairedEngine): PairedEngine? = changing {
        val current = _engines.value
        val existing = current.firstOrNull { it.id == id } ?: return@changing null
        val changed = transform(existing).copy(id = existing.id)
        if (changed != existing) commit(current.map { if (it.id == id) changed else it })
        changed
    }

    /**
     * A connection to host [id] opened: when and, as the engine says them in `welcome`, its name (null or blank:
     * kept) and its colour ([color] replaces the stored one: null, or a value this app does not know, is none).
     */
    suspend fun markConnected(id: String, at: Long, name: String? = null, color: EngineColor? = null): PairedEngine? =
        update(id) { it.copy(lastConnectedAt = at, name = name?.takeIf { n -> n.isNotBlank() } ?: it.name, color = color.known()) }

    /**
     * Host [id]'s new [name] and [color] (`engine.changed`, which carries both): a blank name is ignored; the colour
     * replaces the stored one, and null or a value this app does not know is none.
     */
    suspend fun rename(id: String, name: String, color: EngineColor?): PairedEngine? =
        update(id) { it.copy(name = name.takeIf { n -> n.isNotBlank() } ?: it.name, color = color.known()) }

    /** Sets (or clears, with null or blank) host [id]'s remote host, typed by hand. */
    suspend fun setRemoteHost(id: String, host: String?, port: Int? = null): PairedEngine? =
        update(id) { engine ->
            val route = host?.trim()?.takeIf { it.isNotEmpty() }?.let {
                if (port == null) requireNotNull(DirectRoutes.additional(it, engine.port)) else DirectRoute(it, port)
            }
            engine.copy(routes = engine.routes.copy(additional = route, candidate = null))
        }

    /** Apply only complete lists from an authenticated session still bound to this pairing. */
    suspend fun replaceAddresses(
        id: String,
        pin: String,
        addresses: List<DirectAddress>?,
        current: (PairedEngine) -> Boolean = { true },
    ): PairedEngine? = update(id) { engine ->
        if (addresses == null || !current(engine) || !engine.spkiPin.equals(pin, ignoreCase = true)) engine
        else engine.copy(routes = engine.routes.replace(addresses))
    }

    /**
     * Stores [address] as host [id]'s Tailcat address (null: the engine has no remote access, and the
     * stored one is cleared; the node key is kept for a later registration). Null when not paired.
     */
    suspend fun setTailcat(
        id: String,
        address: String?,
        current: (PairedEngine) -> Boolean = { true },
    ): PairedEngine? = update(id) { engine ->
        if (!current(engine)) return@update engine
        val route = engine.remote?.withTailcat(address) ?: address?.let { RemoteRoute(it, null) }
        val changed = engine.copy(remote = route)
        if (changed.remote?.tailcat != engine.remote?.tailcat) logger.log("remote_route_changed", "engine_id" to id, "available" to (address != null))
        changed
    }

    /**
     * Host [id]'s node key, made and stored the first time it is needed (pairing or registering by
     * Tailcat) and the same afterwards: never one per attempt. Null when not paired.
     */
    suspend fun nodeKey(id: String, current: (PairedEngine) -> Boolean = { true }): NodeKey? {
        get(id)?.takeIf(current)?.remote?.nodeKey?.let { return it }
        return update(id) { engine ->
            if (!current(engine) || engine.remote?.nodeKey != null) engine
            else engine.copy(remote = RemoteRoute(engine.tailcat, NodeKey.generate()))
        }?.takeIf(current)?.remote?.nodeKey
    }

    /**
     * Unpairs host [id] only ([reason] null: the user asked). The identity goes with the last host.
     * Returns false when it was not paired.
     */
    suspend fun remove(id: String, reason: ConnectionError? = null): Boolean {
        val (removed, deleteIdentity) = changing {
            val current = _engines.value
            val removed = current.firstOrNull { it.id == id } ?: return@changing null
            val next = current - removed
            commit(next)
            val deleteIdentity = next.isEmpty() && !store.hasRecovery && pairings.get() == 0
            if (deleteIdentity) identity.delete()
            removed to deleteIdentity
        } ?: return false
        logger.log(
            "host_removed",
            "engine_id" to id,
            "reason" to (reason?.let { it::class.simpleName } ?: "user"),
            "identity_deleted" to deleteIdentity,
        )
        // Its Tailcat address and node key went with the entry; they do not travel further when it can do without them.
        _removed.tryEmit(EngineRemoved(removed.withoutRemote(), reason))
        return true
    }

    /** What a pairing again keeps: the stored node key, and the newest address. */
    private fun merge(existing: RemoteRoute?, incoming: RemoteRoute?): RemoteRoute? {
        if (existing == null) return incoming
        if (incoming == null) return existing
        return RemoteRoute(incoming.tailcat ?: existing.tailcat, existing.nodeKey ?: incoming.nodeKey)
    }

    /**
     * Marks a pairing under way until the returned handle is closed: meanwhile the identity is kept
     * even if the last host leaves, because the host being paired is learning it. Under the same lock
     * as [remove]: a pairing that starts while the last host is removed either keeps the identity or
     * starts after it was deleted (and creates a new one), never uses one about to be deleted.
     */
    fun beginPairing(): AutoCloseable {
        synchronized(lock) { pairings.incrementAndGet() }
        val closed = AtomicBoolean(false)
        return AutoCloseable {
            if (closed.compareAndSet(false, true)) pairings.decrementAndGet()
        }
    }

    /** Runs a change on [io], under the same lock as [beginPairing]. */
    private suspend fun <T> changing(change: () -> T): T = withContext(io) { synchronized(lock) { change() } }

    private fun commit(next: List<PairedEngine>) {
        store.save(next)
        _engines.value = next
        show(next)
    }

    private fun show(engines: List<PairedEngine>) {
        val shown = shownOf(engines, several)
        _shown.value = shown
        _hidden.value = hiddenOf(engines, shown)
    }

    companion object {
        /** All the engines, or the first paired: the earliest [PairedEngine.addedAt], the first stored on a tie. */
        fun shownOf(engines: List<PairedEngine>, several: Boolean): List<PairedEngine> =
            if (several) engines else listOfNotNull(engines.minByOrNull { it.addedAt })

        /** The engines of [engines] that [shown] leaves out, in their order. */
        fun hiddenOf(engines: List<PairedEngine>, shown: List<PairedEngine>): List<PairedEngine> {
            val ids = shown.mapTo(HashSet()) { it.id }
            return engines.filter { it.id !in ids }
        }
    }
}
