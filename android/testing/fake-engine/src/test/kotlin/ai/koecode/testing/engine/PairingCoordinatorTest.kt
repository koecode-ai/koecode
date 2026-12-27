// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.ProtocolTimeouts
import ai.koecode.connection.engine.EngineConnections
import ai.koecode.connection.engine.EngineDialer
import ai.koecode.connection.engine.JsonFilePairedEngineStore
import ai.koecode.connection.transport.Endpoint
import ai.koecode.koewire.DirectAddress
import ai.koecode.koewire.DirectAddressKind
import java.nio.file.Files
import ai.koecode.connection.engine.EngineRegistry
import ai.koecode.connection.engine.EngineConnection
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.connection.engine.InMemoryPairedEngineStore
import ai.koecode.connection.engine.NetworkKind
import ai.koecode.connection.engine.PairingCoordinator
import ai.koecode.connection.engine.PairingLink
import ai.koecode.connection.engine.TransportDialer
import ai.koecode.connection.engine.TailcatRoute
import ai.koecode.connection.testing.tailcatAddress
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.waitUntil
import ai.koecode.connection.tls.Spki
import ai.koecode.connection.tls.toHex
import ai.koecode.connection.transport.WebSocketTransport
import java.io.Closeable
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertTrue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout

/** Pairing against the fake engine: the common pairing leaves the engine in the registry, and its connection opens. */
class PairingCoordinatorTest {
    private val engine = FakeEngine().start()
    private val app = App()

    @AfterTest
    fun tearDown() {
        app.close()
        engine.close()
    }

    /** The app's connection layer as AppGraph wires it, with a software identity. */
    class App : Closeable {
        val identity = InMemoryIdentityStore("Pixel 9")
        val registry = EngineRegistry(InMemoryPairedEngineStore(), identity)
        val transport = WebSocketTransport()
        val dialer = TransportDialer(transport, identity)
        val opener = ProtocolOpener()
        val timeouts = ProtocolTimeouts(handshakeMs = 5_000)
        val pairing = PairingCoordinator(registry, dialer, opener, { CLIENT }, timeouts = timeouts)
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val connections = EngineConnections.create(registry, dialer, opener, { CLIENT }, MutableStateFlow(NetworkKind.Wifi), scope, timeouts = timeouts)

        override fun close() {
            connections.stop()
            scope.cancel()
            transport.shutdown()
        }
    }

    @Test
    fun aTunnelWinnerKeepsEveryLinkHostUntilTheFirstList() = runBlocking<Unit> {
        engine.openPairing()
        val link = PairingLink.parse(engine.pairingLink("127.0.0.1"))
        val hosts = listOf("box.local", "box", "example.ts.net", "192.0.2.1")
        val address = tailcatAddress()
        val tunnelOnly = object : EngineDialer {
            override suspend fun dial(endpoint: Endpoint, trust: ServerTrustPolicy): Nothing =
                throw ConnectionError.Unreachable(java.io.IOException("No direct path"))

            override suspend fun dialTailcat(route: TailcatRoute, port: Int, trust: ServerTrustPolicy) =
                app.dialer.dial(Endpoint("127.0.0.1", engine.port), trust)
        }
        val pairing = PairingCoordinator(app.registry, tunnelOnly, app.opener, { CLIENT })
        val stored = pairing.pair(PairingLink(hosts, link.port, link.spkiSha256, link.token, link.name, address))
        assertEquals(hosts, stored.routes.snapshot().map { it.host })
        assertTrue(stored.routes.rows.all { it.port == link.port && it.kind == null })
        assertEquals(null, stored.remoteHost)
        val changed = app.registry.replaceAddresses(stored.id, stored.spkiPin, emptyList())!!
        assertTrue(changed.routes.snapshot().isEmpty())
        assertEquals(stored.remote, changed.remote)
        assertTrue(changed.tailcat == address)
    }

