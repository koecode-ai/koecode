// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.connection.DeviceDescription
import ai.koecode.android.connection.KeystoreIdentity
import ai.koecode.android.connection.KeystoreIdentityStore
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.SessionContext
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionMode
import ai.koecode.connection.engine.ConnectionRoute
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.connection.identity.IdentityDefaults
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.tls.toHex
import ai.koecode.connection.transport.Endpoint
import ai.koecode.connection.transport.WebSocketTransport
import ai.koecode.testing.control.FakeEngineAddress
import ai.koecode.testing.control.FakeEngineArguments
import ai.koecode.testtags.PairingTestTags
import android.content.Context
import android.security.keystore.KeyProperties
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.security.interfaces.ECPublicKey
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The connection on a real Android runtime, against the fake KoeWire engine
 * running on the computer, which the emulator reaches at 10.0.2.2:
 *
 * 1. the identity in the Android Keystore (P-256, SIGN, digests SHA-256 and NONE, not exportable, CN
 *    `KoeCode-<name>`, ten years) does the mutual TLS 1.3 handshake with the engine: trust on first use,
 *    `auth_status` v4 → KoeWire `hello`/`welcome`, then again with the captured SPKI pinned;
 * 2. a `koecode://pair?…` link opened with `am start -d` pairs the app with the engine: the pairing
 *    screen ends on «paired», the engine is in the registry, and its connection comes up pinned.
 *
 * It needs the engine and its address as an instrumentation argument; without it both tests are
 * skipped. scripts/check.sh does it all with `KOECODE_CHECK_DEVICE=<serial>`; by hand:
 *
 *     scripts/fake-hosts.sh --keep-window-open
 *     ./gradlew connectedDebugAndroidTest \
 *         -Pandroid.testInstrumentationRunnerArguments.koecodeFakeEngine=10.0.2.2:8767
 *
 * The engine's window has to stay open (`--keep-window-open`) for the link to pair on every run; its
 * token is `fake-token` unless `koecodeFakeToken` says otherwise.
 */
@RunWith(AndroidJUnit4::class)
class FakeEngineTest {

    @get:Rule
    val compose = createEmptyComposeRule()

    private val context: Context = InstrumentationRegistry.getInstrumentation().targetContext
    private lateinit var endpoint: Endpoint
    private lateinit var token: String
    private val testIdentity = KeystoreIdentityStore(deviceName = { DEVICE_NAME }, alias = TEST_ALIAS)
    private val transport = WebSocketTransport()

    @Before
    fun engineGiven() {
        val arguments = InstrumentationRegistry.getArguments()
        val address = FakeEngineAddress.parse(arguments.getString(FakeEngineArguments.ENGINE))
        assumeTrue(
            "No fake engine: run scripts/fake-hosts.sh and pass -e ${FakeEngineArguments.ENGINE} 10.0.2.2:<port> (scripts/check.sh does both)",
            address != null,
        )
        endpoint = Endpoint(address!!.host, address.port)
        token = arguments.getString(ARG_TOKEN) ?: DEFAULT_TOKEN
        testIdentity.delete()
    }

    @After
    fun cleanUp() {
        testIdentity.delete()
        transport.shutdown()
    }

    @Test
    fun keystoreIdentityDoesTheMutualTlsHandshake() = runBlocking {
        val identity = testIdentity.getOrCreate() as KeystoreIdentity

        // The key: P-256 in the Keystore, never exported, SIGN with SHA-256 and NONE, no user authentication.
        assertNull("A Keystore key cannot be exported", identity.privateKey.encoded)
        assertEquals(256, (identity.certificate.publicKey as ECPublicKey).params.order.bitLength())
        val info = identity.keyInfo()
        assertEquals(KeyProperties.PURPOSE_SIGN, info.purposes and KeyProperties.PURPOSE_SIGN)
        assertTrue(info.digests.contains(KeyProperties.DIGEST_SHA256))
        assertTrue("Without NONE, Conscrypt cannot sign the TLS 1.3 handshake", info.digests.contains(KeyProperties.DIGEST_NONE))
        assertFalse(info.isUserAuthenticationRequired)
        // The certificate the Keystore issued: CN KoeCode-<name>, ten years.
        assertEquals("CN=${IdentityDefaults.commonName(DEVICE_NAME)}", identity.certificate.subjectX500Principal.name)
        val validity = identity.certificate.notAfter.time - identity.certificate.notBefore.time
        assertEquals(IdentityDefaults.VALIDITY_DAYS, TimeUnit.MILLISECONDS.toDays(validity))
        // Created once: the same identity afterwards.
        assertEquals(identity.certificate, testIdentity.getOrCreate().certificate)

        // Trust on first use (the PIN path): TLS 1.3, our certificate presented, the engine's captured.
        val first = transport.connect(endpoint, identity, ServerTrustPolicy.TrustOnFirstUse)
        val captured = try {
            assertEquals("TLSv1.3", first.tls.tlsVersion)
            assertTrue("The engine asks for the client certificate and gets it", first.tls.clientCertificateSent)
            val serverCertificate = requireNotNull(first.tls.serverCertificate) { "The trust manager captured no certificate" }
            // auth_status v4 → KoeWire: hello, then welcome {authenticated: false} for a device it does not know.
            val session = ProtocolOpener().open(first, pairingContext(serverCertificate))
            try {
                assertEquals(5L, session.host.protocolVersion)
                assertFalse(session.host.authenticated)
                assertNotNull(session.host.engine)
            } finally {
                session.close()
            }
            first.tls.serverSpkiSha256!!
        } finally {
            first.close()
        }

        // Pinned (a QR link's fp, or a paired engine): the same engine passes, by its SPKI only.
        val pinned = transport.connect(endpoint, identity, ServerTrustPolicy.Pinned(captured))
        try {
            assertEquals("TLSv1.3", pinned.tls.tlsVersion)
            assertTrue(pinned.tls.clientCertificateSent)
            assertEquals(captured.toHex(), pinned.tls.serverSpkiSha256!!.toHex())
        } finally {
            pinned.close()
        }
    }

