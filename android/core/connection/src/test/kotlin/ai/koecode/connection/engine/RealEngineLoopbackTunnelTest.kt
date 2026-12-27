// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.call
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.transport.WebSocketTransport
import ai.koecode.connection.tunnel.LoopbackProxy
import ai.koecode.connection.tunnel.TunnelException
import ai.koecode.koewire.Capability
import ai.koecode.koewire.LoopbackPortsParams
import ai.koecode.koewire.RpcMethods
import java.io.File
import java.net.InetAddress
import java.nio.file.Files
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import kotlin.random.Random
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertTrue
import kotlin.test.fail
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.jupiter.api.AfterAll
import org.junit.jupiter.api.BeforeAll
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.TestInstance

/**
 * The preview's way end to end: the real Go engine (`koecode serve`, built from ../engine) with the loopback
 * tunnel, the daemon's development server listening on `::1` only (`internal/testutil/devserver`), and this
 * module's tunnel dialer and local proxy, driven as the web view drives them. Each test pairs a device of its
 * own; one engine, one relay and one development server serve them all.
 *
 * - Through a host, the page, its `fetch` to the API's port and its WebSocket echo reach the server with their
 *   loopback `Host`.
 * - Through Tailcat only (the daemon's test relay on 127.0.0.1, `internal/testutil/testrelay`), the same, and
 *   the engine's 32 tunnels of one device at once, all streams of the one Tailcat tunnel, while the KoeWire answers.
 * - `device.revoke` ends the tunnels, and no `CONNECT` leaves the device until a KoeWire connection is back.
 * - When the KoeWire moves from a host to Tailcat and back, the old route's tunnels close and new ones go the new way.
 *
 * Nothing listens on this machine's loopback for the proxy: every byte goes through the engine. It needs Go:
 * without `go` on the PATH (or with KOECODE_E2E_ENGINE=0) it is skipped ([RealEngine]).
 */
@TestInstance(TestInstance.Lifecycle.PER_CLASS)
class RealEngineLoopbackTunnelTest {
    private lateinit var root: File
    private lateinit var koecode: File
    private lateinit var data: File
    private lateinit var env: Map<String, String>
    private lateinit var engineLog: File
    private lateinit var dev: DevServer
    private lateinit var link: PairingLink
    private val processes = mutableListOf<Process>()

    // Short: the socket's path must fit 104 bytes on macOS.
    private val socket = File("/tmp/kce2t-${ProcessHandle.current().pid()}-${Random.nextInt(1 shl 20)}.sock")

    private val pagePort get() = dev.pagePort
    private val apiPort get() = dev.apiPort
    private val page get() = "localhost:$pagePort"
    private val origin get() = "http://$page"

    @BeforeAll
    fun start() {
        val (daemon, go) = RealEngine.require()
        root = Files.createTempDirectory("kc-e2e-tunnel").toFile()
        engineLog = File(root, "engine.log")
        RealEngine.trustTestRelay(true)
        val bin = File(root, "bin").apply { mkdirs() }
        koecode = File(bin, "koecode")
        RealEngine.buildEngine(daemon, go, koecode)
        RealEngine.build(daemon, go, File(bin, "testrelay"), "./internal/testutil/testrelay")
        RealEngine.build(daemon, go, File(bin, "devserver"), "./internal/testutil/devserver")

        val (relay, relayAddress) = RealEngine.startRelay(File(bin, "testrelay"), File(root, "relay.log"))
        processes += relay
        // Only on ::1, as Vite listens when it resolves localhost: a tunnel that went to 127.0.0.1 would find nothing.
        dev = DevServer.start(File(bin, "devserver"), "::1", File(root, "devserver.log"))

        data = File(root, "data")
        env = mapOf(
            "HOME" to File(root, "home").apply { mkdirs() }.path,
            "KOECODE_APP_DIR" to File(root, "app").apply { mkdirs() }.path,
            "KOECODE_APP_PREFS" to File(root, "app/prefs.plist").path,
            "KOECODE_UPDATE_BASE" to "http://127.0.0.1:9/",
        )
        RealEngine.turnOnLocalNetwork(data)
        processes += ProcessBuilder(
            koecode.path, "serve", "--embedded", "--data-dir", data.path, "--socket", socket.path,
            // Loopback only, on a port the system picks, and remote access through the local relay: nothing leaves
            // this machine.
            "--listen", "127.0.0.1:0", "--tailcat-derp", relayAddress, "--tailcat-derp-insecure", "--name", "e2e-tunnel",
        ).apply { RealEngine.isolate(environment(), env) }.redirectErrorStream(true).redirectOutput(engineLog).start()
        // The first link with remote access up: its host port is independent of the tunnel port.
        link = newLink()
    }

