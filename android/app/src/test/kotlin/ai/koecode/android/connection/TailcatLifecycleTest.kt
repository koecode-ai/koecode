// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.android.BuildConfig

import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.engine.DialedChannel
import ai.koecode.connection.engine.EngineConnection
import ai.koecode.connection.engine.EngineConnections
import ai.koecode.connection.engine.EngineDialer
import ai.koecode.connection.engine.EngineRegistry
import ai.koecode.connection.engine.InMemoryPairedEngineStore
import ai.koecode.connection.engine.NetworkKind
import ai.koecode.connection.engine.RemoteRoute
import ai.koecode.connection.engine.TailcatClients
import ai.koecode.connection.engine.TailcatRoute
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.transport.Endpoint
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.FakeTunnelClients
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.pairedEngine
import ai.koecode.connection.testing.tailcatAddress
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * The engines' Tailcat tunnels under [ConnectionLifecycle], with the real connections and
 * [TailcatClients] over fake tunnels that count what is done to them. Each engine is reachable only
 * through its tunnel, and its connection keeps it open while it runs.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class TailcatLifecycleTest {
    @Test fun buildHasNoRelayMap() {
        assertEquals(false, BuildConfig::class.java.declaredFields.any { it.name == "TAILCAT_DERP_MAP_URL" })
    }

    /** The engine is only behind its tunnel: dialling opens the tunnel and the connection stays on it. */
    private class TunnelDialer(private val tunnels: TailcatClients) : EngineDialer {
        override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy): DialedChannel = awaitCancellation()

        override suspend fun dialTailcat(route: TailcatRoute, port: Int, trust: ServerTrustPolicy): DialedChannel {
            tunnels.tunnel(route)
            awaitCancellation()
        }

        override suspend fun releaseTailcat(route: TailcatRoute) = tunnels.release(route)
    }

    private class Rig(scope: TestScope, visible: Boolean = true) {
        val io = UnconfinedTestDispatcher(scope.testScheduler)
        val registry = EngineRegistry(
            InMemoryPairedEngineStore(
                listOf("a", "b").map { pairedEngine(id = it, localHost = null, remoteHost = null, remote = RemoteRoute(tailcatAddress(), null)) },
            ),
            InMemoryIdentityStore().also { it.getOrCreate() },
            io = io,
        ).also { it.allowSeveral(true) }
        val network = MutableStateFlow(NetworkKind.Wifi)
        val networkChanges = MutableStateFlow(0L)
        val fakes = FakeTunnelClients()
        val tunnels = TailcatClients(io = io, start = fakes.start)
        private val dialer = TunnelDialer(tunnels)
        val connections = EngineConnections(registry, network, scope.backgroundScope, tunnels, networkChanges) { engine ->
            EngineConnection(
                engineId = engine.id,
                registry = registry,
                dialer = dialer,
                opener = ProtocolOpener(),
                client = { CLIENT },
                network = network,
                parentScope = scope.backgroundScope,
                sessionContext = io,
            )
        }
        val foreground = MutableStateFlow(visible)
        val voiceOn = MutableStateFlow(false)
        val lifecycle = ConnectionLifecycle(
            foreground = foreground,
            hosts = EngineConnectionsHosts(connections),
            scope = scope.backgroundScope,
            voiceOn = voiceOn,
        )

        init {
            lifecycle.start()
            connections.start()
        }
    }

    @Test
    fun afterTheBackgroundGraceNoTunnelIsLeftOpen() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        runCurrent()
        assertEquals("one tunnel per engine", 2, rig.fakes.open)

        rig.foreground.value = false
        advanceTimeBy(29_000)
        assertEquals("open during the grace", 2, rig.fakes.open)
        advanceTimeBy(2_000)
        assertEquals(0, rig.fakes.open)
        assertEquals(0, rig.tunnels.openCount())
        // No retry of theirs opens one again in the background.
        advanceTimeBy(10 * 60_000)
        assertEquals(2, rig.fakes.started)

        rig.foreground.value = true
        runCurrent()
        assertEquals("opened again with the connections", 2, rig.fakes.open)
        rig.connections.stop()
    }

    @Test
    fun aProcessAPushStartedOpensOnlyWhatAnAnswerNeedsUntilTheAppIsOpened() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this, visible = false)
        advanceTimeBy(60_000)
        assertEquals(0, rig.fakes.started)

        rig.lifecycle.withConnection("a") {
            runCurrent()
            assertEquals(1, rig.fakes.open)
        }
        runCurrent()
        assertEquals(0, rig.fakes.open)
        assertEquals("only the engine answered", 1, rig.fakes.started)

        // Opened during another answer: both connect, and the answer's stays when it ends.
        rig.lifecycle.withConnection("a") {
            rig.foreground.value = true
            runCurrent()
        }
        runCurrent()
        assertEquals(2, rig.fakes.open)
        assertEquals(3, rig.fakes.started)
        rig.connections.stop()
    }

    @Test
    fun voiceKeepsTheTunnelsOpenUntilItEnds() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        runCurrent()
        rig.voiceOn.value = true
        rig.foreground.value = false // the screen locked mid-turn
        advanceTimeBy(10 * 60_000)
        assertEquals(2, rig.fakes.open)
        assertEquals("never closed, never restarted", 2, rig.fakes.started)

        rig.voiceOn.value = false
        advanceTimeBy(31_000)
        assertEquals(0, rig.fakes.open)
        rig.connections.stop()
    }

    @Test
    fun aNotificationActionOpensItsEngineTunnelOnlyWhileItRuns() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        runCurrent()
        rig.foreground.value = false
        advanceTimeBy(31_000)
        assertEquals(0, rig.fakes.open)

        rig.lifecycle.withConnection("a") {
            runCurrent()
            assertEquals("only the engine of the action", 1, rig.fakes.open)
        }
        runCurrent()
        assertEquals(0, rig.fakes.open)
        rig.connections.stop()
    }

    @Test
    fun everyNetworkChangeAndEveryReturnReachTheOpenTunnels() = runTest(UnconfinedTestDispatcher()) {
        val rig = Rig(this)
        runCurrent()
        repeat(3) {
            rig.network.value = if (it % 2 == 0) NetworkKind.Cellular else NetworkKind.Wifi
            rig.networkChanges.value++
            runCurrent()
        }
        assertEquals("each of the 2 tunnels, 3 times", 6, rig.fakes.networkChanges)

        repeat(2) {
            rig.foreground.value = false
            advanceTimeBy(5_000) // within the grace: the tunnels stay open
            rig.foreground.value = true
            runCurrent()
        }
        assertEquals("each of the 2 tunnels, 2 returns", 4, rig.fakes.wakes)
        assertEquals("two initial tunnels and two per network change", 8, rig.fakes.started)
        rig.connections.stop()
    }
}
