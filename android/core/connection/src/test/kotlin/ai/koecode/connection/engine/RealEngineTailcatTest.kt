// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.call
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.transport.TransportConfig
import ai.koecode.connection.transport.WebSocketTransport
import ai.koecode.koewire.EnginePingParams
import ai.koecode.koewire.RpcMethods
import java.io.File
import java.nio.file.Files
import kotlin.random.Random
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertSame
import kotlin.test.assertTrue
import kotlin.test.fail
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout

/**
 * End to end through a real Tailcat tunnel: the real Go engine (`koecode serve`, built from
 * ../engine) listens on no TCP port (`--listen none`), so its pairing link has only `tc`; a DERP relay of
 * the daemon's test tools (`internal/testutil/testrelay`) runs on 127.0.0.1, so nothing reaches the Internet.
 * This module's client pairs with that link through [PairingCoordinator], [TransportDialer] and
 * [TailcatClients], and connects again as a trusted device through [EngineConnection].
 *
 * It needs Go: without `go` on the PATH (or with KOECODE_E2E_ENGINE=0) it is skipped ([RealEngine]).
 */
class RealEngineTailcatTest {
    @Test
    fun pairsAndReconnectsThroughTailcatOnly() = withEngine(RealEngine::buildEngine) { link, _, _ -> pairAndReconnect(link) }

    /** The engine is killed and started again: the app connects again by itself, without pairing. */
    @Test
    fun theEngineRestartsAndTheAppComesBack() = withEngine(RealEngine::buildEngine) { link, _, restart ->
        pairAndReconnect(link, restart)
    }

    /**
     * A tunnel left with no connection until the engine sets its device aside opens the next one without pairing
     * again: at once, while the tunnel still trusts its direct path, and after that trust ran out.
     */
    @Test
    fun aTunnelSetAsideForBeingIdleComesBack() = withEngine({ daemon, go, output ->
        RealEngine.buildEngineWithShortIdle(daemon, go, output, File(output.parentFile, "idle").apply { mkdirs() })
    }) { link, engineLog, _ -> idleAndReturn(link, engineLog) }

    private fun withEngine(build: (File, String, File) -> Unit, check: suspend (PairingLink, File, restart: () -> Unit) -> Unit) {
        val (daemon, go) = RealEngine.require()

        val root = Files.createTempDirectory("kc-e2e").toFile()
        // Short: the socket's path must fit 104 bytes on macOS.
        val socket = File("/tmp/kce2e-${ProcessHandle.current().pid()}-${Random.nextInt(1 shl 20)}.sock")
        val processes = mutableListOf<Process>()
        val engineLog = File(root, "engine.log")
        RealEngine.trustTestRelay(true)
        try {
            val bin = File(root, "bin").apply { mkdirs() }
            build(daemon, go, File(bin, "koecode"))
            RealEngine.build(daemon, go, File(bin, "testrelay"), "./internal/testutil/testrelay")

            val (relay, relayAddr) = RealEngine.startRelay(File(bin, "testrelay"), File(root, "relay.log"))
            processes += relay

            val data = File(root, "data")
            val env = mapOf(
                "HOME" to File(root, "home").apply { mkdirs() }.path,
                "KOECODE_APP_DIR" to File(root, "app").apply { mkdirs() }.path,
                "KOECODE_APP_PREFS" to File(root, "app/prefs.plist").path,
                "KOECODE_UPDATE_BASE" to "http://127.0.0.1:9/",
            )
            fun start() = ProcessBuilder(
                File(bin, "koecode").path, "serve", "--embedded", "--data-dir", data.path, "--socket", socket.path,
                "--listen", "none", "--tailcat-derp", relayAddr, "--tailcat-derp-insecure", "--name", "e2e-tailcat", "--debug",
            ).apply { RealEngine.isolate(environment(), env) }.redirectErrorStream(true).redirectOutput(engineLog).start().also { processes += it }
            var engine = start()

            val link = RealEngine.pairingLink(File(bin, "koecode"), data, socket, env, engineLog) { it.tailcat != null }
            assertTrue(link.hosts.isEmpty(), "a link with hosts: only tc must reach the engine")
            assertNotNull(link.tailcat)

            runBlocking {
                withTimeout(150_000) { 
                    check(link, File(data, "logs/engine.log")) {
                        engine.destroyForcibly().waitFor()
                        engine = start()
                    }
                 }
            }
        } catch (e: Throwable) {
            System.err.println("engine log:\n" + engineLog.takeIf { it.isFile }?.readText().orEmpty().takeLast(8_000))
            throw e
        } finally {
            RealEngine.trustTestRelay(false)
            processes.reversed().forEach(RealEngine::stop)
            socket.delete()
            root.deleteRecursively()
        }
    }