    @AfterAll
    fun stop() {
        if (::dev.isInitialized) dev.close()
        processes.reversed().forEach(RealEngine::stop)
        RealEngine.trustTestRelay(false)
        socket.delete()
        if (::root.isInitialized) root.deleteRecursively()
    }

    /** A fresh pairing link (each pairing takes its own token), with remote access. */
    private fun newLink(): PairingLink = RealEngine.pairingLink(koecode, data, socket, env, engineLog) { it.tailcat != null }

    @Test
    fun thePageItsFetchAndItsWebSocketGoThroughTheEngineByAHost() = e2e {
        val fresh = newLink()
        device(PairingLink(listOf("127.0.0.1"), fresh.port, fresh.spkiSha256, fresh.token, fresh.name, null), NetworkKind.Wifi) {
            assertEquals(ConnectionRoute.Host("127.0.0.1"), route())
            preview { _, client ->
                pageWorks(client)
                assertTrue(failures.isEmpty(), "tunnels failed: $failures")
                assertTrue(log.any { it.first == "tunnel_open" && it.second["route"] == "host" }, "no tunnel by the host: $log")
            }
            // The engine lists both ports of the server, which it admits.
            val ports = session().call(RpcMethods.LoopbackPorts, LoopbackPortsParams()).ports.map { it.port.toInt() }
            assertTrue(pagePort in ports && apiPort in ports, "loopback.ports $ports lacks $pagePort or $apiPort")
        }
    }

    @Test
    fun throughTailcatOnlyThePageWorksAndThirtyTwoTunnelsOpenAtOnceWhileTheKoeWireAnswers() = e2e {
        val fresh = newLink()
        // Only its Tailcat address, and the engine's port inside its tunnel: no host to reach it by.
        device(PairingLink(emptyList(), PairingLink.DEFAULT_PORT, fresh.spkiSha256, fresh.token, fresh.name, fresh.tailcat), NetworkKind.Cellular) {
            assertEquals(ConnectionRoute.Tailcat, route())
            preview { proxy, client ->
                pageWorks(client)
                assertTrue(log.filter { it.first == "tunnel_open" }.all { it.second["route"] == "tailcat" }, "a tunnel not by Tailcat: $log")
                // The engine closes its end of each tunnel when it reads the device's close: give it that moment
                // before the next 32, its cap for one device.
                eventually("the page's tunnels closed") { connection.tunnels.openCount == 0 && proxy.connectionCount == 0 }
                delay(1_000)

                val pool = Executors.newFixedThreadPool(TUNNELS)
                val held = try {
                    pool.invokeAll((1..TUNNELS).map { java.util.concurrent.Callable { client.connect(page) } }, 60, TimeUnit.SECONDS)
                        .map { it.get() }
                } finally {
                    pool.shutdown()
                }
                try {
                    assertEquals(List(TUNNELS) { 200 }, held.map { it.status }, "failures: $failures")
                    assertEquals(TUNNELS, connection.tunnels.openCount)
                    // All of them streams of the one Tailcat tunnel.
                    assertEquals(1, tailcat.openCount())
                    // The KoeWire still answers while all of them are open, and each of them still carries its requests.
                    withTimeout(5_000) { session().call(RpcMethods.LoopbackPorts, LoopbackPortsParams()) }
                    held.forEach { tunnel ->
                        val answer = tunnel.socket.getKeptAlive("/", page)
                        assertEquals(200, answer.status, "$answer")
                        assertEquals(page, answer.header("X-Devserver-Host"))
                    }
                    assertIs<ConnectionState.Connected>(connection.state.value)
                } finally {
                    held.forEach { runCatching { it.socket.close() } }
                }
                eventually("the 32 tunnels closed") { connection.tunnels.openCount == 0 }
            }
        }
    }

