// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.ProtocolTimeouts
import ai.koecode.connection.koewire.acceptHello
import ai.koecode.connection.koewire.authStatus
import ai.koecode.connection.koewire.welcome
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.FakeTunnelClients
import ai.koecode.connection.testing.FramePipe
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.pairedEngine
import ai.koecode.connection.testing.tailcatAddress
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.transport.Endpoint
import ai.koecode.connection.transport.TunnelPath
import java.io.IOException
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

/**
 * The life of an engine's Tailcat tunnel with the real [TailcatClients] over fake tunnels:
 * opened by the dial that needs it, closed with the connection or when a host
 * wins; told of network changes and of the return to the foreground; a session through it outlives a
 * change of network kind.
 */
class TailcatTunnelLifecycleTest {
    @Test fun unknownRegionIdFailsAsAnUnreachableTunnel() = runTest {
        val tunnels = TailcatClients()
        val route = TailcatRoute(tailcatAddress(region = 302), NodeKey.generate())
        assertFailsWith<IOException> { tunnels.tunnel(route) }
        assertNull(tunnels.opened(route))
    }

    private class Dialer(private val scope: CoroutineScope, private val tunnels: TailcatTunnels) : EngineDialer {
        /** When the LAN answers, in ms after its dial; null: it stays silent. */
        var lanAfterMs: Long? = null

        /** Whether the engine answers inside the tunnel (the tunnel itself always starts). */
        var tunnelReachesEngine = false
        val dials = CopyOnWriteArrayList<String>()
        val pipes = CopyOnWriteArrayList<FramePipe>()

        override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy): DialedChannel {
            dials += endpoint.host
            delay(lanAfterMs ?: awaitCancellation())
            return engine()
        }

        override suspend fun dialTailcat(route: TailcatRoute, port: Int, trust: ServerTrustPolicy): DialedChannel {
            dials += Endpoint.TAILCAT_HOST
            val tunnel = tunnels.tunnel(route)
            if (!tunnelReachesEngine) throw ConnectionError.Unreachable(IOException("No stream to the engine"))
            try {
                tunnel.openStream(port, 1_000).abort()
            } catch (e: IOException) {
                throw ConnectionError.Unreachable(e)
            }
            return engine { EnginePath.Tunnel((tunnel as ai.koecode.connection.transport.TailcatTunnelClient).path) }
        }

        override suspend fun releaseTailcat(route: TailcatRoute) = tunnels.release(route)

        private fun engine(path: (() -> EnginePath)? = null): DialedChannel {
            val pipe = FramePipe().also { pipes += it }
            scope.launch {
                val peer = ai.koecode.connection.koewire.ENGINE.copy(engineId = "engine-1")
                pipe.send(authStatus().copy(engine = peer))
                pipe.acceptHello(welcome(engine = peer, capabilities = emptyList()))
            }
            return DialedChannel(pipe.client, null, path = path)
        }