    private suspend fun pairAndReconnect(link: PairingLink, restart: (() -> Unit)? = null) {
        val identity = InMemoryIdentityStore("Android E2E").also { it.getOrCreate() }
        val registry = EngineRegistry(InMemoryPairedEngineStore(emptyList()), identity)
        val tunnels = TailcatClients(startTimeoutMs = 30_000)
        val transport = WebSocketTransport(config = TransportConfig(pingIntervalMs = 250, idleTimeoutMs = 1_500))
        val dialer = TransportDialer(transport, identity, tunnels = tunnels)
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        try {
            val paired = PairingCoordinator(registry, dialer, ProtocolOpener(), client = { CLIENT }).pair(link)
            assertEquals(link.tailcat, paired.remote?.tailcat)
            val nodeKey = assertNotNull(paired.remote?.nodeKey, "no node key kept after pairing through Tailcat")
            // Pairing releases its bridge even when the tunnel wins.
            assertEquals(0, tunnels.openCount())

            val connection = EngineConnection(
                engineId = paired.id,
                registry = registry,
                dialer = dialer,
                opener = ProtocolOpener(),
                client = { CLIENT },
                network = MutableStateFlow(NetworkKind.Cellular),
                parentScope = scope,
            )
            connection.connect()
            val state = connection.state.first { it is ConnectionState.Connected || it is ConnectionState.Incompatible }
            val connected = state as? ConnectionState.Connected ?: fail("not connected: $state")
            assertEquals(ConnectionRoute.Tailcat, connected.route)
            assertTrue(connected.info.authenticated, "welcome not authenticated: the engine does not trust the device")
            assertEquals(paired.id, connected.info.engine?.engineId)
            // A new tunnel with the node key saved at pairing.
            assertEquals(nodeKey, registry.get(paired.id)?.remote?.nodeKey)
            assertEquals(1, tunnels.openCount())
            if (restart == null) {
                val session = assertNotNull(connection.session.value)
                delay(2_000) // Stay on the same connection beyond the silence budget.
                assertSame(session, connection.session.value)
                assertTrue(session.call(RpcMethods.EnginePing, EnginePingParams()).ts > 0)
            } else {
                withContext(Dispatchers.IO) { restart() }
                val started = System.nanoTime()
                connection.state.first { it !is ConnectionState.Connected }
                val again = connection.state.first { it is ConnectionState.Connected } as ConnectionState.Connected
                println("back ${(System.nanoTime() - started) / 1_000_000} ms after the engine was started again")
                assertEquals(ConnectionRoute.Tailcat, again.route)
                assertTrue(again.info.authenticated)
            }
            connection.disconnect()
        } finally {
            transport.shutdown()
            tunnels.closeAll()
            scope.cancel()
        }
    }

    private suspend fun idleAndReturn(link: PairingLink, engineLog: File) {
        val identity = InMemoryIdentityStore("Android E2E").also { it.getOrCreate() }
        val registry = EngineRegistry(InMemoryPairedEngineStore(emptyList()), identity)
        val pairing = TailcatClients(startTimeoutMs = 30_000)
        val dialer = TransportDialer(WebSocketTransport(), identity, tunnels = pairing)
        val paired = PairingCoordinator(registry, dialer, ProtocolOpener(), client = { CLIENT }).pair(link)
        pairing.closeAll()
        val remote = assertNotNull(paired.remote)

        val tunnels = TailcatClients(startTimeoutMs = 30_000)
        try {
            val tunnel = tunnels.tunnel(TailcatRoute(assertNotNull(remote.tailcat), assertNotNull(remote.nodeKey)))
            suspend fun open() = withContext(Dispatchers.IO) { tunnel.openStream(PairingLink.DEFAULT_PORT, 15_000).abort() }
            fun count(event: String) = engineLog.readLines().count { event in it }
            open()
            for (wait in listOf(0L, DIRECT_TRUST_MS)) {
                val before = count(SET_ASIDE)
                while (count(SET_ASIDE) == before) delay(100)
                delay(wait)
                open()
            }
        } finally {
            tunnels.closeAll()
        }
    }

    private companion object {
        /** What Tailcat's server writes to the engine's log (--debug) when it sets clients aside. */
        const val SET_ASIDE = "idle clients"

        /** Longer than the tunnel trusts a direct path that stopped answering (30 s). */
        const val DIRECT_TRUST_MS = 32_000L
    }
}