    @Test
    fun migratedPairingConnectsBeforeAndAfterReplacement() = runBlocking<Unit> {
        engine.openPairing()
        val paired = app.pairing.pair(PairingLink.parse(engine.pairingLink("127.0.0.1")))
        val dir = Files.createTempDirectory("migration").toFile()
        val file = dir.resolve(JsonFilePairedEngineStore.FILE_NAME)
        fun reopen() = EngineRegistry(JsonFilePairedEngineStore(file), app.identity)

        suspend fun connect(expected: List<Endpoint>) {
            val attempts = mutableListOf<Endpoint>()
            val dialer = EngineDialer { endpoint, trust ->
                attempts += endpoint
                app.dialer.dial(endpoint, trust)
            }
            val connection = EngineConnection(
                paired.id, reopen(), dialer, app.opener, { CLIENT }, MutableStateFlow(NetworkKind.Cellular), app.scope,
            )
            try {
                connection.connect()
                val state = connection.awaitState { it is ConnectionState.Connected }
                val info = assertIs<ConnectionState.Connected>(state).info
                assertTrue(info.authenticated)
                assertEquals(paired.deviceId, info.deviceId)
                assertEquals(expected, attempts)
            } finally {
                connection.close()
            }
        }

        try {
            file.writeText(
                """{"version":1,"engines":[{"id":"${paired.id}","name":"test","deviceId":"${paired.deviceId}",
                    "spkiPin":"${paired.spkiPin}","addedAt":1,"port":${paired.port},
                    "localHost":"127.0.0.1","remoteHost":"localhost"}]}""",
            )
            reopen().replaceAddresses(paired.id, paired.spkiPin, null)
            connect(listOf(Endpoint("127.0.0.1", engine.port)))
            val otherPort = if (engine.port == 65535) 65534 else engine.port + 1
            val addresses = listOf(
                DirectAddress(DirectAddressKind.Ip, "127.0.0.2", otherPort.toLong()),
                DirectAddress(DirectAddressKind.Ip, "127.0.0.2", otherPort.toLong()),
                DirectAddress(DirectAddressKind.Additional, "localhost", engine.port.toLong()),
            )
            reopen().replaceAddresses(paired.id, paired.spkiPin, addresses)
            connect(listOf(Endpoint("127.0.0.2", otherPort), Endpoint("localhost", engine.port)))
            reopen().replaceAddresses(paired.id, paired.spkiPin, emptyList())
            assertTrue(reopen().get(paired.id)!!.routes.snapshot().isEmpty())
            assertEquals(1, app.identity.created)
        } finally {
            dir.deleteRecursively()
        }
    }

    @Test
    fun `pairing by link stores the engine pinned, connects it, and a revocation unpairs it`() = runBlocking {
        engine.openPairing()
        val stored = app.pairing.pair(PairingLink.parse(engine.pairingLink("127.0.0.1")))

        assertEquals(engine.engine.engineId, stored.id)
        assertEquals(engine.engine.engineName, stored.name)
        assertEquals("127.0.0.1", stored.localHost)
        assertEquals(engine.port, stored.port)
        assertEquals(engine.spkiSha256.toHex(), stored.spkiPin)
        assertTrue(!stored.deviceId.isNullOrEmpty())
        assertEquals(listOf(stored), app.registry.engines.value)

        app.connections.start()
        val connection = app.connection(stored.id)
        val connected = assertIs<ConnectionState.Connected>(connection.awaitState { it is ConnectionState.Connected })
        assertEquals(stored.deviceId, connected.info.deviceId)
        assertTrue(connected.info.authenticated)

        engine.revoke(stored.deviceId!!)
        val stopped = assertIs<ConnectionState.Disconnected>(connection.awaitState { it is ConnectionState.Disconnected && it.error != null })
        assertIs<ConnectionError.Unpaired>(stopped.error)
        // The registry writes on its I/O dispatcher, right after the state is published.
        assertEquals(emptyList(), withTimeout(5_000) { app.registry.engines.first { it.isEmpty() } })
        assertFalse(app.identity.exists(), "the identity goes with the last host")
    }

