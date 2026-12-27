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
import ai.koecode.connection.testing.FramePipe
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.SoftwareSecretCipher
import ai.koecode.connection.testing.pairedEngine
import ai.koecode.connection.testing.tailcatAddress
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.transport.Endpoint
import ai.koecode.koewire.Capability
import ai.koecode.koewire.DirectAddress
import ai.koecode.koewire.DirectAddressKind
import ai.koecode.koewire.LocalNetworkChanged
import ai.koecode.koewire.LocalNetworkStatus
import ai.koecode.koewire.Relay
import ai.koecode.koewire.RelayKind
import ai.koecode.koewire.RemoteStatus
import ai.koecode.koewire.TcpState
import ai.koecode.koewire.TcpStatus
import ai.koecode.koewire.Close
import ai.koecode.koewire.CloseCode
import ai.koecode.koewire.RemoteChanged
import ai.koecode.koewire.RemoteState
import ai.koecode.koewire.Rpc
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcResult
import ai.koecode.koewire.KoeValue
import java.io.IOException
import java.nio.file.Files
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.async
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

/**
 * A paired engine's Tailcat route on its connection, with engines in memory and virtual time: it dials
 * through the tunnel when the hosts do not answer, registers its node key through a host once remote access runs, follows the
 * engine's address, keeps one key, and a tunnel failure is only «unreachable».
 */
class TailcatRouteTest {
    private class Dialer(private val scope: CoroutineScope, private val now: () -> Long) : EngineDialer {
        /** Whether the LAN answers (as an engine) or stays silent. */
        var lanAnswers = false
        var lastSeq = 0L
        var tunnelError: ConnectionError? = null
        var capabilities: List<Capability> = emptyList()
        val tailcatRoutes = CopyOnWriteArrayList<TailcatRoute>()
        val endpoints = CopyOnWriteArrayList<Pair<String, Int>>()
        val dials = CopyOnWriteArrayList<Pair<String, Long>>()
        val pipes = CopyOnWriteArrayList<FramePipe>()

        override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy): DialedChannel {
            endpoints += endpoint.host to endpoint.port
            dials += endpoint.host to now()
            if (!lanAnswers) awaitCancellation()
            return engine()
        }

        override suspend fun dialTailcat(route: TailcatRoute, port: Int, trust: ServerTrustPolicy): DialedChannel {
            dials += Endpoint.TAILCAT_HOST to now()
            tailcatRoutes += route
            tunnelError?.let { throw it }
            return engine()
        }

