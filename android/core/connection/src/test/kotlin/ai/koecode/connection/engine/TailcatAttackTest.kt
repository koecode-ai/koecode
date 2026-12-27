// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.tailcatAddress
import ai.koecode.connection.transport.LoopbackTunnel
import ai.koecode.connection.transport.WebSocketTransport
import ai.koecode.testing.fixtures.MtlsWebSocketServer
import java.io.File
import java.util.Base64
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString

/**
 * Attacker cases on the client side of a Tailcat route: a link whose `tc` leads to another engine, the
 * secrets of the route kept out of the connection log, and no code outside the tests able to trust a
 * test relay.
 */
class TailcatAttackTest {
    private val servers = mutableListOf<MtlsWebSocketServer>()

    @AfterTest
    fun tearDown() = servers.forEach { it.close() }

    /** A TLS server that counts the WebSocket sessions it opens and every message it receives. */
    private class Recording {
        val opened = AtomicInteger()
        val received = CopyOnWriteArrayList<String>()
    }

    private fun server(recording: Recording): MtlsWebSocketServer = MtlsWebSocketServer {
        object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                recording.opened.incrementAndGet()
            }
            override fun onMessage(webSocket: WebSocket, text: String) {
                recording.received += text
            }
            override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                recording.received += bytes.utf8()
            }
        }
    }.start().also { servers += it }

    private class RecordingLogger : ConnectionLogger {
        val lines = CopyOnWriteArrayList<String>()
        override fun log(event: String, fields: Map<String, Any?>) {
            lines += "$event $fields"
        }
    }

    @Test
    fun aLinkWhoseTcLeadsToAnotherEngineSendsNoTokenAndNoKoeWire() = runBlocking {
        val real = server(Recording())
        val attacker = Recording()
        val attackerServer = server(attacker)
        val token = "pairing-token-" + "z".repeat(20)
        val tc = tailcatAddress()
        // The link of the real engine (its fp), with a `tc` that leads to the attacker's engine and no LAN host.
        val link = PairingLink(hosts = emptyList(), port = 8765, spkiSha256 = real.spkiSha256, token = token, name = null, tailcat = tc)
        val tunnel = LoopbackTunnel(attackerServer.port)
        val identity = InMemoryIdentityStore().also { it.getOrCreate() }
        val registry = EngineRegistry(InMemoryPairedEngineStore(), identity)
        val dialer = TransportDialer(WebSocketTransport(), identity, tunnels = TailcatTunnels { tunnel })
        val log = RecordingLogger()
        val coordinator = PairingCoordinator(registry, dialer, ProtocolOpener(), client = { CLIENT }, logger = log)

        val error = assertFailsWith<ConnectionError.PinRejected> { withTimeout(30_000) { coordinator.pair(link) } }
        assertTrue(tunnel.opened.get() >= 1, "the tunnel was dialled: $error")
        assertEquals(0, attacker.opened.get(), "no WebSocket session opened on the attacker's engine")
        assertTrue(attacker.received.isEmpty(), "no KoeWire message reached the attacker: ${attacker.received}")
        assertTrue(registry.engines.value.isEmpty(), "nothing paired")
        val text = log.lines.joinToString("\n")
        assertFalse(text.contains(token), "the token in the log")
        assertFalse(text.contains(tc), "the address in the log")
    }

    @Test
    fun theRouteSecretsNeverShowInTextOrLog() {
        val tc = tailcatAddress()
        val key = NodeKey.generate()
        val route = RemoteRoute(tc, key)
        val raw = key.rawCopy()
        val forms = listOf(
            tc,
            raw.joinToString("") { "%02x".format(it) },
            Base64.getEncoder().encodeToString(raw),
            Base64.getUrlEncoder().withoutPadding().encodeToString(raw),
        )
        val texts = listOf(route.toString(), key.toString(), TailcatRoute(tc, key).toString(), key.privateKey.toString())
        for (text in texts) for (secret in forms) assertFalse(text.contains(secret), "a secret in «$text»")
    }

    /**
     * The fork trusts a relay with a test certificate only when [io.tailcat.InsecureRelayTrust] is on, and that
     * object is internal to the fork. No source of the app or of its modules (what a release is built from)
     * may name it or reach it by reflection: only test source sets turn it on.
     */
    @Test
    fun noReleaseSourceCanTrustATestRelay() {
        val root = File("../..").canonicalFile
        assertTrue(File(root, "settings.gradle.kts").isFile, "not the android folder: $root")
        val mainSources = root.walk()
            .onEnter { it.name != "build" && it.name != ".gradle" && !(it.parentFile?.name == "src" && it.name.contains("test", ignoreCase = true)) }
            .filter { it.isFile && it.extension in setOf("kt", "kts", "java", "xml") && "/src/" in it.path }
            .filter { !it.path.startsWith(File(root, "third_party/tailcat-kotlin").path) }
            .toList()
        assertTrue(mainSources.size > 100, "found only ${mainSources.size} sources")
        val forbidden = listOf("enabledForTests", "EnabledForTests", "io.tailcat.InsecureRelayTrust", "insecureForTests = true")
        val offenders = mainSources.flatMap { file ->
            val text = file.readText()
            forbidden.filter { it in text }.map { "${file.relativeTo(root)}: $it" }
        }
        assertTrue(offenders.isEmpty(), "release sources that can trust a test relay: $offenders")
        // The fork's own sources read the switch only through allows(), never set it.
        val fork = File(root, "third_party/tailcat-kotlin/src")
        val forkMain = fork.walk().onEnter { it == fork || !it.name.contains("Test") }.filter { it.isFile && it.extension == "kt" }.toList()
        assertTrue(forkMain.any { it.name == "InsecureRelayTrust.kt" }, "the fork's switch was not found")
        val setters = forkMain.filter { it.name != "InsecureRelayTrust.kt" && "enabledForTests" in it.readText() }
        assertTrue(setters.isEmpty(), "fork sources that touch the switch: $setters")
    }
}
