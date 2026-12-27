// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.os.Build
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

/** A host found on the LAN, resolved to an address and port for the PIN pairing. */
data class DiscoveredHost(
    /** The Bonjour service name (the Mac's or the engine's name). */
    val name: String,
    val host: String,
    val port: Int,
)

/** Hosts found on the LAN for the PIN pairing, while [start]ed (the pairing screen runs it while shown). */
interface EngineDiscovery {
    val hosts: StateFlow<List<DiscoveredHost>>
    val running: StateFlow<Boolean>
    fun start()
    fun stop()
}

/**
 * Finds the hosts announcing `_koecode._tcp` on the LAN with [NsdManager] (PIN pairing),
 * resolving them one at a time ([SerialResolver]). The engine announces only during an open pairing
 * window with a direct listener; manual entry of host and port is the way when nothing shows up (emulator NAT,
 * networks without multicast).
 *
 * The pairing screen starts it when shown and stops it when it leaves. Callbacks come on NsdManager's
 * thread; [hosts] is safe to collect from anywhere.
 */
class NsdDiscovery(
    context: Context,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
) : EngineDiscovery {
    private val nsd = context.getSystemService(NsdManager::class.java)
    private val _hosts = MutableStateFlow<List<DiscoveredHost>>(emptyList())
    private var listener: NsdManager.DiscoveryListener? = null
    // A late resolution must not put a withdrawn or replaced service back on the PIN screen.
    private class Announcement(val info: NsdServiceInfo)
    private val announced = mutableMapOf<String, Announcement>()
    private val resolver = SerialResolver<Announcement>(::resolve)

    /** The hosts resolved since [start], in the order they were found. */
    override val hosts: StateFlow<List<DiscoveredHost>> = _hosts.asStateFlow()

    private val _running = MutableStateFlow(false)

    /** Whether discovery is running (false again if the system refused to start it). */
    override val running: StateFlow<Boolean> = _running.asStateFlow()

    @Synchronized override fun start() {
        if (listener != null) return
        _hosts.value = emptyList()
        val discovery = object : NsdManager.DiscoveryListener {
            override fun onDiscoveryStarted(serviceType: String) {
                logger.log("nsd_started", "type" to serviceType)
            }

            override fun onDiscoveryStopped(serviceType: String) {
                logger.log("nsd_stopped", "type" to serviceType)
            }

            override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) {
                logger.log("nsd_start_failed", "type" to serviceType, "error" to errorCode)
                synchronized(this@NsdDiscovery) {
                    if (listener !== this) return
                    listener = null
                    clearServices()
                }
                _running.value = false
            }

            override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) {
                logger.log("nsd_stop_failed", "type" to serviceType, "error" to errorCode)
            }

            override fun onServiceFound(info: NsdServiceInfo) {
                logger.log("nsd_found", "name" to info.serviceName)
                synchronized(this@NsdDiscovery) {
                    if (listener !== this) return
                    val entry = Announcement(info)
                    announced[info.serviceName] = entry
                    resolver.submit(entry)
                }
            }

            override fun onServiceLost(info: NsdServiceInfo) {
                logger.log("nsd_lost", "name" to info.serviceName)
                synchronized(this@NsdDiscovery) {
                    if (listener !== this) return
                    announced.remove(info.serviceName)
                    resolver.remove { it.info.serviceName == info.serviceName }
                    _hosts.update { hosts -> hosts.filterNot { it.name == info.serviceName } }
                }
            }
        }
        listener = discovery
        _running.value = true
        logger.log("nsd_discover", "type" to SERVICE_TYPE)
        nsd.discoverServices(SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, discovery)
    }

    @Synchronized override fun stop() {
        val current = listener ?: return
        listener = null
        _running.value = false
        clearServices()
        runCatching { nsd.stopServiceDiscovery(current) }
            .onFailure { logger.log("nsd_stop_error", "error" to it.toString()) }
    }

    private fun clearServices() {
        resolver.clear()
        announced.clear()
        _hosts.value = emptyList()
    }

    private fun resolve(entry: Announcement, done: () -> Unit) {
        @Suppress("DEPRECATION") // registerServiceInfoCallback is API 34+; resolveService still works there.
        nsd.resolveService(entry.info, object : NsdManager.ResolveListener {
            override fun onResolveFailed(info: NsdServiceInfo, errorCode: Int) {
                logger.log("nsd_resolve_failed", "name" to info.serviceName, "error" to errorCode)
                done()
            }

            override fun onServiceResolved(info: NsdServiceInfo) {
                val host = hostOf(info)
                logger.log("nsd_resolved", "name" to info.serviceName, "host" to host, "port" to info.port)
                synchronized(this@NsdDiscovery) {
                    if (host != null && info.port in 1..65535 && announced[info.serviceName] === entry) {
                        val found = DiscoveredHost(info.serviceName, host, info.port)
                        _hosts.update { hosts -> hosts.filterNot { it.name == found.name } + found }
                    }
                }
                done()
            }
        })
    }

    private fun hostOf(info: NsdServiceInfo): String? {
        val address = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            // IPv4 first: the Mac app listens on both, and IPv4 avoids link-local scope ids.
            info.hostAddresses.firstOrNull { it.address.size == 4 } ?: info.hostAddresses.firstOrNull()
        } else {
            @Suppress("DEPRECATION") info.host
        }
        return address?.hostAddress
    }

    companion object {
        const val SERVICE_TYPE: String = "_koecode._tcp"
    }
}