    @Test
    fun revokingTheDeviceCutsItsTunnelsAndNoConnectLeavesAfterwards() = e2e {
        val fresh = newLink()
        device(PairingLink(listOf("127.0.0.1"), fresh.port, fresh.spkiSha256, fresh.token, fresh.name, null), NetworkKind.Wifi) {
            val deviceId = assertNotNull(connected().info.deviceId, "the welcome names no device")
            preview { _, client ->
                val first = client.connect(page)
                val second = client.connect(page)
                assertEquals(200, first.status, "failures: $failures")
                assertEquals(200, second.status, "failures: $failures")
                assertEquals("ping", first.socket.webSocketEcho(page, origin, "ping"))
                assertEquals(2, connection.tunnels.openCount)
                val opened = log.count { it.first == "tunnel_open" }

                RealEngine.run(root, koecode.path, "devices", "revoke", deviceId, "--data-dir", data.path, "--socket", socket.path, env = env)

                // The engine closes the revoked device's connection: the device's tunnels end with it.
                assertTrue(first.socket.closedByPeerWithin(15_000), "a tunnel outlived the revocation")
                assertTrue(second.socket.closedByPeerWithin(15_000), "a tunnel outlived the revocation")
                eventually("no tunnel left") { connection.tunnels.openCount == 0 && !connection.tunnels.isReady }
                connection.state.first { it !is ConnectionState.Connected }

                // A new request is refused on the device: no CONNECT leaves it.
                val after = client.connect(page)
                assertEquals(502, after.status)
                assertIs<TunnelException.NotConnected>(failures.last())
                assertEquals(opened, log.count { it.first == "tunnel_open" }, "a tunnel opened after the revocation")
            }
        }
    }

    @Test
    fun whenTheKoeWireMovesBetweenAHostAndTailcatTheOldRoutesTunnelsCloseAndNewOnesGoTheNewWay() = e2e {
        val fresh = newLink()
        // The engine's second address: ::1, piped to its port on 127.0.0.1, which the test takes away.
        val forwarder = HostForwarder(InetAddress.getByName("::1"), fresh.port).apply { listen() }
        try {
            val direct = PairingLink(listOf("::1"), fresh.port, fresh.spkiSha256, fresh.token, fresh.name, null)
            device(direct, NetworkKind.Wifi) {
                assertEquals(ConnectionRoute.Host("::1"), route())
                // The engine's own addresses replace the link's: ::1, which it does not know, stays as the device's own.
                registry.setRemoteHost(connection.engineId, "::1", fresh.port)
                // Its Tailcat route, registered through the host: the way out when the host goes.
                eventually("the Tailcat route registered") { registry.get(connection.engineId)?.tailcat != null }
                eventually("only the KoeWire through the host") { forwarder.connections.size == 1 }
                val koewire = forwarder.connections.single()

                preview { _, client ->
                    val byHost = client.connect(page)
                    assertEquals(200, byHost.status, "failures: $failures")
                    assertEquals("host", byHost.socket.webSocketEcho(page, origin, "host"))

                    // The host goes away: its KoeWire connection ends, while the tunnel's own TCP connection stays up.
                    forwarder.stopListening()
                    koewire.close()
                    assertEquals(ConnectionRoute.Tailcat, route { it == ConnectionRoute.Tailcat })
                    assertTrue(byHost.socket.closedByPeerWithin(15_000), "the host's tunnel outlived its KoeWire connection")
                    assertTrue(
                        log.any { it.first == "tunnel_closed" && it.second["reason"] in setOf("p4_closed", "p4_replaced") },
                        "the host's tunnel was not closed with its KoeWire: $log",
                    )
                    val byTailcat = client.connect(page)
                    assertEquals(200, byTailcat.status, "failures: $failures")
                    assertEquals("tailcat", log.last { it.first == "tunnel_open" }.second["route"])
                    assertEquals("ping", byTailcat.socket.webSocketEcho(page, origin, "ping"))

                    // The host is back and the Tailcat tunnel drops, its address with it (else it could win again before
                    // ::1, the last of the hosts, is tried): the device goes back to the host.
                    forwarder.listen()
                    registry.setTailcat(connection.engineId, null)
                    tailcat.closeAll()
                    assertEquals(ConnectionRoute.Host("::1"), route { it is ConnectionRoute.Host })
                    assertTrue(byTailcat.socket.closedByPeerWithin(15_000), "the Tailcat tunnel outlived its KoeWire connection")
                    val back = client.connect(page)
                    assertEquals(200, back.status, "failures: $failures")
                    assertEquals("host", log.last { it.first == "tunnel_open" }.second["route"])
                    assertEquals("ping", back.socket.webSocketEcho(page, origin, "ping"))
                    back.socket.close()
                }
            }
        } finally {
            forwarder.close()
        }
    }

    // --- The page, as the devserver's own script checks it ----------------------------------------------

