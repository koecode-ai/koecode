// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.engine.EnginePath
import ai.koecode.connection.engine.NetworkKind
import ai.koecode.connection.engine.NetworkChange
import ai.koecode.connection.log
import android.content.Context
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.RouteInfo
import android.os.Build
import java.net.InetAddress
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow

/** Tracks the default path independently of the transport kind used for online status. */
class NetworkMonitor internal constructor(
    private val connectivity: ConnectivityManager,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    private val routeType: (RouteInfo) -> Int? = {
        if (Build.VERSION.SDK_INT >= 33) it.type else null
    },
) {
    constructor(context: Context, logger: ConnectionLogger = ConnectionLogger.NONE) :
        this(context.getSystemService(ConnectivityManager::class.java), logger)

    private val _kind = MutableStateFlow(NetworkKind.None)
    val kind = _kind.asStateFlow()

    // Keep the baseline for new subscribers and queue each transition for active ones.
    private val events = MutableSharedFlow<NetworkChange>(replay = 1, extraBufferCapacity = Int.MAX_VALUE - 1)
    val changes = events.asSharedFlow()
    private var revision = 0L
    private var callback: ConnectivityManager.NetworkCallback? = null
    private var current: Network? = null
    @Volatile internal var destinations: () -> Map<String, List<InetAddress>> = { emptyMap() }
    private var link: LinkProperties? = null
    private var capabilities: NetworkCapabilities? = null

    /** Only label the default interface when the winning socket actually used its source address. */
    @Synchronized internal fun directPath(local: java.net.InetAddress, remote: java.net.InetAddress): EnginePath.Direct {
        val network = capabilities ?: return EnginePath.UnknownDirect
        val active = link ?: return EnginePath.UnknownDirect
        if (active.linkAddresses.none { it.address == local }) return EnginePath.UnknownDirect
        if (network.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) {
            return active.interfaceName?.takeIf { it.isNotBlank() }?.let { EnginePath.Vpn(it) } ?: EnginePath.UnknownDirect
        }
        val lan = network.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || network.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)
        return if (lan && active.routes.any { !it.isDefaultRoute && !it.hasGateway() && it.matches(remote) }) {
            EnginePath.Lan
        } else EnginePath.UnknownDirect
    }

    private var awaitingKind = false
    private var blocked: Boolean? = null

    // NetworkCallback reports metadata changes too. Compare only usable paths,
    // including VPN exclusions that leave the gateway and interface unchanged.
    // https://developer.android.com/reference/android/net/RouteInfo#getType()
    private fun LinkProperties.path() = Triple(
        interfaceName,
        linkAddresses.mapTo(mutableSetOf()) { it.address.address.take(8) },
        routes.filter { it.isDefaultRoute }.map { it.destination.address.address.size to it.gateway }.toSet(),
    )

    private fun LinkProperties.routeTo(peer: InetAddress) =
        routes.filter { it.matches(peer) }.maxByOrNull { it.destination.prefixLength }?.let {
            Triple(it.getInterface(), it.gateway, routeType(it))
        }

    @Synchronized fun start() {
        if (callback != null) return
        val watcher = object : ConnectivityManager.NetworkCallback() {
            private inline fun update(block: () -> Unit) = synchronized(this@NetworkMonitor) {
                if (callback === this) block()
            }

            // Android delivers capabilities and link properties after availability.
            // Their first reports describe this same move, even across transports.
            override fun onAvailable(network: Network) = update {
                if (network != current) {
                    this@NetworkMonitor.capabilities = null
                    blocked = null
                    current = network
                    link = null
                    awaitingKind = true
                    if (!_kind.value.isOnline) _kind.value = NetworkKind.Other
                    changed()
                }
            }

            override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) = update {
                if (network != current) return@update
                this@NetworkMonitor.capabilities = capabilities
                val before = _kind.value
                val after = if (blocked == true) NetworkKind.None else kindOf(capabilities)
                _kind.value = after
                if (before != after && (!awaitingKind || before.isOnline != after.isOnline)) changed()
                awaitingKind = false
            }

            override fun onLinkPropertiesChanged(network: Network, properties: LinkProperties) = update {
                if (network != current) return@update
                val before = link
                link = properties
                if (before == null || blocked == true) return@update
                if (before.path() != properties.path()) return@update changed()
                // Evaluate the same peers on both reports so editing a pairing cannot trigger a restart.
                val affected = destinations().filterValues { peers ->
                    peers.any { before.routeTo(it) != properties.routeTo(it) }
                }.keys
                if (affected.isNotEmpty()) changed(affected)
            }

            // Access can be blocked for this app without losing the default Network.
            override fun onBlockedStatusChanged(network: Network, blocked: Boolean) = update {
                if (network != current) return@update
                val previous = this@NetworkMonitor.blocked
                this@NetworkMonitor.blocked = blocked
                val before = _kind.value
                _kind.value = if (blocked) NetworkKind.None else capabilities?.let(::kindOf) ?: NetworkKind.Other
                if (previous != null && before.isOnline != _kind.value.isOnline) changed()
            }

            override fun onLost(network: Network) = update {
                if (current == network) lost()
            }

            override fun onUnavailable() = update { lost() }
        }
        // Take the baseline under the same lock as delivery. No synchronous system reads in callbacks.
        connectivity.registerDefaultNetworkCallback(watcher)
        callback = watcher
        blocked = null
        current = connectivity.activeNetwork
        link = current?.let(connectivity::getLinkProperties)
        capabilities = current?.let(connectivity::getNetworkCapabilities)
        _kind.value = capabilities?.let(::kindOf) ?: NetworkKind.None
        awaitingKind = false
        if (events.replayCache.isEmpty()) events.tryEmit(NetworkChange(revision))
    }

    @Synchronized fun stop() {
        val watcher = callback ?: return
        callback = null
        connectivity.unregisterNetworkCallback(watcher)
    }

    private fun lost() {
        if (current == null) return
        current = null
        link = null
        _kind.value = NetworkKind.None
        changed()
    }

    private fun changed(engines: Set<String>? = null) {
        logger.log("network_changed", "kind" to _kind.value.name)
        events.tryEmit(NetworkChange(++revision, engines))
    }

    private fun kindOf(capabilities: NetworkCapabilities): NetworkKind = NetworkKinds.classify(
        wifi = capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI),
        cellular = capabilities.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR),
        internet = capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET),
    )
}

/** How a network's transports map to a [NetworkKind] (plain booleans, so the JVM tests can check it). */
object NetworkKinds {
    /**
     * Wi-Fi wins over cellular. A VPN (Tailscale) carries the
     * transports of the network under it, so it falls into that one; a VPN alone, Ethernet and the like
     * count as [NetworkKind.Other]. Without the INTERNET capability there is no network.
     */
    fun classify(wifi: Boolean, cellular: Boolean, internet: Boolean): NetworkKind = when {
        !internet -> NetworkKind.None
        wifi -> NetworkKind.Wifi
        cellular -> NetworkKind.Cellular
        else -> NetworkKind.Other
    }
}
