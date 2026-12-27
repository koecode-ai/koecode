// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.ProtocolTimeouts
import ai.koecode.connection.koewire.ENGINE
import ai.koecode.connection.koewire.acceptHello
import ai.koecode.connection.koewire.authStatus
import ai.koecode.connection.koewire.welcome
import ai.koecode.connection.tunnel.TunnelException
import ai.koecode.connection.tunnel.TunnelSocketOpener
import ai.koecode.connection.tunnel.TunnelWay
import ai.koecode.koewire.Capability
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.FramePipe
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.pairedEngine
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.transport.Endpoint
import ai.koecode.koewire.Close
import ai.koecode.koewire.CloseCode
import ai.koecode.koewire.EngineColor
import ai.koecode.koewire.EngineInfo
import ai.koecode.koewire.EngineChanged
import ai.koecode.koewire.Rpc
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.RpcResult
import ai.koecode.koewire.SessionRemoved
import java.io.IOException
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNotSame
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.currentTime
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout

/**
 * One host's connection, against hosts in memory and in virtual time: host order across
 * networks, the switch after 250 ms, the backoff, the reconnection and when it stops.
 */
class EngineConnectionTest {
    /** What a host does when dialled. */
    private sealed interface Host {
        /** Never answers (a LAN address from another network). */
        data object Silent : Host

        data class Fails(val error: ConnectionError) : Host

        /** A KoeWire engine: auth_status, hello → welcome, then whatever the test does with its pipe. */
        data object Engine : Host

        /** A host older than KoeWire. */
        data object Older : Host

        /** A host whose first frame is not `auth_status`, on every connection. */
        data object Broken : Host
    }

    private class Dialer(private val scope: CoroutineScope, private val now: () -> Long) : EngineDialer {
        val hosts = mutableMapOf<String, Host>()
        val dials = CopyOnWriteArrayList<Pair<String, Long>>()
        val pipes = CopyOnWriteArrayList<FramePipe>()

        /** What the engines announce in `welcome`. */
        var capabilities: List<Capability> = emptyList()

        /** The engine as `welcome` gives it. */
        var engine: EngineInfo = ENGINE

