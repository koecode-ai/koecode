// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.*
import ai.koecode.connection.koewire.ENGINE
import ai.koecode.connection.koewire.authStatus
import ai.koecode.connection.koewire.welcome
import ai.koecode.connection.testing.*
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.transport.Endpoint
import ai.koecode.koewire.*
import java.io.File
import java.net.URLEncoder
import kotlin.coroutines.resumeWithException
import kotlin.test.*
import kotlinx.coroutines.*
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.test.*
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

@OptIn(ExperimentalCoroutinesApi::class)
class ConnectionCasesTest {
    @Serializable private data class Table(val version: Int, val cases: List<Row>)
    @Serializable private data class Row(val id: String, val input: Input, val expected: List<Event>)
    @Serializable private data class Target(val id: String, val host: String, val port: Int) {
        fun route() = DirectRoute(host, port)
    }
    @Serializable private data class Input(
        val mode: String, val network: String, val direct: List<Target>, val app: Target?,
        val tunnel: Boolean, val until: Long, val events: List<Event>,
    )
    @Serializable private data class Event(
        val ms: Long, val round: Long, val op: String, val candidate: String? = null, val delay: Long? = null,
    )

    @Test
    fun allSharedCases() {
        val table = Json.decodeFromString<Table>(File(System.getProperty("koecode.connections")).readText())
        assertEquals(1, table.version)
        assertTrue(table.cases.isNotEmpty())
        val ran = linkedSetOf<String>()
        val errors = mutableListOf<String>()
        for (row in table.cases) {
            assertTrue(row.id.isNotBlank() && ran.add(row.id))
            println(row.id)
            try {
                runTest {
                    val actual = Driver(this, row.input).run()
                    fun List<Event>.counts() = groupingBy { it }.eachCount()
                    assertEquals(row.expected.counts(), actual.counts())
                }
            } catch (e: Throwable) {
                errors += "${row.id}: $e"
            }
        }
        assertEquals(table.cases.map { it.id }, ran.toList())
        assertTrue(errors.isEmpty(), errors.joinToString("\n"))
    }

    private class Driver(val scope: TestScope, val input: Input) : EngineDialer {
        val dispatcher = UnconfinedTestDispatcher(scope.testScheduler)
        val network = MutableStateFlow(when (input.network) {
            "wifi" -> NetworkKind.Wifi
            "cellular" -> NetworkKind.Cellular
            else -> error(input.network)
        })
        val link = when (input.mode) {
            "link" -> true
            "reconnect" -> false
            else -> error(input.mode)
        }
        val address = if (input.tunnel) tailcatAddress() else null
        val engine = pairedEngine(id = ENGINE.engineId, remote = address?.let { RemoteRoute(it, null) }).copy(
            routes = DirectRoutes(RouteSource.Link, input.direct.map { it.route() }, input.app?.route()),
        )
        val registry = EngineRegistry(
            InMemoryPairedEngineStore(if (link) emptyList() else listOf(engine)),
            InMemoryIdentityStore().also { it.getOrCreate() }, io = dispatcher,
        )
        val targets = input.direct + listOfNotNull(input.app)
        val trace = mutableListOf<Event>()
        val peers = mutableMapOf<Pair<Long, String>, Peer>()
        var round = 0L
        var winner: Peer? = null
        val logs = mutableListOf<String>()
        fun record(op: String, r: Long, id: String? = null, delay: Long? = null) {
            trace += Event(scope.currentTime, r, op, id, delay)
        }

        inner class Peer(val r: Long, val id: String) : FrameChannel {
            val inbox = Channel<ByteArray>(Channel.UNLIMITED)
            override val incoming = inbox.receiveAsFlow()
            lateinit var dial: CancellableContinuation<DialedChannel>
            var worker: Job? = null
            var opened = false
            var closed = false
            var hellos = 0

            fun open() {
                check(!opened)
                opened = true
                dial.resume(DialedChannel(this, null)) { _, handle, _ -> handle.channel.close() }
            }
            fun send(message: Message) { inbox.trySend(Frame(message).encode()) }
            override suspend fun send(frame: ByteArray) {
                when (val message = Frame.decode(frame).message) {
                    is Hello -> check(++hellos == 1)
                    // What a paired connection reads of the engine's ways, left unanswered.
                    is Rpc -> if (message.method !in setOf(RpcMethods.LocalNetworkStatus.name, RpcMethods.RemoteStatus.name)) {
                        assertEquals(RpcMethods.PairingClaim.name, message.method)
                        assertSame(this, winner)
                        assertEquals(1, hellos)
                        record("claim", r, id)
                    }
                    else -> error("Unexpected send")
                }
            }
            override fun close() {
                if (!closed) record("close", r, id)
                closed = true
                // Keep accepting late frames as a real pending callback can do.
            }
        }

