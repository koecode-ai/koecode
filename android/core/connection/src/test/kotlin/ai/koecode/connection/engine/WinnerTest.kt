// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.*
import ai.koecode.connection.koewire.ENGINE
import ai.koecode.connection.koewire.authStatus
import ai.koecode.connection.koewire.welcome
import ai.koecode.connection.testing.*
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.tls.toHex
import ai.koecode.connection.transport.Endpoint
import ai.koecode.connection.transport.LoopbackTunnel
import ai.koecode.connection.transport.WebSocketTransport
import ai.koecode.koewire.*
import ai.koecode.testing.fixtures.MtlsWebSocketServer
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.test.*
import kotlin.coroutines.Continuation
import kotlin.coroutines.resume
import kotlin.coroutines.suspendCoroutine
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.take
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.test.*
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString

@OptIn(ExperimentalCoroutinesApi::class)
class WinnerTest {
    @Test
    fun retiringTunnelCannotDelayOrCloseItsReplacement() = runTest {
        val io = UnconfinedTestDispatcher(testScheduler)
        val registry = EngineRegistry(
            InMemoryPairedEngineStore(listOf(pairedEngine(id = ENGINE.engineId, localHost = null,
                remote = RemoteRoute(tailcatAddress(), null)))),
            InMemoryIdentityStore().also { it.getOrCreate() }, io = io,
        )
        val pending = mutableListOf<Continuation<DialedChannel>>()
        val leases = mutableListOf<TailcatRoute>()
        val released = mutableListOf<TailcatRoute>()
        val dialer = object : EngineDialer {
            override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy): Nothing = error("Unexpected direct")
            override suspend fun dialTailcat(route: TailcatRoute, port: Int, trust: ServerTrustPolicy): DialedChannel {
                leases += route
                return suspendCoroutine { pending += it }
            }
            override suspend fun releaseTailcat(route: TailcatRoute) { released += route }
        }
        val connection = EngineConnection(
            ENGINE.engineId, registry, dialer, ProtocolOpener(), { CLIENT }, MutableStateFlow(NetworkKind.Wifi),
            backgroundScope, clock = { currentTime }, sessionContext = io,
        )
        connection.connect()
        runCurrent()
        connection.networkChanged()
        runCurrent()
        val current = FramePipe()
        pending[1].resume(DialedChannel(current.client, null))
        current.send(authStatus())
        current.send(welcome(lastSeq = 10))
        runCurrent()
        val session = assertNotNull(connection.session.value)
        val late = FramePipe()
        pending[0].resume(DialedChannel(late.client, null))
        runCurrent()
        assertTrue(late.isClosed)
        assertFalse(current.isClosed)
        assertSame(session, connection.session.value)
        assertEquals(10L, connection.continuity.lastSeq)
        assertNotSame(leases.first(), leases.last())
        assertEquals(listOf(leases.first()), released)
        connection.close()
        runCurrent()
        assertEquals(leases, released)
    }

    @Test
    fun inconsistentWelcomeCannotTakeContinuityOrStopTheNextDirect() = runTest {
        val io = UnconfinedTestDispatcher(testScheduler)
        val registry = EngineRegistry(
            InMemoryPairedEngineStore(listOf(pairedEngine(id = ENGINE.engineId, remoteHost = "second"))),
            InMemoryIdentityStore().also { it.getOrCreate() }, io = io,
        )
        val wrong = FramePipe()
        val good = FramePipe()
        val dialer = EngineDialer { endpoint, _ ->
            DialedChannel(if (endpoint.host == "second") good.client else wrong.client, null)
        }
        val connection = EngineConnection(
            ENGINE.engineId, registry, dialer, ProtocolOpener(), { CLIENT }, MutableStateFlow(NetworkKind.Cellular),
            backgroundScope, clock = { currentTime }, sessionContext = io,
        )
        connection.connect()
        wrong.send(authStatus())
        wrong.send(welcome(lastSeq = 99, engine = ENGINE.copy(engineId = "other")))
        advanceTimeBy(250)
        assertTrue(wrong.isClosed)
        assertEquals(0L, connection.continuity.lastSeq)
        good.send(authStatus())
        good.send(welcome(lastSeq = 8))
        runCurrent()
        assertEquals(8L, connection.continuity.lastSeq)
        assertIs<ConnectionState.Connected>(connection.state.value)
        connection.close()
    }

    @Test
    fun onlyWinnerResumesAndDrainsInOrder() = runTest {
        for (directWins in listOf(true, false)) {
            val io = UnconfinedTestDispatcher(testScheduler)
            val registry = EngineRegistry(
                InMemoryPairedEngineStore(listOf(pairedEngine(id = ENGINE.engineId, remote = RemoteRoute(tailcatAddress(), null)))),
                InMemoryIdentityStore().also { it.getOrCreate() }, io = io,
            )
            val direct = FramePipe()
            val tunnel = FramePipe()
            val dialer = object : EngineDialer {
                override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy) = DialedChannel(direct.client, null)
                override suspend fun dialTailcat(route: TailcatRoute, port: Int, trust: ServerTrustPolicy) =
                    DialedChannel(tunnel.client, null)
            }
            val calls = mutableListOf<String>()
            val connection = EngineConnection(
                ENGINE.engineId, registry, dialer, ProtocolOpener(), { CLIENT }, MutableStateFlow(NetworkKind.Wifi),
                backgroundScope, clock = { currentTime }, sessionContext = io,
                deviceRpc = DeviceRpcResponder { _, method, _ -> calls += method; DeviceAnswer.Unknown },
            )
            val memory = connection.continuity
            memory.resetSeq(3, "run")
            memory.watchChats(ChatWatchParams(sessionIds = listOf("chat")), null)
            connection.connect()
            advanceTimeBy(420)

            suspend fun greet(pipe: FramePipe, seq: Long, method: String) {
                pipe.send(authStatus())
                pipe.send(welcome(lastSeq = 3, bootId = "run"))
                pipe.send(SessionRemoved("one"), seq)
                if (pipe === tunnel) {
                    val status = LocalNetworkStatus(false, TcpStatus(TcpState.Off), emptyList())
                    pipe.send(LocalNetworkChanged(status), seq + 1)
                } else {
                    pipe.send(SessionRemoved("two"), seq + 1)
                }
                pipe.send(Rpc(id = "r", method = method, params = emptyMap()))
                runCurrent()
                assertNull(assertIs<Hello>(pipe.receive().message).watch)
            }
            greet(tunnel, 100, "device.tunnel")
            assertEquals(3L, memory.lastSeq)
            assertNull(tunnel.poll())
            assertEquals(RouteSource.Link, registry.get(ENGINE.engineId)!!.routes.source)
            assertTrue(calls.isEmpty())
            assertNull(connection.session.value)
            if (directWins) greet(direct, 4, "device.direct") else advanceTimeBy(151)
            val winner = if (directWins) direct else tunnel
            val loser = if (directWins) tunnel else direct
            assertTrue(loser.isClosed)
            assertNull(loser.poll())
            val session = assertNotNull(connection.session.value)
            assertSame(memory, session.continuity)
            val seq = if (directWins) 4L else 100L
            assertEquals(seq + 1, memory.lastSeq)
            assertEquals(listOf(seq, seq + 1), session.events.take(2).toList().map { assertIs<SessionEvent.Event>(it).frame.seq })
            assertEquals(listOf(if (directWins) "device.direct" else "device.tunnel"), calls)
            val sent = generateSequence { winner.poll()?.message }.toList()
            assertEquals(4, sent.size)
            assertEquals(
                listOf(RpcMethods.LocalNetworkStatus.name, RpcMethods.RemoteStatus.name),
                sent.filterIsInstance<Rpc>().map { it.method },
            )
            val learned = registry.get(ENGINE.engineId)!!.routes
            assertEquals(if (directWins) RouteSource.Link else RouteSource.Engine, learned.source)
            assertEquals(directWins, learned.rows.isNotEmpty())
            assertEquals(3L, sent.filterIsInstance<Resync>().single().lastSeq)
            assertEquals(listOf("chat"), sent.filterIsInstance<Resync>().single().watch?.sessionIds)
            assertEquals("r", sent.filterIsInstance<RpcResult>().single().id)
            connection.close()
        }
    }

    @Test
    fun wrongKeyFirstOnEitherPathThenOneClaimOnTheOther() = runBlocking {
        for (badTunnel in listOf(false, true)) {
            val wrongData = CopyOnWriteArrayList<String>()
            val received = CopyOnWriteArrayList<Message>()
            val cert = MtlsWebSocketServer.newServerCertificate("KoeCode-Test")
            val wrong = MtlsWebSocketServer {
                object : WebSocketListener() {
                    override fun onMessage(webSocket: WebSocket, bytes: ByteString) { wrongData += bytes.utf8() }
                    override fun onMessage(webSocket: WebSocket, text: String) { wrongData += text }
                }
            }.start()
            val good = MtlsWebSocketServer(cert) {
                object : WebSocketListener() {
                    override fun onClosing(webSocket: WebSocket, code: Int, reason: String) { webSocket.close(code, reason) }
                    fun WebSocket.reply(message: Message) = send(Frame(message).encode().toByteString())
                    override fun onOpen(webSocket: WebSocket, response: Response) { webSocket.reply(authStatus(badTunnel)) }
                    override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                        val message = Frame.decode(bytes.toByteArray()).message
                        received += message
                        when (message) {
                            is Hello -> webSocket.reply(welcome(badTunnel))
                            is Rpc -> webSocket.reply(RpcResult.success(message.id, RpcMethods.PairingClaim,
                                PairingClaimResult("9f8e7d6c-5b4a-4321-9876-0fedcba98765", cert.certificate.encoded, ENGINE)))
                            else -> Unit
                        }
                    }
                }
            }.start()
            val logs = CopyOnWriteArrayList<String>()
            val rejected = CompletableDeferred<Unit>()
            val logger = ConnectionLogger { name, fields ->
                logs += "$name $fields"
                if (fields["result"] == "PinRejected") rejected.complete(Unit)
            }
            val transport = WebSocketTransport(logger)
            try {
                val tunnel = LoopbackTunnel(if (badTunnel) wrong.port else good.port)
                val identity = InMemoryIdentityStore()
                val real = TransportDialer(transport, identity, tunnels = TailcatTunnels { tunnel })
                val dialer = object : EngineDialer by real {
                    override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy): DialedChannel {
                        if (badTunnel) rejected.await()
                        return real.dial(endpoint, trust)
                    }
                }
                val registry = EngineRegistry(InMemoryPairedEngineStore(), identity)
                val pairing = PairingCoordinator(registry, dialer, ProtocolOpener(), { CLIENT }, logger = logger)
                val address = tailcatAddress()
                val port = if (badTunnel) good.port else wrong.port
                val link = PairingLink(listOf("127.0.0.1"), port, good.spkiSha256, "secret-token", null, address)
                val paired = withTimeout(15_000) { pairing.pair(link) }
                assertEquals(ENGINE.engineId, paired.id)
                assertTrue(rejected.isCompleted)
                assertTrue(wrong.presented.isEmpty())
                assertTrue(wrong.clientCertificates.isEmpty())
                assertTrue(wrongData.isEmpty())
                assertEquals(listOf(8765), tunnel.ports)
                assertEquals(1, good.presented.size)
                assertEquals(1, good.clientCertificates.size)
                assertEquals(2, received.size)
                assertIs<Hello>(received.first())
                assertEquals(link.token, assertIs<Rpc>(received.last()).params(RpcMethods.PairingClaim).token)
                assertEquals(1, logs.count { "result=win" in it })
                assertTrue(logs.any { "destination=127.0.0.1:$port" in it })
                assertTrue(logs.any { "destination=tunnel" in it })
                for (secret in listOf(address, link.token, paired.spkiPin, wrong.spkiSha256.toHex(),
                        cert.certificate.encoded.toHex(), "PRIVATE KEY", "koecode://", "https://")) {
                    assertFalse(logs.any { secret in it })
                }
                val retry = PairingCoordinator(registry, dialer, ProtocolOpener(), { CLIENT })
                val repeated = PairingLink(listOf("127.0.0.1"), good.port, good.spkiSha256, link.token, null, null)
                assertFailsWith<ConnectionError.PairingClosed> { retry.pair(repeated) }
                assertEquals(1, received.filterIsInstance<Rpc>().size)
                assertFalse("secret-token" in ConnectionRoute.Host("user@host/?t=secret-token").label(port))
            } finally {
                transport.shutdown()
                good.close()
                wrong.close()
            }
        }
    }
}