        override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy): DialedChannel {
            dials += endpoint.host to now()
            return when (val host = hosts[endpoint.host] ?: Host.Fails(ConnectionError.Unreachable(IOException("unknown host")))) {
                Host.Silent -> awaitCancellation()
                is Host.Fails -> throw host.error
                Host.Engine -> {
                    val pipe = FramePipe().also { pipes += it }
                    scope.launch {
                        val peer = engine.copy(engineId = if (endpoint.host.startsWith("host-")) endpoint.host.removePrefix("host-") else "engine-1")
                        pipe.send(authStatus().copy(engine = peer))
                        pipe.acceptHello(welcome(capabilities = capabilities, engine = peer))
                    }
                    DialedChannel(pipe.client, null)
                }
                Host.Older -> {
                    val pipe = FramePipe().also { pipes += it }
                    scope.launch { pipe.send(authStatus(version = 3)) }
                    DialedChannel(pipe.client, null)
                }
                Host.Broken -> {
                    val pipe = FramePipe().also { pipes += it }
                    scope.launch { pipe.send(SessionRemoved(sessionId = "s1"), seq = 1) }
                    DialedChannel(pipe.client, null)
                }
            }
        }
    }

    private inner class Fixture(
        val scope: TestScope,
        val engines: List<PairedEngine>,
        network: NetworkKind = NetworkKind.Wifi,
        several: Boolean = true,
    ) {
        val identity = InMemoryIdentityStore().also { it.getOrCreate() }
        val registry = EngineRegistry(InMemoryPairedEngineStore(engines), identity, io = UnconfinedTestDispatcher(scope.testScheduler))
            .also { it.allowSeveral(several) }
        val network = MutableStateFlow(network)
        val dialer = Dialer(scope.backgroundScope) { scope.currentTime }

        fun connection(id: String = engines.first().id, tunnelSockets: TunnelSocketOpener = TunnelSocketOpener.NONE) = EngineConnection(
            engineId = id,
            registry = registry,
            dialer = dialer,
            opener = ProtocolOpener(),
            client = { CLIENT },
            network = network,
            parentScope = scope.backgroundScope,
            timeouts = ProtocolTimeouts(handshakeMs = 5_000),
            wallClock = { 42 },
            clock = { scope.currentTime },
            sessionContext = UnconfinedTestDispatcher(scope.testScheduler),
            tunnelSockets = tunnelSockets,
        )

        fun connections() = EngineConnections(registry, network, scope.backgroundScope) { connection(it.id) }

        /** The first host as an engine, connected on its own. */
        suspend fun connected(): EngineConnection {
            dialer.hosts[engines.first().localHost!!] = Host.Engine
            return connection().also {
                it.connect()
                it.state.first { state -> state is ConnectionState.Connected }
            }
        }

        /** Every host as an engine, connected through [connections]. */
        suspend fun connectedHosts(): EngineConnections {
            engines.forEach { dialer.hosts[it.localHost!!] = Host.Engine }
            return connections().also { hosts ->
                hosts.start()
                scope.runCurrent()
                engines.forEach { engine -> hosts[engine.id]!!.state.first { it is ConnectionState.Connected } }
            }
        }
    }

    private val both = pairedEngine(localHost = "lan", remoteHost = "tailnet")

    @Test
    fun `on Wi-Fi the local host goes first, and the remote one after 250 ms without connecting`() = runTest {
        val f = Fixture(this, listOf(both))
        f.dialer.hosts += mapOf("lan" to Host.Silent, "tailnet" to Host.Engine)
        val connection = f.connection()
        connection.connect()
        val connected = assertIs<ConnectionState.Connected>(connection.state.first { it is ConnectionState.Connected })
        assertEquals(ConnectionRoute.Host("tailnet"), connected.route)
        assertEquals(listOf("lan" to 0L, "tailnet" to 250L), f.dialer.dials.toList())
        assertEquals(42, f.registry.get(both.id)?.lastConnectedAt)
        connection.close()
    }

    @Test
    fun `the engine's colour from welcome and engine renamed is kept in the registry`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan")))
        f.dialer.engine = ENGINE.copy(engineColor = EngineColor.Teal)
        val connection = f.connected()
        runCurrent()
        assertEquals(EngineColor.Teal, f.registry.get("engine-1")?.color)

        f.dialer.pipes.single().send(EngineChanged(ENGINE.copy(engineName = "Studio", engineColor = EngineColor.Orange)), seq = 1)
        runCurrent()
        assertEquals("Studio", f.registry.get("engine-1")?.name)
        assertEquals(EngineColor.Orange, f.registry.get("engine-1")?.color)

        f.dialer.pipes.single().send(EngineChanged(ENGINE.copy(engineName = "Studio", engineColor = EngineColor.Unknown("crimson"))), seq = 2)
        runCurrent()
        assertNull(f.registry.get("engine-1")?.color, "a colour this app does not know is none")
        connection.close()
    }

    @Test
    fun `on mobile data the stored order still applies`() = runTest {
        val f = Fixture(this, listOf(both), NetworkKind.Cellular)
        f.dialer.hosts += mapOf("lan" to Host.Engine, "tailnet" to Host.Engine)
        val connection = f.connection()
        connection.connect()
        assertEquals(ConnectionRoute.Host("lan"), assertIs<ConnectionState.Connected>(connection.state.first { it is ConnectionState.Connected }).route)
        assertEquals(listOf("lan"), f.dialer.dials.map { it.first })
        connection.close()
    }

    @Test
    fun `refresh from a failure waits for one round even when the notice stays unchanged`() = runTest {
        val f = Fixture(this, listOf(both))
        val connection = f.connection()
        connection.connect()
        advanceTimeBy(251)
        val failure = assertIs<ConnectionNotice.Failed>(connection.presentation.notice.value)
        val retry = launch { connection.wakeUpAndWait() }
        runCurrent()
        assertTrue(retry.isActive)
        advanceTimeBy(251)
        assertTrue(retry.isCompleted)
        assertEquals(failure, connection.presentation.notice.value)
        assertEquals(4, f.dialer.dials.size)

        f.dialer.hosts["lan"] = Host.Engine
        val recovery = launch { connection.wakeUpAndWait() }
        runCurrent()
        assertTrue(recovery.isCompleted)
        assertEquals(ConnectionNotice.Connected, connection.presentation.notice.value)
        connection.close()
    }

    @Test
    fun `a failed round waits with backoff, and waking up retries at once`() = runTest {
        val f = Fixture(this, listOf(both))
        val connection = f.connection()
        connection.connect()
        advanceTimeBy(251)
        val first = assertIs<ConnectionState.Unreachable>(connection.state.value)
        assertIs<ConnectionError.Unreachable>(first.error)
        assertTrue(first.retryInMs in 500..1_000, "first wait ${first.retryInMs}")
        assertEquals(2, f.dialer.dials.size, "both hosts in the first round")

        advanceTimeBy(first.retryInMs + 251)
        val second = assertIs<ConnectionState.Unreachable>(connection.state.value)
        assertTrue(second.retryInMs in 1_000..2_000, "second wait ${second.retryInMs}")
        assertEquals(4, f.dialer.dials.size)

        // Back to the foreground: no waiting, and the backoff starts again.
        connection.wakeUp()
        advanceTimeBy(251)
        assertEquals(6, f.dialer.dials.size)
        val third = assertIs<ConnectionState.Unreachable>(connection.state.value)
        assertTrue(third.retryInMs in 500..1_000, "after waking up ${third.retryInMs}")
        connection.close()
    }

    @Test
    fun anEmptyAnnouncementKeepsTheSessionAndWaitsForANewRouteAfterLoss() = runTest {
        val f = Fixture(this, listOf(both))
        val connections = f.connectedHosts()
        val connection = connections[both.id]!!
        val original = connection.session.value
        f.registry.replaceAddresses(both.id, both.spkiPin, emptyList())
        runCurrent()
        assertSame(original, connection.session.value)
        f.dialer.pipes.single().close()
        advanceTimeBy(60_000)
        assertIs<ConnectionState.Disconnected>(connection.state.value)
        assertEquals(1, f.dialer.dials.size)
        f.dialer.hosts["manual"] = Host.Engine
        f.registry.setRemoteHost(both.id, "manual")
        runCurrent()
        assertIs<ConnectionState.Connected>(connection.state.value)
        assertEquals(listOf("lan", "manual"), f.dialer.dials.map { it.first })
        connections.stop()
    }

    @Test
    fun `a session loss starts recovery and only exhaustion turns it into a failure`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan")))
        val connection = f.connected()
        val presentation = connection.presentation
        assertEquals(ConfirmedPath(EnginePath.UnknownDirect), presentation.history.state.value)
        f.dialer.hosts["lan"] = Host.Fails(ConnectionError.Unreachable())
        f.dialer.pipes.single().close()
        runCurrent()
        assertEquals(ConnectionNotice.Reconnecting, presentation.notice.value)
        val last = ConfirmedPath(EnginePath.UnknownDirect, 42)
        assertEquals(last, presentation.history.state.value)
        connection.wakeUp()
        runCurrent()
        val failure = assertIs<ConnectionNotice.Failed>(presentation.notice.value)
        assertEquals("unreachable", failure.reason.key)
        connection.disconnect()
        f.dialer.hosts["lan"] = Host.Silent
        connection.connect()
        runCurrent()
        assertEquals(failure, presentation.notice.value)
        assertEquals(last, presentation.history.state.value)
        f.dialer.hosts["lan"] = Host.Engine
        connection.connect()
        runCurrent()
        assertEquals(ConnectionNotice.Connected, presentation.notice.value)
        assertEquals(ConfirmedPath(EnginePath.UnknownDirect), presentation.history.state.value)
        connection.close()
    }

    @Test
    fun `a dropped connection reconnects, keeping the host's continuity`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan")))
        val connection = f.connected()
        val firstSession = connection.session.value
        val continuity = connection.continuity

        f.dialer.pipes.single().close()
        val dropped = assertIs<ConnectionState.Unreachable>(connection.state.first { it is ConnectionState.Unreachable })
        assertIs<ConnectionError.ConnectionLost>(dropped.error)
        connection.state.first { it is ConnectionState.Connected }
        assertNotSame(firstSession, connection.session.value)
        assertSame(continuity, connection.continuity)
        assertEquals(2, f.dialer.dials.size)
        connection.close()
    }

    @Test
    fun `a connection dialled on another kind of network reconnects at once, but not after a short loss`() = runTest {
        // After cellular → Wi-Fi the old socket is dead, but its timeout takes 30 s.
        val f = Fixture(this, listOf(both))
        f.dialer.hosts += mapOf("lan" to Host.Engine, "tailnet" to Host.Engine)
        val connection = f.connection()
        connection.connect()
        assertEquals(ConnectionRoute.Host("lan"), assertIs<ConnectionState.Connected>(connection.state.first { it is ConnectionState.Connected }).route)

        // No network for a moment, then the same kind again: the socket may have survived.
        f.network.value = NetworkKind.None
        runCurrent()
        f.network.value = NetworkKind.Wifi
        runCurrent()
        assertIs<ConnectionState.Connected>(connection.state.value)
        assertEquals(1, f.dialer.dials.size)

        // Mobile data: the same first host, as soon as the backoff's first wait ends.
        val changedAt = currentTime
        f.network.value = NetworkKind.Cellular
        connection.networkChanged()
        advanceTimeBy(1_000)
        runCurrent()
        val again = withTimeout(5_000) { connection.state.first { it is ConnectionState.Connected && it.route == ConnectionRoute.Host("lan") } }
        assertIs<ConnectionState.Connected>(again)
        assertTrue(currentTime - changedAt <= 1_000, "reconnected after ${currentTime - changedAt} ms")
        assertEquals(listOf("lan", "lan"), f.dialer.dials.map { it.first })
        connection.close()
    }

    @Test
    fun `a host that revokes this device is unpaired, and only that one`() = runTest {
        val other = pairedEngine(id = "other", pin = "cd".repeat(32))
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan"), other))
        val connection = f.connected()

        f.dialer.pipes.single().send(Close(CloseCode.Revoked, "device revoked"))
        val stopped = assertIs<ConnectionState.Disconnected>(connection.state.first { it is ConnectionState.Disconnected })
        assertIs<ConnectionError.Unpaired>(stopped.error)
        assertEquals(listOf("other"), f.registry.engines.value.map { it.id })
        assertTrue(f.identity.exists(), "another host is still paired")
        assertNull(connection.session.value)
        assertTrue(!connection.isRunning)
    }

    @Test
    fun `a pin rejected by every host is terminal without unpairing`() = runTest {
        // Any server that answers at the host's address can present another certificate (a machine that
        // got the engine's old IP, or an attacker on the Wi-Fi): that must not unpair the host nor delete
        // the identity every other host knows.
        val f = Fixture(this, listOf(both))
        f.dialer.hosts += mapOf("lan" to Host.Fails(ConnectionError.PinRejected(null)), "tailnet" to Host.Fails(ConnectionError.PinRejected(null)))
        val connection = f.connection()
        connection.connect()
        val waiting = assertIs<ConnectionState.Disconnected>(connection.state.first { it is ConnectionState.Disconnected && it.error != null })
        assertIs<ConnectionError.PinRejected>(waiting.error)
        assertEquals(1, f.registry.engines.value.size)
        assertTrue(f.identity.exists(), "the identity stays")
        connection.close()
    }

    @Test
    fun `a pin rejected by one host while the other is out of reach is retried, not unpaired`() = runTest {
        // Another network reusing the LAN address: that server is not ours, but ours may be back later.
        val f = Fixture(this, listOf(both))
        f.dialer.hosts += mapOf("lan" to Host.Fails(ConnectionError.PinRejected(null)), "tailnet" to Host.Fails(ConnectionError.Unreachable(IOException("timeout"))))
        val connection = f.connection()
        connection.connect()
        val waiting = assertIs<ConnectionState.Unreachable>(connection.state.first { it is ConnectionState.Unreachable })
        assertIs<ConnectionError.Unreachable>(waiting.error)
        assertEquals(1, f.registry.engines.value.size)
        connection.close()
    }

    @Test
    fun `a host that breaks the protocol on every connection is retried ever more slowly, up to ten seconds, never left alone`() = runTest {
        // S1, as the iPhone: a host that breaks the protocol on every connection is reconnected for as long
        // as it takes, shown as any host being reconnected.
        val f = Fixture(this, listOf(pairedEngine(localHost = "broken")))
        f.dialer.hosts["broken"] = Host.Broken
        val connection = f.connection()
        connection.connect()
        advanceTimeBy(30 * 60_000)
        val retrying = assertIs<ConnectionState.Unreachable>(connection.state.value)
        assertIs<ConnectionError.ProtocolViolation>(retrying.error)
        val waits = f.dialer.dials.map { it.second }.zipWithNext { a, b -> b - a }
        assertTrue(waits.size > 20, "still retried after half an hour: ${waits.size} waits")
        assertTrue(waits.take(5).zipWithNext().all { (a, b) -> b > a }, "ever longer waits: $waits")
        assertEquals(10_000L, waits.max())
        connection.close()
    }

    @Test
    fun `a host out of reach is retried for as long as it takes`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan")))
        val connection = f.connection()
        connection.connect()
        advanceTimeBy(10 * 60_000)
        assertIs<ConnectionState.Unreachable>(connection.state.value)
        assertTrue(f.dialer.dials.size > 15, "${f.dialer.dials.size} rounds")
        connection.close()
    }

    @Test
    fun `a host older than KoeWire is incompatible until the user asks`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "old")))
        f.dialer.hosts["old"] = Host.Older
        val connection = f.connection()
        connection.connect()
        val stopped = assertIs<ConnectionState.Incompatible>(connection.state.first { it is ConnectionState.Incompatible })
        assertIs<ConnectionError.ProtocolIncompatible>(stopped.error)
        advanceTimeBy(60_000)
        assertEquals(1, f.dialer.dials.size, "no reconnection")
        connection.wakeUp()
        runCurrent()
        assertEquals(1, f.dialer.dials.size, "waking up does not retry it either")
        connection.connect()
        runCurrent()
        assertEquals(2, f.dialer.dials.size, "the user's «Connect» does")
        connection.close()
    }

    @Test
    fun `several hosts at once, each with its own connection`() = runTest {
        val a = pairedEngine(id = "a", pin = "0a".repeat(32), localHost = "host-a")
        val b = pairedEngine(id = "b", pin = "0b".repeat(32), localHost = "host-b")
        val f = Fixture(this, listOf(a, b))
        f.dialer.hosts += mapOf("host-a" to Host.Engine, "host-b" to Host.Engine)
        val connections = f.connections()
        connections.start()
        runCurrent()
        val ca = connections["a"]!!
        val cb = connections["b"]!!
        ca.state.first { it is ConnectionState.Connected }
        cb.state.first { it is ConnectionState.Connected }
        val sessionB = cb.session.value

        // a drops: b stays connected on the same session.
        f.dialer.pipes.first { !it.isClosed }.close()
        runCurrent()
        assertIs<ConnectionState.Connected>(cb.state.value)
        assertSame(sessionB, cb.session.value)

        // Unpairing a leaves b alone.
        assertTrue(connections.unpair("a"))
        runCurrent()
        assertEquals(listOf("b"), connections.connections.value.keys.toList())
        assertIs<ConnectionState.Disconnected>(ca.state.value)
        assertIs<ConnectionState.Connected>(cb.state.value)
        assertSame(sessionB, cb.session.value)

        // A host paired later gets its connection.
        f.dialer.hosts["host-c"] = Host.Engine
        f.registry.upsert(pairedEngine(id = "c", pin = "0c".repeat(32), localHost = "host-c"))
        runCurrent()
        connections["c"]!!.state.first { it is ConnectionState.Connected }
        connections.stop()
    }

    @Test
    fun `the user's unpair tells the host, whose revocation is not taken for it forgetting us`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan")))
        val connections = f.connectedHosts()
        val removed = mutableListOf<EngineRemoved>()
        backgroundScope.launch { f.registry.removed.collect { removed += it } }
        val pipe = f.dialer.pipes.single()
        launch {
            var rpc = assertIs<Rpc>(pipe.receive().message)
            // What the connection asks for on its own when it opens.
            while (rpc.method in setOf(RpcMethods.LocalNetworkStatus.name, RpcMethods.RemoteStatus.name)) {
                rpc = assertIs<Rpc>(pipe.receive().message)
            }
            assertEquals(RpcMethods.DeviceUnpair.name, rpc.method)
            pipe.send(RpcResult(id = rpc.id, result = emptyMap()))
            pipe.send(Close(CloseCode.Revoked, "device revoked"))
        }
        assertTrue(connections.unpairTellingHost("engine-1"))
        runCurrent()
        assertEquals(listOf<ConnectionError?>(null), removed.map { it.reason }, "unpaired by the user")
        assertEquals(1, f.dialer.dials.size, "no reconnection")
    }

    @Test
    fun `a revocation that arrives while the host is being told does not unpair it for the host`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan")))
        val connection = f.connected()
        connection.leave {
            f.dialer.pipes.single().send(Close(CloseCode.Revoked, "device revoked"))
            runCurrent() // The connection's loop reads the close before the user's unpair goes on.
        }
        assertEquals(1, f.registry.engines.value.size, "the user's unpair removes it, not the loop")
        assertIs<ConnectionState.Disconnected>(connection.state.value)
        advanceTimeBy(60_000)
        assertEquals(1, f.dialer.dials.size, "no reconnection")
    }

    @Test
    fun `nothing connects the host again while it is being told`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan")))
        val connection = f.connected()
        connection.leave {
            connection.connect()
            runCurrent()
        }
        assertEquals(1, f.dialer.dials.size)
        assertIs<ConnectionState.Disconnected>(connection.state.value)
    }

    @Test
    fun `a host that does not take the unpair in time is unpaired here anyway`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan")))
        val connections = f.connectedHosts()
        val start = currentTime
        assertTrue(connections.unpairTellingHost("engine-1"))
        assertEquals(EngineConnections.UNPAIR_NOTICE_MS, currentTime - start)
        assertTrue(f.registry.engines.value.isEmpty())
        assertTrue(f.dialer.pipes.single().isClosed)
    }

    @Test
    fun `the user's unpair completes when its caller is cancelled`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan")))
        val connections = f.connectedHosts()
        val caller = launch { connections.unpairTellingHost("engine-1") }
        runCurrent()
        caller.cancel() // The user left the screen while the host was being told.
        advanceTimeBy(EngineConnections.UNPAIR_NOTICE_MS + 1)
        assertTrue(f.registry.engines.value.isEmpty())
        assertTrue(f.dialer.pipes.single().isClosed)
    }

    @Test
    fun `a network change wakes the hosts waiting to retry`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan")))
        val connections = f.connections()
        connections.start()
        runCurrent()
        assertIs<ConnectionState.Unreachable>(connections["engine-1"]!!.state.value)
        assertEquals(1, f.dialer.dials.size)
        f.dialer.hosts["lan"] = Host.Engine
        f.network.value = NetworkKind.Cellular
        runCurrent()
        assertEquals(2, f.dialer.dials.size)
        assertIs<ConnectionState.Connected>(connections["engine-1"]!!.state.value)
        connections.stop()
    }

    // --- Several engines at once -------------------------------------------------------------------

    private fun threeEngines(f: (List<PairedEngine>) -> Fixture): Fixture {
        val a = pairedEngine(id = "a", pin = "0a".repeat(32), localHost = "host-a").copy(lastConnectedAt = 300)
        val b = pairedEngine(id = "b", pin = "0b".repeat(32), localHost = "host-b").copy(lastConnectedAt = 200)
        val c = pairedEngine(id = "c", pin = "0c".repeat(32), localHost = "host-c").copy(lastConnectedAt = 100)
        return f(listOf(a, b, c)).also { fx -> fx.engines.forEach { fx.dialer.hosts[it.localHost!!] = Host.Engine } }
    }

    @Test
    fun `a refusal survives hiding and stale retries but not replacement of that pairing`() = runTest {
        val f = threeEngines { Fixture(this, it) }
        f.dialer.hosts["host-b"] = Host.Older
        val connections = f.connections()
        connections.start()
        runCurrent()
        val a = connections["a"]!!
        val b = connections["b"]!!
        val failed = assertIs<ConnectionNotice.Failed>(b.presentation.notice.value)
        assertEquals("update_engine", failed.reason.key)
        f.registry.allowSeveral(false)
        runCurrent()
        assertNull(connections["b"])
        f.registry.allowSeveral(true)
        runCurrent()
        connections.returnedToForeground()
        runCurrent()
        assertEquals(failed, connections["b"]!!.presentation.notice.value)
        f.dialer.hosts["host-b"] = Host.Engine
        f.registry.upsert(f.registry.get("b")!!.copy(deviceId = "new"))
        runCurrent()
        b.networkChanged()
        runCurrent()
        assertEquals(ConnectionNotice.Connected, connections["b"]!!.presentation.notice.value)
        assertEquals(ConnectionNotice.Connected, a.presentation.notice.value)
        connections.stop()
    }

    private fun EngineConnections.running(): Set<String> = connections.value.filterValues { it.isRunning }.keys

    @Test
    fun `without several engines only the first paired connects, and the others come and go without touching it`() = runTest {
        val f = threeEngines { Fixture(this, it, several = false) }
        val connections = f.connections()
        connections.start()
        runCurrent()
        assertEquals(EngineReach.Shown, connections.reach("a").first())
        assertEquals(EngineReach.Hidden, connections.reach("b").first())
        assertEquals(EngineReach.Unpaired, connections.reach("x").first())
        assertEquals(setOf("a"), connections.connections.value.keys)
        val first = connections["a"]!!
        first.state.first { it is ConnectionState.Connected }
        val session = first.session.value

        // Pro: the others open, the first is the same connection on the same session.
        f.registry.allowSeveral(true)
        runCurrent()
        assertEquals(setOf("a", "b", "c"), connections.running())
        listOf("b", "c").forEach { connections[it]!!.state.first { s -> s is ConnectionState.Connected } }
        assertSame(first, connections["a"])
        assertSame(session, first.session.value)

        // No Pro again: the others close and stay paired; the first is never touched.
        val hidden = listOf(connections["b"]!!, connections["c"]!!)
        f.registry.allowSeveral(false)
        runCurrent()
        assertEquals(setOf("a"), connections.connections.value.keys)
        hidden.forEach { assertIs<ConnectionState.Disconnected>(it.state.value) }
        assertEquals(3, f.registry.engines.value.size)
        assertSame(first, connections["a"])
        assertIs<ConnectionState.Connected>(first.state.value)
        assertSame(session, first.session.value)
        connections.stop()
    }

    @Test
    fun `every paired engine stays connected`() = runTest {
        val f = threeEngines { Fixture(this, it) }
        val connections = f.connections()
        connections.start()
        runCurrent()
        assertEquals(setOf("a", "b", "c"), connections.running())
        listOf("a", "b", "c").forEach { connections[it]!!.state.first { s -> s is ConnectionState.Connected } }
        connections.stop()
    }

    @Test
    fun `Disconnect turns one engine off and Connect brings it back, the others untouched`() = runTest {
        val f = threeEngines { Fixture(this, it) }
        val connections = f.connections()
        connections.start()
        runCurrent()
        connections.disconnect("b")
        runCurrent()
        assertEquals(setOf("a", "c"), connections.running())
        assertEquals(ConnectionNotice.Disconnected, connections["b"]!!.presentation.notice.value)
        assertIs<ConnectionState.Disconnected>(connections["b"]!!.state.value)

        connections.connect("b")
        connections["b"]!!.state.first { it is ConnectionState.Connected }
        assertEquals(setOf("a", "b", "c"), connections.running())
        connections.stop()
    }

    @Test
    fun `Retry on an engine out of reach tries it alone`() = runTest {
        val f = threeEngines { Fixture(this, it.take(2)) }
        f.dialer.hosts["host-b"] = Host.Fails(ConnectionError.Unreachable(IOException("no route")))
        val connections = f.connections()
        connections.start()
        runCurrent()
        assertIs<ConnectionState.Unreachable>(connections["b"]!!.state.first { it is ConnectionState.Unreachable })

        f.dialer.hosts["host-b"] = Host.Engine
        connections.connect("b")
        connections["b"]!!.state.first { it is ConnectionState.Connected }
        assertEquals(setOf("a", "b"), connections.running())
        assertIs<ConnectionState.Connected>(connections["a"]!!.state.value)
        connections.stop()
    }

    @Test
    fun `Retry on an engine stopped by hand or incompatible tries it again`() = runTest {
        val f = threeEngines { Fixture(this, it.take(2)) }
        f.dialer.hosts["host-b"] = Host.Older
        val connections = f.connections()
        connections.start()
        runCurrent()
        connections["b"]!!.state.first { it is ConnectionState.Incompatible }

        // Updated, b answers as KoeWire: Retry leaves the incompatible state.
        f.dialer.hosts["host-b"] = Host.Engine
        connections.connect("b")
        connections["b"]!!.state.first { it is ConnectionState.Connected }

        // Disconnected by hand, Retry connects it again.
        connections.disconnect("b")
        runCurrent()
        assertIs<ConnectionState.Disconnected>(connections["b"]!!.state.value)
        connections.connect("b")
        connections["b"]!!.state.first { it is ConnectionState.Connected }
        assertEquals(setOf("a", "b"), connections.running())
        connections.stop()
    }

    @Test
    fun `unpairing one engine keeps the others connected`() = runTest {
        val f = threeEngines { Fixture(this, it) }
        val connections = f.connections()
        connections.start()
        runCurrent()
        assertTrue(connections.unpair("a"))
        runCurrent()
        assertEquals(setOf("b", "c"), connections.connections.value.keys)
        assertEquals(setOf("b", "c"), connections.running())
        connections.stop()
    }

    @Test
    fun `the tunnel dialer opens only on the open session with localhost_tunnel, by its way`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan", port = 9000)))
        val ways = CopyOnWriteArrayList<TunnelWay>()
        val opener = TunnelSocketOpener { way, _ ->
            ways += way
            throw TunnelException.Unreachable()
        }
        f.dialer.hosts["lan"] = Host.Engine
        f.dialer.capabilities = listOf(Capability.LocalhostTunnel)
        val connection = f.connection(tunnelSockets = opener)
        assertFalse(connection.tunnels.isReady)
        connection.connect()
        connection.state.first { it is ConnectionState.Connected }
        assertTrue(connection.tunnels.isReady)
        assertIs<TunnelException.Unreachable>(runCatching { connection.tunnels.open(5173) }.exceptionOrNull())
        val way = ways.single()
        assertEquals(ConnectionRoute.Host("lan"), way.route)
        assertEquals(9000, way.port)
        assertNull(way.tailcat)

        // The host drops the connection: no tunnel until the next one is open.
        f.dialer.hosts["lan"] = Host.Silent
        f.dialer.pipes.single().close()
        runCurrent()
        assertFalse(connection.tunnels.isReady)
        assertIs<TunnelException.NotConnected>(runCatching { connection.tunnels.open(5173) }.exceptionOrNull())
        connection.close()
    }

    @Test
    fun `an engine without localhost_tunnel gets no tunnel, and a closed connection none either`() = runTest {
        val f = Fixture(this, listOf(pairedEngine(localHost = "lan")))
        val connection = f.connected()
        assertFalse(connection.tunnels.isReady)
        assertIs<TunnelException.Unsupported>(runCatching { connection.tunnels.open(5173) }.exceptionOrNull())
        connection.close()
        assertIs<TunnelException.NotConnected>(runCatching { connection.tunnels.open(5173) }.exceptionOrNull())
    }
}