        suspend fun start(id: String, trust: ServerTrustPolicy): DialedChannel {
            assertIs<ServerTrustPolicy.Pinned>(trust)
            record("start", round, id)
            val peer = Peer(round, id)
            peer.worker = currentCoroutineContext().job
            check(peers.put(round to id, peer) == null)
            return suspendCancellableCoroutine { peer.dial = it }
        }
        override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy) =
            start(targets.first { it.host == endpoint.host && it.port == endpoint.port }.id, trust)
        override suspend fun dialTailcat(route: TailcatRoute, port: Int, trust: ServerTrustPolicy): DialedChannel {
            assertEquals(8765, port)
            assertEquals(address, route.tailcat)
            return start("t", trust)
        }

        val logger = ConnectionLogger { name, fields ->
            logs += "$name $fields"
            val r = fields["round"] as? Long ?: round
            when (name) {
                "route" -> {
                    val dest = fields["destination"]
                    val id = if (dest == "tunnel") "t" else targets.first { Endpoint(it.host, it.port).toString() == dest }.id
                    when (val result = fields["result"]) {
                        "start" -> round = r
                        "win" -> {
                            winner = peers.getValue(r to id)
                            record("win", r, id)
                        }
                        "lost" -> Unit
                        "Unreachable" -> record("fail", r, id)
                        "Unpaired" -> record("revoked", r, id)
                        "PinRejected" -> record("pin", r, id)
                        else -> record(result as String, r, id)
                    }
                }
                "route_idle" -> record("idle", r)
                "route_stop" -> record("stop", r)
                "route_restart" -> record("restart", r)
                "route_untrusted" -> record("untrusted", r)
                "route_cancel_wait" -> record("cancelWait", r)
                "host_retry" -> record("wait", r, delay = fields["wait_ms"] as Long)
                "host_disconnected", "pairing_failed" -> if (fields["error"] == "ConnectionLost") {
                    record("drop", r, checkNotNull(winner).id)
                }
            }
        }
        val connection = EngineConnection(
            engine.id, registry, this, ProtocolOpener(), { CLIENT }, network, scope.backgroundScope,
            sessionContext = dispatcher, logger = logger, clock = { scope.currentTime },
        )

        fun deliver(event: Event) {
            val id = event.candidate
            if (id == null) {
                assertEquals(round, event.round)
                when (event.op) {
                    "retry" -> connection.connect()
                    "change" -> connection.networkChanged()
                    "stop" -> connection.disconnect()
                    else -> error(event.op)
                }
                return
            }
            val peer = peers.getValue(event.round to id)
            when (event.op) {
                "open" -> peer.open()
                "welcome", "authenticated" -> {
                    if (!peer.opened) peer.open()
                    val auth = !link || event.op == "authenticated"
                    peer.send(authStatus(auth))
                    peer.send(welcome(auth))
                }
                "fail" -> peer.dial.resumeWithException(ConnectionError.Unreachable(Exception("secret-error")))
                "pin" -> peer.dial.resumeWithException(ConnectionError.PinRejected(null))
                "revoked" -> peer.send(Close(CloseCode.Revoked, "secret-error"))
                "drop" -> peer.inbox.close()
                else -> error(event.op)
            }
        }

        fun run(): List<Event> {
            if (link) {
                val pairing = PairingCoordinator(registry, this, ProtocolOpener(), { CLIENT },
                    sessionContext = dispatcher, logger = logger, clock = { scope.currentTime })
                val hosts = input.direct.joinToString(",") { it.host }
                val port = input.direct.firstOrNull()?.port ?: 8765
                val tc = address?.let { "&tc=" + URLEncoder.encode(it, "UTF-8") }.orEmpty()
                val parsed = PairingLink.parse("koecode://pair?h=$hosts&p=$port&fp=${engine.spkiPin}&t=secret-token$tc")
                scope.backgroundScope.launch {
                    try {
                        pairing.pair(parsed)
                    } catch (_: ConnectionError.ConnectionLost) {
                        // A lost claim is final.
                    }
                }
            } else connection.connect()
            scope.runCurrent()
            for (event in input.events) {
                require(event.ms <= input.until && event.delay == null)
                scope.advanceTimeBy(event.ms - scope.currentTime)
                deliver(event)
                scope.runCurrent()
            }
            scope.advanceTimeBy(input.until - scope.currentTime)
            scope.runCurrent()
            for (secret in listOfNotNull(address, engine.spkiPin, "secret-token", "secret-error", "koecode://")) {
                assertFalse(logs.any { secret in it })
            }
            for (event in trace.filter { it.op == "cancel" }) {
                val peer = peers.getValue(event.round to checkNotNull(event.candidate))
                assertTrue(checkNotNull(peer.worker).isCancelled)
                if (peer.opened) assertTrue(peer.closed)
            }
            return trace.toList()
        }
    }
}