        fun tailcatDials() = dials.count { it == Endpoint.TAILCAT_HOST }
    }

    private class Fixture(val scope: TestScope, engine: PairedEngine = pairedEngine(remote = RemoteRoute(tailcatAddress(), null))) {
        val io = UnconfinedTestDispatcher(scope.testScheduler)
        val registry = EngineRegistry(InMemoryPairedEngineStore(listOf(engine)), InMemoryIdentityStore().also { it.getOrCreate() }, io = io)
        val network = MutableStateFlow(NetworkKind.Wifi)
        val networkChanges = MutableStateFlow(0L)
        val fakes = FakeTunnelClients()
        val tunnels = TailcatClients(io = io, start = fakes.start)
        val dialer = Dialer(scope.backgroundScope, tunnels)
        val connections = EngineConnections(registry, network, scope.backgroundScope, tunnels, networkChanges) { paired ->
            EngineConnection(
                engineId = paired.id,
                registry = registry,
                dialer = dialer,
                opener = ProtocolOpener(),
                client = { CLIENT },
                network = network,
                parentScope = scope.backgroundScope,
                timeouts = ProtocolTimeouts(handshakeMs = 5_000),
                wallClock = { 42 },
                clock = { scope.testScheduler.currentTime },
                sessionContext = io,
            )
        }

        val connection: EngineConnection get() = connections["engine-1"]!!

        suspend fun connected(): ConnectionState.Connected {
            connections.start()
            return connection.state.first { it is ConnectionState.Connected } as ConnectionState.Connected
        }
    }

    @Test
    fun failedRoundsReleaseTheirTunnels() = runTest {
        val f = Fixture(this, pairedEngine(localHost = null, remoteHost = null, remote = RemoteRoute(tailcatAddress(), null)))
        f.connections.start()
        advanceTimeBy(60_000)
        val dials = f.dialer.tailcatDials()
        assert(dials >= 3) { "retried through the tunnel: $dials" }
        assertEquals(dials, f.fakes.started)
        assertEquals(0, f.tunnels.openCount())

        f.connection.disconnect()
        runCurrent()
        assertEquals(0, f.tunnels.openCount())
        assertEquals(0, f.fakes.open)
    }

    @Test
    fun aTunnelThatEndedByItselfIsStartedAgain() = runTest {
        val f = Fixture(this, pairedEngine(localHost = null, remoteHost = null, remote = RemoteRoute(tailcatAddress(), null)))
        f.dialer.tunnelReachesEngine = true
        assertEquals(ConnectionRoute.Tailcat, f.connected().route)

        // The client closes on its own, and the session through it drops: the retries must not reuse it.
        f.fakes.endAll()
        f.dialer.pipes.last().close()
        runCurrent()
        advanceTimeBy(30_000)
        assertIs<ConnectionState.Connected>(f.connection.state.value)
        assertEquals(2, f.fakes.started, "a new tunnel for the dead one")
        assertEquals(1, f.fakes.open, "the dead one closed, only the new one open")
        assertEquals(1, f.tunnels.openCount())
        f.connections.stop()
        runCurrent()
        assertEquals(0, f.fakes.open)
    }

    @Test
    fun aHostThatWinsClosesTheTunnelNobodyUses() = runTest {
        val f = Fixture(this)
        f.dialer.lanAfterMs = 700 // Tailcat starts at 400 ms, the LAN connects at 700 ms
        assertEquals(ConnectionRoute.Host("192.168.1.10"), f.connected().route)
        runCurrent()
        assertEquals(1, f.fakes.started)
        assertEquals(0, f.fakes.open)
        assertEquals(0, f.tunnels.openCount())
    }

    @Test
    fun throughTailcatANetworkChangeDialsAgain() = runTest {
        val f = Fixture(this)
        f.dialer.tunnelReachesEngine = true
        assertEquals(ConnectionRoute.Tailcat, f.connected().route)
        val dialsBefore = f.dialer.dials.size

        f.network.value = NetworkKind.Cellular
        f.networkChanges.value++
        runCurrent()
        advanceTimeBy(5_000)
        assertIs<ConnectionState.Connected>(f.connection.state.value)
        assert(f.dialer.dials.size > dialsBefore)
        assertEquals(1, f.fakes.networkChanges)
        assertEquals(1, f.fakes.open)
        f.connections.stop()
        runCurrent()
        assertEquals(0, f.fakes.open)
    }

    @Test
    fun theOpenTunnelTellsItsPathAndNoneOnceClosed() = runTest {
        val f = Fixture(this)
        val tailcat = f.registry.engines.value.single().remote!!.tailcat!!
        assertEquals(null, f.tunnels.path(tailcat), "no tunnel yet")
        f.dialer.tunnelReachesEngine = true
        f.fakes.path = TunnelPath.Relay
        assertEquals(ConnectionRoute.Tailcat, f.connected().route)
        assertEquals(TunnelPath.Relay, f.tunnels.path(tailcat))
        val history = f.connection.presentation.history
        assertEquals(ConfirmedPath(EnginePath.Tunnel(TunnelPath.Relay)), history.state.value)
        f.fakes.path = TunnelPath.Direct
        history.refresh()
        assertEquals(ConfirmedPath(EnginePath.Tunnel(TunnelPath.Direct)), history.state.value)
        assertEquals(TunnelPath.Direct, f.tunnels.path(tailcat))

        f.connections.stop()
        runCurrent()
        val last = checkNotNull(history.state.value)
        checkNotNull(last.lostAtMs)
        f.fakes.path = TunnelPath.Relay
        history.refresh()
        assertEquals(last, history.state.value)
        assertEquals(EnginePath.Tunnel(TunnelPath.Direct), last.path)
        assertEquals(null, f.tunnels.path(tailcat), "closed with the connection")
    }

    @Test
    fun throughTheLanANetworkChangeDialsAgain() = runTest {
        val f = Fixture(this)
        f.dialer.lanAfterMs = 0
        assertEquals(ConnectionRoute.Host("192.168.1.10"), f.connected().route)
        f.network.value = NetworkKind.Cellular
        f.networkChanges.value++
        runCurrent()
        advanceTimeBy(5_000)
        assert(f.dialer.dials.size > 1) { "dialled again: ${f.dialer.dials}" }
        f.connections.stop()
    }

    @Test
    fun everyNetworkChangeAndReturnReachesTheOpenTunnels() = runTest {
        val f = Fixture(this)
        f.dialer.tunnelReachesEngine = true
        f.connected()
        repeat(3) {
            f.networkChanges.value++
            advanceTimeBy(600)
        }
        repeat(2) { f.connections.returnedToForeground() }
        assertEquals(3, f.fakes.networkChanges)
        assertEquals(2, f.fakes.wakes)

        // Unpaired: its tunnel goes, and with none open nothing is told.
        f.connections.unpair("engine-1")
        runCurrent()
        assertEquals(0, f.fakes.open)
        f.networkChanges.value++
        runCurrent()
        f.connections.returnedToForeground()
        assertEquals(3, f.fakes.networkChanges)
        assertEquals(2, f.fakes.wakes)
        f.connections.stop()
    }

    @Test
    fun aNewAddressClosesTheOldTunnel() = runTest {
        val f = Fixture(this)
        f.dialer.tunnelReachesEngine = true
        f.connected()
        // Rotated: the open session is kept until the engine drops it, then the new address is dialled.
        f.registry.setTailcat("engine-1", tailcatAddress())
        runCurrent()
        assertEquals(1, f.fakes.open)
        f.dialer.pipes.last().close()
        runCurrent()
        f.connection.wakeUp()
        advanceTimeBy(60_000)
        assertIs<ConnectionState.Connected>(f.connection.state.value)
        assertEquals(2, f.fakes.started)
        assertEquals(1, f.fakes.open, "only the new address's tunnel")
        assertEquals(1, f.tunnels.openCount())
        f.connections.stop()
        runCurrent()
        assertEquals(0, f.fakes.open)
    }
}
