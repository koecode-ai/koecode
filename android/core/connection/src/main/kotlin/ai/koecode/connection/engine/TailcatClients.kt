// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.transport.TailcatClientTunnel
import ai.koecode.connection.transport.TailcatTunnel
import ai.koecode.connection.transport.TailcatTunnelClient
import ai.koecode.connection.transport.TunnelClosedException
import ai.koecode.connection.transport.TunnelPath
import ai.koecode.connection.transport.TunnelStream
import io.tailcat.ClientConfiguration
import io.tailcat.DERPMapProvider
import io.tailcat.TailcatAddress
import io.tailcat.TailcatClient
import java.io.IOException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

/**
 * An attempt leases its own client. Its WebSocket and loopback sockets share it.
 * Retiring a lease closes only that client, even across immediate network restarts.
 * A dead stream forgets the client. A failed start throws [IOException].
 * Only the relay region advertised in the address is used.
 */
class TailcatClients(
    /** How long a tunnel may take to start: independent of transport setup and greeting. */
    private val startTimeoutMs: Long = 12_000,
    private val io: CoroutineDispatcher = Dispatchers.IO,
    /** Starts a client; the tests replace it. */
    private val start: (TailcatAddress, ClientConfiguration) -> TailcatTunnelClient = { address, config ->
        TailcatClientTunnel(TailcatClient.connect(address, config))
    },
) : TailcatTunnels {
    // Route object identity is the lease. A retiring generation cannot close its successor.
    private val clients = HashMap<TailcatRoute, Kept>()

    override suspend fun tunnel(route: TailcatRoute): TailcatTunnel {
        return route.startLock.withLock {
            synchronized(clients) { clients[route] }?.let { return@withLock it }
            val client = withContext(io) {
                val address = try {
                    resolveTailcatAddress(route.tailcat)
                } catch (e: Exception) {
                    throw IOException("Not a Tailcat address", e)
                }
                val config = ClientConfiguration(privateKey = route.nodeKey.privateKey, connectTimeoutMillis = startTimeoutMs)
                val started = try {
                    start(address, config)
                } catch (e: IOException) {
                    throw e
                } catch (e: Exception) {
                    throw IOException("Tailcat start failed: ${e::class.simpleName}", e)
                }
                // Kept before leaving the block: even a late start remains visible to release.
                Kept(route, started).also { synchronized(clients) { clients[route] = it } }
            }
            client
        }
    }

    /**
     * Closes [route]'s tunnel. Under its start lock: a start running now finishes first, so its client is
     * closed too rather than left behind.
     */
    override suspend fun release(route: TailcatRoute) = withContext(NonCancellable) {
        route.startLock.withLock {
            synchronized(clients) { clients.remove(route) }?.let { runCatching { it.close() } }
        }
        Unit
    }

    override fun opened(route: TailcatRoute): TailcatTunnel? = synchronized(clients) { clients[route] }

    /** [kept] is closed for good: forgotten and closed, unless it is no longer [key]'s tunnel. */
    private fun lose(key: TailcatRoute, kept: Kept) {
        val lost = synchronized(clients) { if (clients[key] === kept) clients.remove(key) else null }
        lost?.let { runCatching { it.close() } }
    }

    /** A started tunnel as [clients] keeps it: it tells when its client is closed. */
    private inner class Kept(private val key: TailcatRoute, private val client: TailcatTunnelClient) : TailcatTunnelClient by client {
        override fun openStream(port: Int, timeoutMs: Long): TunnelStream = try {
            client.openStream(port, timeoutMs)
        } catch (e: TunnelClosedException) {
            lose(key, this)
            throw e
        }
    }

    override fun notifyNetworkChanged() = open().forEach { runCatching { it.notifyNetworkChanged() } }

    override fun wake() = open().forEach { runCatching { it.wake() } }

    private fun open(): List<Kept> = synchronized(clients) { clients.values.toList() }

    /** Closes every tunnel. */
    suspend fun closeAll() = withContext(NonCancellable) {
        val closing = synchronized(clients) { clients.values.toList().also { clients.clear() } }
        closing.forEach { runCatching { it.close() } }
    }

    /**
     * How the open tunnel to the engine at [tailcat] reaches it now (direct or relay); null when none is
     * open. Read on demand, for the engine's detail: the path changes as the networks do.
     */
    fun path(tailcat: String): TunnelPath? {
        val client = synchronized(clients) { clients.entries.firstOrNull { it.key.tailcat == tailcat }?.value }
        return client?.path
    }

    /** How many tunnels are open. */
    fun openCount(): Int = synchronized(clients) { clients.size }
}

// Use the same offline relay map as the engine, even on the first mobile connection.
private val builtInRegions by lazy { DERPMapProvider.parse(BUILT_IN_RELAYS).associateBy { it.regionID } }

internal fun resolveTailcatAddress(text: String): TailcatAddress {
    val address = TailcatAddress.parse(text)
    if (address.regions.isNotEmpty()) return address
    val region = builtInRegions[address.regionID] ?: throw IOException("Unknown relay region")
    return TailcatAddress(address.serverPublicKey, address.serverDiscoPublicKey, address.presharedKey, listOf(region))
}
