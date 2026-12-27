// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package android.net

import java.net.InetAddress

// JVM stand-ins for the Android SDK's throwing stubs. Exercise the callback registered by production.
data class Network(val id: Int)

class NetworkCapabilities(val transport: Int = 1) {
    fun hasTransport(type: Int) = type == transport
    fun hasCapability(type: Int) = type == 12
}

class LinkAddress(val address: InetAddress)
class IpPrefix(val address: InetAddress, val prefixLength: Int)
class RouteInfo(private val peer: InetAddress, val isDefaultRoute: Boolean = false, val gateway: InetAddress? = null, val type: Int = 1) {
    val destination = IpPrefix(peer, if (isDefaultRoute) 0 else 32)
    fun getInterface() = "wifi"
    fun hasGateway() = gateway != null
    fun matches(address: InetAddress) = address == peer
}

class LinkProperties(
    val interfaceName: String = "wlan0",
    val linkAddresses: List<LinkAddress> = emptyList(),
    val routes: List<RouteInfo> = emptyList(),
    val dnsServers: List<InetAddress> = emptyList(),
    val domains: String? = null,
    val mtu: Int = 1500,
)

class ConnectivityManager {
    open class NetworkCallback {
        open fun onAvailable(network: Network) {}
        open fun onBlockedStatusChanged(network: Network, blocked: Boolean) {}
        open fun onLost(network: Network) {}
        open fun onUnavailable() {}
        open fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) {}
        open fun onLinkPropertiesChanged(network: Network, properties: LinkProperties) {}
    }

    val activeNetwork = Network(1)
    fun getNetworkCapabilities(network: Network) = NetworkCapabilities()
    fun getLinkProperties(network: Network) = LinkProperties()
    lateinit var watcher: NetworkCallback
    var registrations = 0

    fun registerDefaultNetworkCallback(callback: NetworkCallback) {
        watcher = callback
        registrations++
    }

    fun unregisterNetworkCallback(callback: NetworkCallback) {
        check(callback === watcher)
        registrations--
    }
}