    @Test
    fun pairsByALinkOpenedWithAmStart() {
        val graph = context.appGraph
        // The engine's SPKI, for the link's fp (as the engine's QR carries it), taken with a throwaway identity.
        val fp = runBlocking { engineSpki() }
        // A previous run left it paired: unpair it, so that this run pairs from scratch.
        runBlocking { graph.registry.engines.value.filter { it.spkiPin == fp }.forEach { graph.connections.unpair(it.id) } }

        val link = "koecode://pair?h=${endpoint.host}&p=${endpoint.port}&fp=$fp&t=$token"
        amStart(link)

        // A link from outside pairs only once the user confirms who it pairs with.
        compose.waitUntil(PAIRING_TIMEOUT_MS) { compose.onAllNodesWithTag(PairingTestTags.CONFIRM_LINK).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithTag(PairingTestTags.CONFIRM_LINK).performClick()

        compose.waitUntil(PAIRING_TIMEOUT_MS) {
            val failed = compose.onAllNodesWithTag(PairingTestTags.FAILED).fetchSemanticsNodes().isNotEmpty()
            check(!failed) { "Pairing by link failed (see logcat, tag KoeConnection)" }
            compose.onAllNodesWithTag(PairingTestTags.PAIRED).fetchSemanticsNodes().isNotEmpty()
        }

        val engine = graph.registry.engines.value.single { it.spkiPin == fp }
        try {
            assertEquals(endpoint.host, engine.localHost)
            assertEquals(endpoint.port, engine.port)
            assertNotNull("The engine gave this device an id", engine.deviceId)
            assertTrue(graph.identity.exists())

            // Its EngineConnection reconnects with the Keystore identity and the pinned SPKI, now authenticated.
            val connected = runBlocking {
                withTimeout(CONNECT_TIMEOUT_MS) {
                    val connection = graph.connections.connections.first { it[engine.id] != null }.getValue(engine.id)
                    connection.state.first { it is ConnectionState.Connected } as ConnectionState.Connected
                }
            }
            assertEquals(ConnectionRoute.Host(endpoint.host), connected.route)
            assertTrue(connected.info.authenticated)
            assertEquals(engine.deviceId, connected.info.deviceId)
        } finally {
            runBlocking { graph.connections.unpair(engine.id) }
        }
    }

    /** Opens [link] the way another app or `adb shell am start -d` does: a VIEW intent from the shell. */
    private fun amStart(link: String) {
        // UiAutomation runs the command without a shell, so the link's `&` need no quoting.
        val text = shell("am start -W -a android.intent.action.VIEW -d $link ${context.packageName}")
        check("Error" !in text) { "am start failed: $text" }
    }

    private suspend fun engineSpki(): String {
        val connection = transport.connect(endpoint, testIdentity.getOrCreate(), ServerTrustPolicy.TrustOnFirstUse)
        try {
            return connection.tls.serverSpkiSha256!!.toHex()
        } finally {
            connection.close()
            testIdentity.delete()
        }
    }

    private fun pairingContext(serverCertificate: java.security.cert.X509Certificate) = SessionContext(
        client = DeviceDescription.of(context),
        mode = SessionMode.Pairing,
        continuity = SessionContinuity(),
        serverCertificate = serverCertificate,
    )

    private companion object {
        const val ARG_TOKEN = "koecodeFakeToken"
        const val DEFAULT_TOKEN = "fake-token"
        const val TEST_ALIAS = "koecode-instrumented-test"
        const val DEVICE_NAME = "Instrumented test"
        const val PAIRING_TIMEOUT_MS = 30_000L
        const val CONNECT_TIMEOUT_MS = 30_000L
    }
}