    @Test
    fun `pairing by PIN shows the fingerprint of the captured certificate, and a wrong PIN can be retried`(): Unit = runBlocking {
        val window = engine.openPairing()
        val pairing = app.pairing.startPin("127.0.0.1", engine.port)
        assertEquals(Spki.shortFingerprint(engine.spkiSha256), pairing.fingerprint)
        assertContentEquals(engine.spkiSha256, pairing.spkiSha256)

        assertFailsWith<ConnectionError.InvalidCredentials> { pairing.claim("000000".takeIf { it != window.pin } ?: "111111") }
        val stored = pairing.claim(window.pin)
        assertEquals(engine.spkiSha256.toHex(), stored.spkiPin)

        app.connections.start()
        app.connection(stored.id).awaitState { it is ConnectionState.Connected }
    }

    @Test
    fun `a host that says it already knows this device is not kept without the PIN`(): Unit = runBlocking {
        val liar = FakeEngine(claimsEveryoneAuthenticated = true).start()
        try {
            // No pairing window: no claim can succeed, whatever the host said (before, an empty PIN stored it).
            app.pairing.startPin("127.0.0.1", liar.port).use { pairing -> assertFailsWith<ConnectionError.PairingClosed> { pairing.claim("") } }
            assertEquals(emptyList(), app.registry.engines.value)

            val window = liar.openPairing()
            app.pairing.startPin("127.0.0.1", liar.port).use { pairing ->
                assertFailsWith<ConnectionError.InvalidCredentials> { pairing.claim("000000".takeIf { it != window.pin } ?: "111111") }
                assertEquals(emptyList(), app.registry.engines.value)
                // Only the PIN pins it.
                assertEquals(liar.spkiSha256.toHex(), pairing.claim(window.pin).spkiPin)
            }
        } finally {
            liar.close()
        }
    }

    @Test
    fun `pairing a known engine again updates it, and keeps the one identity`() = runBlocking {
        engine.openPairing()
        val first = app.pairing.pair(PairingLink.parse(engine.pairingLink("127.0.0.1")))
        engine.openPairing()
        val again = app.pairing.pair(PairingLink.parse(engine.pairingLink("localhost")))
        assertEquals(first.id, again.id)
        assertEquals(listOf("localhost"), app.registry.engines.value.map { it.localHost })
        assertEquals(1, app.identity.created)
    }

    @Test
    fun `a link whose fingerprint is not the server's is refused, and nothing is stored`() = runBlocking {
        engine.openPairing()
        val link = PairingLink.parse(engine.pairingLink("127.0.0.1"))
        val forged = PairingLink(link.hosts, link.port, ByteArray(32) { 1 }, link.token, link.name)
        assertFailsWith<ConnectionError.PinRejected> { app.pairing.pair(forged) }
        assertEquals(emptyList(), app.registry.engines.value)
    }

    @Test
    fun `the link's next host is tried when the first does not answer`() = runBlocking {
        engine.openPairing()
        val link = PairingLink.parse(engine.pairingLink("127.0.0.1"))
        // Nothing listens on 127.0.0.2 (refused, or no answer within the 5 s switch): the second host is the engine.
        val unreachableFirst = PairingLink(listOf("127.0.0.2", "127.0.0.1", "localhost", "LOCALHOST"), link.port, link.spkiSha256, link.token, link.name)
        val stored = withTimeout(20_000) { app.pairing.pair(unreachableFirst) }
        assertEquals("127.0.0.2", stored.localHost)
        assertEquals(unreachableFirst.hosts, stored.routes.rows.map { it.host })
        assertEquals(null, stored.remoteHost)
        assertEquals(unreachableFirst.hosts.take(3), stored.routes.snapshot().map { it.host })
    }
}

/** The connection of host [id], once [EngineConnections] created it. */
suspend fun PairingCoordinatorTest.App.connection(id: String): EngineConnection {
    waitUntil(5_000, "the connection of $id") { connections[id] != null }
    return connections[id]!!
}

/** Waits for a state matching [predicate]. */
suspend fun EngineConnection.awaitState(timeoutMs: Long = 10_000, predicate: (ConnectionState) -> Boolean): ConnectionState =
    withTimeout(timeoutMs) { state.first(predicate) }
