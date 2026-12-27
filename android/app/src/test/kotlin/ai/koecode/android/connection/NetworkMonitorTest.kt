// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.engine.*
import ai.koecode.connection.testing.*
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.transport.Endpoint
import ai.koecode.koewire.*
import java.io.IOException
import kotlin.coroutines.Continuation
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlin.coroutines.suspendCoroutine
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.*
import android.net.*
import org.junit.Assert.*
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class NetworkMonitorTest {
    @Test fun onlyChangesOfTheCurrentDefaultCount() {
        val manager = ConnectivityManager()
        val monitor = NetworkMonitor(manager)
        monitor.start()
        monitor.start()
        assertEquals(1, manager.registrations)
        val old = manager.activeNetwork
        val current = Network(2)
        with(manager.watcher) {
            onAvailable(old)
            onCapabilitiesChanged(old, NetworkCapabilities())
            onLinkPropertiesChanged(old, LinkProperties())
            assertEquals(0L, monitor.changes.replayCache.single().revision)
            onLinkPropertiesChanged(old, LinkProperties("vpn"))
            assertEquals(1L, monitor.changes.replayCache.single().revision)
            onAvailable(current)
            assertEquals(2L, monitor.changes.replayCache.single().revision)
            onCapabilitiesChanged(current, NetworkCapabilities(0))
            onLinkPropertiesChanged(current, LinkProperties())
            onLost(old)
            onCapabilitiesChanged(old, NetworkCapabilities())
            onLinkPropertiesChanged(old, LinkProperties("other"))
            assertEquals(NetworkKind.Cellular, monitor.kind.value)
            assertEquals(2L, monitor.changes.replayCache.single().revision)
            onLost(current)
            onUnavailable()
            assertEquals(NetworkKind.None, monitor.kind.value)
            assertEquals(3L, monitor.changes.replayCache.single().revision)
            monitor.stop()
            monitor.stop()
            assertEquals(0, manager.registrations)
            monitor.start()
            val before = monitor.changes.replayCache.single().revision
            onAvailable(Network(3))
            onLost(old)
            assertEquals(before, monitor.changes.replayCache.single().revision)
            monitor.stop()
        }
    }

    @Test fun appAccessCanChangeWithoutLosingTheNetwork() {
        val manager = ConnectivityManager()
        val monitor = NetworkMonitor(manager)
        monitor.start()
        with(manager.watcher) {
            val current = manager.activeNetwork
            onBlockedStatusChanged(current, false)
            onBlockedStatusChanged(Network(2), true)
            assertEquals(0L, monitor.changes.replayCache.single().revision)
            onBlockedStatusChanged(current, true)
            onCapabilitiesChanged(current, NetworkCapabilities())
            onBlockedStatusChanged(current, true)
            assertEquals(NetworkKind.None, monitor.kind.value)
            assertEquals(1L, monitor.changes.replayCache.single().revision)
            onBlockedStatusChanged(current, false)
            assertEquals(NetworkKind.Wifi, monitor.kind.value)
            assertEquals(2L, monitor.changes.replayCache.single().revision)
        }
        monitor.stop()
    }

    @Test fun vpnExclusionChangesOnlyTheMatchingPeer() {
        val manager = ConnectivityManager()
        val monitor = NetworkMonitor(manager, routeType = { it.type })
        val peer = java.net.InetAddress.getByName("192.0.2.3")
        monitor.destinations = { mapOf("a" to listOf(peer), "b" to listOf(java.net.InetAddress.getLoopbackAddress())) }
        monitor.start()
        fun report(type: Int) = manager.watcher.onLinkPropertiesChanged(
            manager.activeNetwork, LinkProperties(routes = listOf(RouteInfo(peer, type = type))),
        )
        report(1) // RTN_UNICAST
        report(9) // RTN_THROW
        report(9)
        assertEquals(2L, monitor.changes.replayCache.single().revision)
        assertEquals(setOf("a"), monitor.changes.replayCache.single().engines)
        report(1)
        assertEquals(3L, monitor.changes.replayCache.single().revision)
        monitor.stop()
    }

    @Test fun directRouteNeedsTheSocketSourceAndAnOnLinkPeerOrAnIdentifiedVpn() {
        val manager = ConnectivityManager()
        val monitor = NetworkMonitor(manager)
        val local = java.net.InetAddress.getByName("192.0.2.1")
        val peer = java.net.InetAddress.getByName("192.0.2.2")
        monitor.start()
        with(manager.watcher) {
            onLinkPropertiesChanged(manager.activeNetwork, LinkProperties("wifi", listOf(LinkAddress(local)), listOf(RouteInfo(peer))))
            assertEquals(EnginePath.Lan, monitor.directPath(local, peer))
            assertEquals(EnginePath.UnknownDirect, monitor.directPath(local, local))
            onCapabilitiesChanged(manager.activeNetwork, NetworkCapabilities(4))
            onLinkPropertiesChanged(manager.activeNetwork, LinkProperties("tun0", listOf(LinkAddress(local))))
            assertEquals(EnginePath.Vpn("tun0"), monitor.directPath(local, peer))
            assertEquals(EnginePath.UnknownDirect, monitor.directPath(peer, local))
        }
        monitor.stop()
    }

    @Test fun privacyRotationDnsAndUnrelatedRoutesPreserveTheSession() {
        val manager = ConnectivityManager()
        val monitor = NetworkMonitor(manager)
        val peer = java.net.InetAddress.getByName("192.0.2.3")
        monitor.destinations = { mapOf("a" to listOf(peer)) }
        monitor.start()
        fun report(ip: String, vararg routes: RouteInfo, dns: List<java.net.InetAddress> = emptyList()) {
            manager.watcher.onLinkPropertiesChanged(manager.activeNetwork, LinkProperties(
                linkAddresses = listOf(LinkAddress(java.net.InetAddress.getByName(ip))),
                routes = routes.toList(), dnsServers = dns,
            ))
        }
        report("2001:db8::1")
        report("2001:db8::2", RouteInfo(java.net.InetAddress.getLoopbackAddress()), dns = listOf(peer))
        assertEquals(1L, monitor.changes.replayCache.single().revision)
        report("2001:db8:1::2")
        report("2001:db8:1::2", RouteInfo(peer))
        report("2001:db8:1::2")
        assertEquals(4L, monitor.changes.replayCache.single().revision)
        monitor.stop()
    }

    private class Rig(val scope: TestScope) {
        val manager = ConnectivityManager()
        val monitor = NetworkMonitor(manager).also { it.start() }
        val callback = manager.watcher
        val io = UnconfinedTestDispatcher(scope.testScheduler)
        val ids = listOf("a", "b")
        val registry = EngineRegistry(
            InMemoryPairedEngineStore(ids.map {
                pairedEngine(id = it, localHost = it, remote = RemoteRoute(tailcatAddress(), null))
            }),
            InMemoryIdentityStore().also { it.getOrCreate() }, io = io,
        ).also { it.allowSeveral(true) }
        val starts = mutableListOf<String>()
        val pending = mutableListOf<Continuation<DialedChannel>>()
        val pipes = mutableListOf<FramePipe>()
        val fakes = FakeTunnelClients()
        val tunnels = TailcatClients(io = io, start = fakes.start)
        var fail = true
        var tunnelOnly = false
        var hold = false
        var incompatible = false
        val connections = EngineConnections(registry, monitor.kind, scope.backgroundScope, tunnels, monitor.changes) { engine ->
            val dialer = object : EngineDialer {
                override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy): DialedChannel {
                    starts += endpoint.host
                    if (fail) throw IOException()
                    if (tunnelOnly) throw IOException()
                    if (hold) return suspendCoroutine { pending += it }
                    return greet()
                }

                override suspend fun dialTailcat(route: TailcatRoute, port: Int, trust: ServerTrustPolicy): DialedChannel {
                    if (fail) throw IOException()
                    tunnels.tunnel(route)
                    return greet()
                }

                override suspend fun releaseTailcat(route: TailcatRoute) = tunnels.release(route)

                suspend fun greet(): DialedChannel {
                    val pipe = FramePipe()
                    pipes += pipe
                    val info = EngineInfo(engine.id, "box", null, EngineKind.Linux, "linux", "amd64", engineVersion = "1")
                    pipe.send(AuthStatus(authenticated = true, protocolVersion = if (incompatible) 1 else 5,
                        minProtocolVersion = 1, appVersion = "1", hostname = "box", engine = info))
                    if (!incompatible) pipe.send(Welcome(protocolVersion = 5, authenticated = true, engine = info,
                        clientId = "client", deviceId = engine.deviceId, capabilities = emptyList(),
                        maxFrameBytes = 1048576, lastSeq = 0))
                    return DialedChannel(pipe.client, null)
                }
            }
            EngineConnection(engine.id, registry, dialer, ProtocolOpener(), { CLIENT }, monitor.kind,
                scope.backgroundScope, clock = { scope.testScheduler.currentTime }, sessionContext = io)
        }
        val foreground = MutableStateFlow(true)
        val lifecycle = ConnectionLifecycle(foreground, EngineConnectionsHosts(connections), scope.backgroundScope)

        init {
            connections.start()
            lifecycle.start()
        }

        fun attempts(vararg expected: String) {
            scope.runCurrent()
            assertEquals(expected.sorted(), starts.sorted())
            starts.clear()
        }

        fun stop() {
            lifecycle.stop()
            connections.stop()
            monitor.stop()
        }
    }

    @Test fun splitRouteRestartsOnlyItsEngine() = runTest {
        with(Rig(this)) {
            fail = false
            attempts("a", "b")
            val other = connections["b"]!!.session.value!!
            val peer = java.net.InetAddress.getByName("192.0.2.3")
            monitor.destinations = { mapOf("a" to listOf(peer)) }
            callback.onLinkPropertiesChanged(manager.activeNetwork, LinkProperties(routes = listOf(RouteInfo(peer))))
            attempts("a")
            assertSame(other, connections["b"]!!.session.value)
            stop()
        }
    }

    @Test fun uninterruptedChangesReplaceWaitRaceHeldWelcomeAndSession() = runTest {
        with(Rig(this)) {
            attempts("a", "b")
            assertTrue(ids.all { connections[it]!!.state.value is ConnectionState.Unreachable })
            fail = false
            hold = true
            val wifi = Network(2)
            callback.onAvailable(wifi)
            callback.onCapabilitiesChanged(wifi, NetworkCapabilities())
            callback.onLinkPropertiesChanged(wifi, LinkProperties())
            attempts("a", "b")
            advanceTimeBy(100)
            val changed = LinkProperties(routes = listOf(RouteInfo(java.net.InetAddress.getLoopbackAddress(), isDefaultRoute = true)))
            callback.onLinkPropertiesChanged(wifi, changed)
            attempts("a", "b")
            callback.onLinkPropertiesChanged(wifi, changed)
            attempts()
            advanceTimeBy(420)
            runCurrent()
            assertEquals(2, fakes.open)
            assertTrue(ids.all { connections[it]!!.session.value == null })
            hold = false
            callback.onCapabilitiesChanged(wifi, NetworkCapabilities(0))
            attempts("a", "b")
            assertEquals(2, fakes.networkChanges)
            assertEquals(0, fakes.open)
            assertTrue(pipes.take(2).all { it.isClosed })
            val sessions = ids.map { connections[it]!!.session.value!! }
            assertEquals(4, pending.size)
            val late = FramePipe()
            pending.first().resume(DialedChannel(late.client, null))
            pending.drop(1).forEach { it.resumeWithException(IOException()) }
            advanceTimeBy(600)
            attempts()
            assertTrue(late.isClosed)
            assertEquals(sessions, ids.map { connections[it]!!.session.value })
            callback.onLinkPropertiesChanged(wifi, LinkProperties(linkAddresses = listOf(LinkAddress(java.net.InetAddress.getLoopbackAddress()))))
            attempts("a", "b")
            assertTrue(pipes.dropLast(2).all { it.isClosed })
            connections.disconnect("a")
            callback.onAvailable(Network(3))
            attempts("b")
            incompatible = true
            callback.onAvailable(Network(4))
            attempts("b")
            assertTrue(connections["b"]!!.state.value is ConnectionState.Incompatible)
            callback.onAvailable(Network(5))
            attempts()
            registry.allowSeveral(false)
            runCurrent()
            registry.allowSeveral(true)
            runCurrent()
            callback.onAvailable(Network(7))
            attempts()
            connections.unpair("b")
            callback.onAvailable(Network(6))
            attempts()
            assertNull(connections["b"])
            stop()
        }
    }

    @Test fun backgroundAndHiddenEnginesStayOffUntilEligible() = runTest {
        with(Rig(this)) {
            attempts("a", "b")
            registry.allowSeveral(false)
            runCurrent()
            callback.onAvailable(Network(2))
            attempts("a")
            foreground.value = false
            runCurrent()
            advanceTimeBy(31_000)
            runCurrent()
            starts.clear()
            registry.allowSeveral(true)
            callback.onAvailable(Network(3))
            attempts()
            connections.disconnect("a")
            foreground.value = true
            attempts("b")
            stop()
        }
    }

    @Test fun lostBridgesAreRebuiltOnReturnAfterSuspension() = runTest {
        with(Rig(this)) {
            fail = false
            tunnelOnly = true
            attempts("a", "b")
            assertEquals(2, fakes.open)
            assertTrue(ids.all { connections[it]!!.session.value != null })
            foreground.value = false
            runCurrent()
            fakes.endAll()
            advanceTimeBy(31_000)
            runCurrent()
            assertTrue(pipes.all { it.isClosed })
            assertEquals(0, fakes.open)
            callback.onAvailable(Network(2))
            attempts()
            foreground.value = true
            attempts("a", "b")
            assertEquals(4, fakes.started)
            assertEquals(2, fakes.open)
            assertTrue(ids.all { connections[it]!!.session.value != null })
            stop()
        }
    }
}