    /** The page, the API on the other port from the page's origin, and the WebSocket echo, through [client]. */
    private fun Device.pageWorks(client: ProxyClient) {
        val html = client.get("http://$page/")
        assertEquals(200, html.status, "$html; failures: $failures")
        // The server got its own loopback name, so it did not answer 403.
        assertEquals(page, html.header("X-Devserver-Host"))
        assertTrue("<title>devserver</title>" in html.body, html.body)

        val api = client.get("http://localhost:$apiPort/api", mapOf("Origin" to origin))
        assertEquals(200, api.status, "$api; failures: $failures")
        assertEquals(origin, api.header("Access-Control-Allow-Origin"))
        assertTrue("\"ok\":true" in api.body, api.body)

        val ws = client.connect(page)
        assertEquals(200, ws.status, "failures: $failures")
        ws.socket.use { assertEquals("ping", it.webSocketEcho(page, origin, "ping")) }
    }

    // --- A paired device -------------------------------------------------------------------------------

    /** A device paired with the engine and connected to it, with what the test reads of it. */
    private class Device(
        val registry: EngineRegistry,
        val tailcat: TailcatClients,
        val connection: EngineConnection,
        /** The connection's events, its tunnel dialer's among them, and the proxy's. */
        val log: CopyOnWriteArrayList<Pair<String, Map<String, Any?>>>,
    ) {
        val failures = CopyOnWriteArrayList<TunnelException>()

        suspend fun connected(): ConnectionState.Connected =
            connection.state.first { it is ConnectionState.Connected || it is ConnectionState.Incompatible } as? ConnectionState.Connected
                ?: fail("not connected: ${connection.state.value}")

        /** The route of the connection once it is connected by one that [accept] takes. */
        suspend fun route(accept: (ConnectionRoute) -> Boolean = { true }): ConnectionRoute =
            (connection.state.first { it is ConnectionState.Connected && accept(it.route) } as ConnectionState.Connected).route

        suspend fun session(): ProtocolSession = connection.session.filterNotNull().first()

        /** A preview's proxy on this engine, for [block]; stopped after it. */
        suspend fun preview(block: suspend (LoopbackProxy, ProxyClient) -> Unit) {
            val logger = ConnectionLogger { event, fields -> log += event to fields }
            val proxy = LoopbackProxy.start(connection.tunnels, logger = logger, onTunnelFailed = { _, e -> failures += e })
            try {
                block(proxy, ProxyClient(proxy))
            } finally {
                proxy.stop()
            }
        }
    }

    private suspend fun device(link: PairingLink, network: NetworkKind, block: suspend Device.() -> Unit) {
        val identity = InMemoryIdentityStore("Android E2E").also { it.getOrCreate() }
        val registry = EngineRegistry(InMemoryPairedEngineStore(emptyList()), identity)
        val tailcat = TailcatClients(startTimeoutMs = 30_000)
        val dialer = TransportDialer(WebSocketTransport(), identity, tunnels = tailcat)
        val client = CLIENT.copy(capabilities = listOf(Capability.LocalhostTunnel))
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val log = CopyOnWriteArrayList<Pair<String, Map<String, Any?>>>()
        try {
            val paired = PairingCoordinator(registry, dialer, ProtocolOpener(), client = { client }).pair(link)
            val connection = EngineConnection(
                engineId = paired.id,
                registry = registry,
                dialer = dialer,
                opener = ProtocolOpener(),
                client = { client },
                network = MutableStateFlow(network),
                parentScope = scope,
                logger = { event, fields -> log += event to fields },
                tunnelSockets = dialer,
            )
            val device = Device(registry, tailcat, connection, log)
            try {
                connection.connect()
                val info = device.connected().info
                assertTrue(info.authenticated, "the engine does not trust the device")
                assertTrue(Capability.LocalhostTunnel in info.capabilities, "the engine does not announce localhost_tunnel")
                assertTrue(connection.tunnels.isReady)
                device.block()
            } catch (e: Throwable) {
                System.err.println("device log:\n" + log.joinToString("\n") { (event, fields) -> "$event $fields" }.takeLast(12_000))
                throw e
            } finally {
                connection.disconnect()
            }
        } finally {
            tailcat.closeAll()
            scope.cancel()
        }
    }

    private fun e2e(body: suspend () -> Unit) {
        try {
            runBlocking { withTimeout(180_000) { body() } }
        } catch (e: Throwable) {
            val log = File(data, "logs/engine.log").takeIf { it.isFile } ?: engineLog
            System.err.println("engine log:\n" + log.takeIf { it.isFile }?.readText().orEmpty().takeLast(12_000))
            throw e
        }
    }

    private suspend fun eventually(what: String, condition: () -> Boolean) {
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(30)
        while (!condition()) {
            if (System.nanoTime() > deadline) fail("not within 30 s: $what")
            delay(50)
        }
    }

    private companion object {
        /** The engine's cap of tunnels for one device. */
        const val TUNNELS = 32
    }
}