        private fun engine(): DialedChannel {
            val pipe = FramePipe().also { pipes += it }
            scope.launch {
                val peer = ai.koecode.connection.koewire.ENGINE.copy(engineId = "engine-1")
                pipe.send(authStatus().copy(engine = peer))
                pipe.acceptHello(welcome(engine = peer, capabilities = capabilities, lastSeq = lastSeq))
            }
            return DialedChannel(pipe.client, null)
        }
    }

    private class Fixture(val scope: TestScope, engine: PairedEngine, val store: PairedEngineStore = InMemoryPairedEngineStore(listOf(engine))) {
        val registry = EngineRegistry(
            store,
            InMemoryIdentityStore().also { it.getOrCreate() },
            io = UnconfinedTestDispatcher(scope.testScheduler),
        )
        val network = MutableStateFlow(NetworkKind.Wifi)
        val dialer = Dialer(scope.backgroundScope) { scope.currentTime }
        val connection = EngineConnection(
            engineId = engine.id,
            registry = registry,
            dialer = dialer,
            opener = ProtocolOpener(),
            client = { CLIENT.copy(capabilities = dialer.capabilities) },
            network = network,
            parentScope = scope.backgroundScope,
            timeouts = ProtocolTimeouts(handshakeMs = 5_000),
            wallClock = { 42 },
            clock = { scope.currentTime },
            sessionContext = UnconfinedTestDispatcher(scope.testScheduler),
        )

        suspend fun connected(): ConnectionState.Connected {
            connection.connect()
            return connection.state.first { it is ConnectionState.Connected } as ConnectionState.Connected
        }

        /** The engine's side of what every connection asks for first: `remote.status` answered with [remote]. */
        suspend fun answerStatus(remote: RemoteStatus = RUNNING) {
            scope.runCurrent()
            val pipe = dialer.pipes.last()
            pipe.request("local_network.status")
            pipe.send(RpcResult(pipe.request("remote.status").id, result = mapOf("status" to remote.toValue())))
            scope.runCurrent()
        }

        /** The engine's side: the next `remote.tailcat`, answered with [address]; returns its node key. */
        suspend fun answerRegistration(address: String): String {
            val pipe = dialer.pipes.last()
            val rpc = assertIs<Rpc>(pipe.receive().message)
            assertEquals(RpcMethods.RemoteTailcat.name, rpc.method)
            pipe.send(RpcResult(id = rpc.id, result = mapOf("address" to KoeValue.Str(address))))
            scope.runCurrent()
            return (rpc.params!!["node_key"] as KoeValue.Str).value
        }
    }

    @Test
    fun settingsShareTheReaderAndKeepConfirmedValuesWhenTheCallerIsClosed() = runTest {
        val f = Fixture(this, pairedEngine())
        f.dialer.lanAnswers = true
        f.connected()
        runCurrent()
        val settings = f.connection.presentation.settings
        fun snapshot() = settings.state.value
        val pipe = f.dialer.pipes.single()
        val local = pipe.request("local_network.status")
        val remote = pipe.request("remote.status")
        val direct = LocalNetworkStatus(true, TcpStatus(TcpState.Listening), emptyList(), "saved.example")
        val none = Relay(RelayKind.None)
        val off = RemoteStatus(true, RemoteState.Off, forwardNodeKey = "test", relay = none)
        pipe.send(LocalNetworkChanged(direct), seq = 1)
        pipe.send(RpcResult(local.id, result = mapOf("status" to direct.copy(enabled = false).toValue())))
        pipe.send(RpcResult(remote.id, result = mapOf("status" to off.toValue())))
        runCurrent()
        assertEquals(direct, snapshot().direct)
        val disable = ConnectionEdit.Direct(false)
        assertTrue(snapshot().localOnly(disable))
        val select = ConnectionEdit.Select(Relay(RelayKind.Own, "https://relay.example"))
        val before = snapshot()
        val rejected = async { settings.apply(before, select) }
        runCurrent()
        settings.apply(before, disable)
        val request = pipe.request("remote.set")
        assertEquals(setOf("relay"), request.params!!.keys)
        assertNull(pipe.poll())
        pipe.send(RpcResult(request.id, error = RpcError(RpcErrorCode.InvalidParams, "invalid")))
        rejected.await()
        assertEquals(SettingsResult.InvalidUrl, snapshot().result)
        assertEquals(none, snapshot().tunnel?.relay)
        val invalid = async { settings.apply(snapshot(), ConnectionEdit.Address("bad host")) }
        runCurrent()
        val address = pipe.request("local_network.set")
        assertEquals(setOf("additional_address"), address.params!!.keys)
        pipe.send(RpcResult(address.id, error = RpcError(RpcErrorCode.InvalidParams, "invalid")))
        invalid.await()
        assertEquals(SettingsResult.InvalidAddress, snapshot().result)
        assertEquals("saved.example", snapshot().direct?.additionalAddress)
        val accepted = async { settings.apply(snapshot(), select) }
        runCurrent()
        val own = pipe.request("remote.set")
        val starting = off.copy(state = RemoteState.Starting, relay = select.relay)
        pipe.send(RpcResult(own.id, result = mapOf("status" to starting.toValue())))
        accepted.await()
        assertEquals(select.relay, snapshot().tunnel?.relay)
        assertEquals(true, snapshot().tunnel?.enabled)
        assertEquals(RemoteState.Starting, snapshot().tunnel?.state)
        pipe.send(RemoteChanged(true, RemoteState.Off, relay = none, relayFixed = true), seq = 2)
        runCurrent()
        assertTrue(!snapshot().allows(select))
        val rotate = async { settings.apply(snapshot(), ConnectionEdit.Rotate) }
        runCurrent()
        val rotation = pipe.request("remote.rotate")
        pipe.send(RpcResult(rotation.id, result = mapOf("status" to off.toValue())))
        rotate.await()
        assertEquals(SettingsResult.Rotated, snapshot().result)
        val close = async { settings.apply(snapshot(), disable) }
        runCurrent()
        val set = pipe.request("local_network.set")
        assertEquals(setOf("enabled"), set.params!!.keys)
        val stopped = direct.copy(enabled = false, tcp = TcpStatus(TcpState.Off))
        pipe.send(RpcResult(set.id, result = mapOf("status" to stopped.toValue())))
        pipe.close()
        close.await()
        runCurrent()
        assertEquals(stopped, snapshot().direct)
        assertTrue(snapshot().localOnly() && !snapshot().editable)
        assertNull(snapshot().result)
    }

    @Test
    fun unauthorizedDoesNotChangeThePreference() = runTest {
        val f = Fixture(this, pairedEngine())
        f.dialer.lanAnswers = true
        f.connected()
        runCurrent()
        val settings = f.connection.presentation.settings
        val pipe = f.dialer.pipes.single()
        val direct = LocalNetworkStatus(true, TcpStatus(TcpState.Listening))
        val off = RemoteStatus(false, RemoteState.Off, forwardNodeKey = "test", relay = Relay(RelayKind.Koecode))
        pipe.send(RpcResult(pipe.request("local_network.status").id, result = mapOf("status" to direct.toValue())))
        pipe.send(RpcResult(pipe.request("remote.status").id, result = mapOf("status" to off.toValue())))
        runCurrent()
        val edit = async { settings.apply(settings.state.value, ConnectionEdit.Remote(true)) }
        runCurrent()
        val set = pipe.request("remote.set")
        assertEquals(setOf("enabled"), set.params!!.keys)
        pipe.send(RpcResult(set.id, error = RpcError(RpcErrorCode.Unauthorized, "denied")))
        edit.await()
        assertEquals(SettingsResult.Denied, settings.state.value.result)
        assertEquals(false, settings.state.value.tunnel?.enabled)
        assertTrue(!settings.state.value.editable)
    }

    @Test
    fun learnsOnlyTheWinnerAndDialsThePersistedSnapshot() = runTest {
        val first = pairedEngine()
        val second = pairedEngine(id = "engine-2", pin = "cd".repeat(32))
        val f = Fixture(this, first, InMemoryPairedEngineStore(listOf(first, second)))
        f.dialer.lanAnswers = true
        val connections = EngineConnections(f.registry, f.network, backgroundScope) { f.connection }
        connections.start()
        runCurrent()
        val pipe = f.dialer.pipes.single()
        val initial = pipe.request("local_network.status")
        pipe.request("remote.status")
        val local = DirectAddress(DirectAddressKind.LocalName, "desk.local", 9001)
        val extra = DirectAddress(DirectAddressKind.Additional, "desk.local", 9002)
        val status = LocalNetworkStatus(true, TcpStatus(TcpState.Listening), listOf(local, extra))
        pipe.send(RpcResult(initial.id, result = mapOf("status" to status.toValue())))
        runCurrent()
        fun rows() = f.registry.get(first.id)!!.routes.rows
        assertEquals(listOf(local.kind, extra.kind), rows().map { it.kind })
        val session = f.connection.session.value!!
        val setter = async { session.call("local_network.set", mapOf("enabled" to KoeValue.Bool(true))) }
        runCurrent()
        val set = pipe.request("local_network.set")
        pipe.send(RpcResult(set.id, result = mapOf("status" to status.copy(addresses = emptyList()).toValue())))
        setter.await()
        runCurrent()
        assertTrue(rows().isEmpty())
        val ip = DirectAddress(DirectAddressKind.Ip, "192.0.2.1", 9003)
        pipe.send(LocalNetworkChanged(status.copy(addresses = listOf(ip, extra, ip))), seq = 1)
        pipe.send(LocalNetworkChanged(status.copy(addresses = null)), seq = 2)
        pipe.send(LocalNetworkChanged(status.copy(addresses = listOf(local, ip.copy(port = 0)))), seq = 3)
        runCurrent()
        assertEquals(listOf(ip.kind, extra.kind, ip.kind), rows().map { it.kind })
        f.registry.setRemoteHost(first.id, "app.example", 9004)
        runCurrent()
        assertEquals(second, f.registry.get(second.id))
        assertTrue(session === f.connection.session.value)
        assertEquals(1, f.dialer.pipes.size)
        connections.stop()
        val reopened = Fixture(this, first, f.store)
        reopened.connection.connect()
        advanceTimeBy(800)
        assertEquals(listOf("192.0.2.1" to 9003, "desk.local" to 9002, "app.example" to 9004), reopened.dialer.endpoints)
    }

    @Test
    fun legacyFileSurvivesMissingStatusAndPromotesOnceDespiteLateReads() = runTest {
        val dir = Files.createTempDirectory("routes").toFile()
        try {
            val file = dir.resolve(JsonFilePairedEngineStore.FILE_NAME)
            val cipher = SoftwareSecretCipher()
            val engine = pairedEngine()
            file.writeText("""{"version":1,"engines":[{"id":"engine-1","name":"A","deviceId":"device-1",
                "spkiPin":"${engine.spkiPin}","port":7711,"localHost":"old.local","remoteHost":"mine.example","addedAt":1}]}""")
            fun open() = Fixture(this, engine, JsonFilePairedEngineStore(file, cipher)).also {
                it.dialer.lanAnswers = true
                    }
            val missing = LocalNetworkStatus(true, TcpStatus(TcpState.Listening))
            val old = missing.copy(addresses = listOf(DirectAddress(DirectAddressKind.ShortName, "old", 8765)))
            val first = open()
            first.dialer.lastSeq = 1
            first.connected()
            runCurrent()
            val pipe = first.dialer.pipes.single()
            val read = pipe.request("local_network.status")
            // History up to welcome.last_seq must not consume the one-time promotion.
            pipe.send(LocalNetworkChanged(old), seq = 1)
            pipe.send(RpcResult(read.id, result = mapOf("status" to missing.toValue())))
            runCurrent()
            first.connection.disconnect()
            val second = open()
            assertEquals(RouteSource.Legacy, second.registry.get(engine.id)!!.routes.source)
            second.connected()
            runCurrent()
            val next = second.dialer.pipes.single()
            val initial = next.request("local_network.status")
            next.send(LocalNetworkChanged(missing.copy(addresses = emptyList())), seq = 1)
            next.send(RpcResult(initial.id, result = mapOf("status" to old.toValue())))
            runCurrent()
            second.connection.disconnect()
            val third = open()
            assertEquals(DirectRoute("mine.example", 7711), third.registry.get(engine.id)!!.routes.additional)
            third.connected()
            runCurrent()
            assertEquals(listOf("mine.example" to 7711), third.dialer.endpoints)
            val last = third.dialer.pipes.single()
            val delayed = last.request("local_network.status")
            last.request("remote.status")
            val recent = async { third.connection.session.value!!.call("local_network.status") }
            runCurrent()
            val request = last.request("local_network.status")
            last.send(RpcResult(request.id, result = mapOf("status" to missing.copy(addresses = emptyList()).toValue())))
            recent.await()
            last.send(RpcResult(delayed.id, result = mapOf("status" to old.toValue())))
            runCurrent()
            assertTrue(third.registry.get(engine.id)!!.routes.rows.isEmpty())
            third.connection.disconnect()
        } finally {
            dir.deleteRecursively()
        }
    }

    @Test
    fun retiredWinnerCannotCommitQueuedEvents() = runTest {
        val engine = pairedEngine()
        val f = Fixture(this, engine)
        f.dialer.lanAnswers = true
        f.connected()
        runCurrent()
        val empty = LocalNetworkChanged(LocalNetworkStatus(false, TcpStatus(TcpState.Off), emptyList()))
        f.dialer.pipes.single().send(empty, seq = 1)
        f.connection.networkChanged()
        runCurrent()
        assertEquals(engine.routes, f.registry.get(engine.id)!!.routes)
    }

    @Test
    fun cleanShutdownKeepsTheConfiguredTunnelForTheNextRound() = runTest {
        val address = tailcatAddress()
        val engine = pairedEngine(localHost = null, remote = RemoteRoute(address, null))
        val f = Fixture(this, engine)
        f.connected()
        runCurrent()
        val pipe = f.dialer.pipes.single()
        pipe.request("local_network.status")
        pipe.request("remote.status")
        pipe.send(RemoteChanged(true, RemoteState.Off, relay = Relay(RelayKind.Own)), seq = 1)
        pipe.close()
        runCurrent()
        f.connection.disconnect()

        val reopened = Fixture(this, engine, f.store)
        assertTrue(reopened.registry.get(engine.id)?.tailcat == address)
        reopened.connection.connect()
        advanceTimeBy(800)
        assertTrue(reopened.dialer.tailcatRoutes.single().tailcat == address)
    }

    @Test
    fun savesStartingReplacementBeforeCloseAndRefreshesRunning() = runTest {
        val f = Fixture(this, pairedEngine(localHost = null, remote = RemoteRoute(tailcatAddress(), null)))
        f.dialer.capabilities = listOf(Capability.LocalhostTunnel)
        f.connected()
        runCurrent()
        val pipe = f.dialer.pipes.single()
        val running = RUNNING
        f.answerStatus(running)
        f.answerRegistration(f.registry.get("engine-1")!!.tailcat!!)
        val session = f.connection.session.value!!
        val setter = async { session.call("remote.set", mapOf("enabled" to KoeValue.Bool(true))) }
        runCurrent()
        val set = pipe.request("remote.set")
        val replacement = tailcatAddress()
        val starting = running.copy(state = RemoteState.Starting, address = replacement)
        pipe.send(RpcResult(set.id, result = mapOf("status" to starting.toValue())))
        pipe.close()
        setter.await()
        runCurrent()
        assertTrue(replacement == f.registry.get("engine-1")!!.tailcat)
        advanceTimeBy(1000)
        assertTrue(replacement == f.dialer.tailcatRoutes.last().tailcat)
        val next = f.dialer.pipes.last()
        next.request("local_network.status")
        val read = next.request("remote.status")
        next.send(RemoteChanged(true, RemoteState.Running), seq = 1)
        runCurrent()
        assertTrue(f.connection.tunnels.isReady)
        val refreshed = tailcatAddress()
        f.answerRegistration(refreshed)
        next.send(RpcResult(read.id, result = mapOf("status" to running.copy(enabled = false, state = RemoteState.Off).toValue())))
        runCurrent()
        assertTrue(refreshed == f.registry.get("engine-1")!!.tailcat)
        assertTrue(!f.connection.tunnels.isReady)
        assertIs<ConnectionState.Connected>(f.connection.state.value)
        assertEquals(2, f.dialer.pipes.size)
        next.send(RemoteChanged(true, RemoteState.Running), seq = 2)
        runCurrent()
        val late = next.request("remote.tailcat")
        next.send(RemoteChanged(true, RemoteState.Off, relay = Relay(RelayKind.None)), seq = 3)
        next.send(RpcResult(late.id, result = mapOf("address" to KoeValue.Str(refreshed))))
        runCurrent()
        assertTrue(f.registry.get("engine-1")!!.tailcat == null)
        assertNotNull(f.registry.get("engine-1")!!.remote?.nodeKey)
    }

    @Test
    fun connectsThroughTheTunnelWhenTheLanDoesNotAnswer() = runTest {
        val f = Fixture(this, pairedEngine(remote = RemoteRoute(tailcatAddress(), null)))
        val state = f.connected()
        assertEquals(ConnectionRoute.Tailcat, state.route)
        val tailcatAt = f.dialer.dials.first { it.first == Endpoint.TAILCAT_HOST }.second
        assertTrue(tailcatAt <= 500, "Tailcat started at $tailcatAt ms")
    }

    @Test
    fun throughTheLanItRegistersItsNodeKeyAndStoresTheAddress() = runTest {
        val f = Fixture(this, pairedEngine())
        f.dialer.lanAnswers = true
        assertEquals(ConnectionRoute.Host("192.168.1.10"), f.connected().route)
        f.answerStatus()
        val address = tailcatAddress()
        val sent = f.answerRegistration(address)
        val stored = f.registry.get("engine-1")!!
        assertEquals(address, stored.tailcat)
        assertEquals(stored.remote!!.nodeKey!!.publicKey.toString(), sent)
        assertTrue(sent.matches(Regex("nodekey:[0-9a-f]{64}")))
        assertEquals(1, f.dialer.dials.size, "learning the route does not drop the open connection")
        assertIs<ConnectionState.Connected>(f.connection.state.value)
    }

    @Test
    fun remoteAccessTurnedOffClearsTheAddress() = runTest {
        val f = Fixture(this, pairedEngine(remote = RemoteRoute(tailcatAddress(), null)))
        f.dialer.lanAnswers = true
        f.connected()
        f.answerStatus(RUNNING.copy(enabled = false, state = RemoteState.Off))
        assertTrue(f.registry.get("engine-1")!!.tailcat == null)
    }

    @Test
    fun anAddressPushedByTheEngineIsApplied() = runTest {
        val f = Fixture(this, pairedEngine())
        f.dialer.lanAnswers = true
        f.connected()
        f.answerStatus()
        f.answerRegistration(tailcatAddress())
        val pipe = f.dialer.pipes.last()
        // Rotated: the engine says it runs again, the app asks for the new address.
        pipe.send(RemoteChanged(enabled = true, state = RemoteState.Running), seq = 1)
        runCurrent()
        val rotated = tailcatAddress()
        f.answerRegistration(rotated)
        assertEquals(rotated, f.registry.get("engine-1")!!.tailcat)
        // Turned off: the address goes, the key stays for later.
        pipe.send(RemoteChanged(enabled = false, state = RemoteState.Off), seq = 2)
        runCurrent()
        val engine = f.registry.get("engine-1")!!
        assertNull(engine.tailcat)
        assertNotNull(engine.remote?.nodeKey)
    }

    @Test
    fun twentyReconnectionsUseOneNodeKey() = runTest {
        val f = Fixture(this, pairedEngine(remote = RemoteRoute(tailcatAddress(), null)))
        f.connected()
        repeat(19) { i ->
            // The connection drops (network changes, background and back): it dials the tunnel again.
            f.dialer.pipes.last().close()
            f.connection.wakeUp()
            runCurrent()
            advanceTimeBy(60_000)
            f.connection.state.first { it is ConnectionState.Connected }
            assertEquals(i + 2, f.dialer.tailcatRoutes.size)
        }
        assertEquals(20, f.dialer.tailcatRoutes.size)
        val keys = f.dialer.tailcatRoutes.map { it.nodeKey }.toSet()
        assertEquals(1, keys.size, "one node key for every attempt")
        assertEquals(keys.single(), f.registry.get("engine-1")!!.remote!!.nodeKey)
    }

    @Test
    fun aTunnelFailureIsUnreachableAndNeverUnpairs() = runTest {
        val f = Fixture(this, pairedEngine(localHost = null, remoteHost = null, remote = RemoteRoute(tailcatAddress(), null)))
        f.dialer.tunnelError = ConnectionError.Unreachable(IOException("relay down"))
        f.connection.connect()
        val state = f.connection.state.first { it is ConnectionState.Unreachable } as ConnectionState.Unreachable
        assertIs<ConnectionError.Unreachable>(state.error)
        assertTrue(state.retryInMs > 0, "the usual backoff")
        advanceTimeBy(10 * 60_000)
        assertNotNull(f.registry.get("engine-1"), "never unpaired")
        val times = f.dialer.dials.filter { it.first == Endpoint.TAILCAT_HOST }.map { it.second }
        assertTrue(times.size >= 2, "retried")
        assertTrue(times.zipWithNext().all { (a, b) -> b - a >= 500 }, "with the backoff, not in a loop: $times")
        assertEquals(1, f.dialer.tailcatRoutes.map { it.nodeKey }.toSet().size)
        f.connection.disconnect()
    }

    @Test
    fun revokedThroughTheTunnelUnpairsAndDropsTheRoute() = runTest {
        val f = Fixture(this, pairedEngine(remote = RemoteRoute(tailcatAddress(), null)))
        val removed = CopyOnWriteArrayList<EngineRemoved>()
        backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) { f.registry.removed.collect { removed += it } }
        f.connected()
        f.dialer.pipes.last().send(Close(CloseCode.Revoked, "device revoked"))
        runCurrent()
        assertNull(f.registry.get("engine-1"))
        assertNull(removed.single().engine.remote, "no Tailcat address or node key leaves the registry")
    }

    @Test
    fun noNetworkNoTunnel() = runTest {
        val f = Fixture(this, pairedEngine(remote = RemoteRoute(tailcatAddress(), null)))
        f.network.value = NetworkKind.None
        f.connection.connect()
        runCurrent()
        advanceTimeBy(30_000)
        assertTrue(f.dialer.tailcatRoutes.isEmpty())
        f.connection.disconnect()
    }

    @Test
    fun pinPairingNeverGoesThroughTailcat() = runTest {
        val f = Fixture(this, pairedEngine(remote = RemoteRoute(tailcatAddress(), null)))
        val dialer = object : EngineDialer {
            var tailcatDials = 0
            override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy): DialedChannel =
                throw ConnectionError.Unreachable(IOException("no LAN"))

            override suspend fun dialTailcat(route: TailcatRoute, port: Int, trust: ServerTrustPolicy): DialedChannel {
                tailcatDials++
                throw ConnectionError.Unreachable(IOException("must not be dialled"))
            }
        }
        val pairing = PairingCoordinator(f.registry, dialer, ProtocolOpener(), { CLIENT })
        kotlin.test.assertFailsWith<ConnectionError.Unreachable> { pairing.startPin("192.168.1.10", 8765) }
        assertEquals(0, dialer.tailcatDials)
    }
}

/** Remote access on, with its tunnel up. */
private val RUNNING = RemoteStatus(true, RemoteState.Running, forwardNodeKey = "test")

private fun FramePipe.request(method: String): Rpc =
    assertIs<Rpc>(poll()?.message).also { assertEquals(method, it.method) }
