// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.connection.ConnectionError
import ai.koecode.connection.CallException
import ai.koecode.connection.PairingCertificates
import ai.koecode.connection.PairingClaim
import ai.koecode.connection.PairingCredential
import ai.koecode.connection.SessionMode
import ai.koecode.connection.SessionState
import ai.koecode.connection.call
import ai.koecode.connection.pairing.PinExchange
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.tls.Spki
import ai.koecode.connection.tls.toHex
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PairingPinConfirmParams
import ai.koecode.koewire.PairingPinExchangeParams
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import java.io.File
import java.net.URI
import java.net.URLDecoder
import kotlin.io.path.createTempDirectory
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.runBlocking

/**
 * Pairing with an engine over real mutual TLS against the fake
 * engine: `auth_status pairing_required` → `hello` → `welcome {authenticated: false}` →
 * `pairing.claim` (token) or `pairing.pin_exchange` → `pairing.pin_confirm` (PIN, CPace bound to the
 * certificates of the connection) → the certificate checked → reconnect pinned.
 */
class KoeWirePairingTest {
    private val harnesses = mutableListOf<EngineHarness>()

    private fun harness(engine: FakeEngine = FakeEngine().start()) = EngineHarness(engine).also { harnesses += it }

    @AfterTest
    fun tearDown() = harnesses.forEach { it.close() }

    private fun query(link: String): Map<String, String> =
        URI(link).rawQuery.split('&').associate { it.substringBefore('=') to URLDecoder.decode(it.substringAfter('='), Charsets.UTF_8) }

    @Test
    fun aTokenFromTheLinkPairsWithTheFpPinnedFromTheFirstByte() = runBlocking {
        val h = harness()
        h.engine.openPairing()
        val link = query(h.engine.pairingLink("127.0.0.1"))
        val fp = assertNotNull(Spki.parsePin(link.getValue("fp")))
        assertContentEquals(h.engine.spkiSha256, fp)

        // Pinned to the fp from the start: no trust on first use with a QR.
        val session = h.open(ServerTrustPolicy.Pinned(fp), SessionMode.Pairing)
        assertFalse(session.host.authenticated)
        assertNull(session.host.deviceId)
        val outcome = PairingClaim.claim(session, PairingCredential.Token(link.getValue("t")), CLIENT, fp)
        session.close()

        assertContentEquals(h.engine.spkiSha256, outcome.spkiSha256)
        assertEquals(h.engine.engine, outcome.engine)
        val device = h.engine.devices.all().single()
        assertEquals(outcome.deviceId, device.deviceId)
        assertEquals("Pixel 9", device.name)
        assertEquals(Spki.sha256(h.identity.certificate).toHex(), device.spkiSha256, "the engine trusts this identity's key")
        assertNull(h.engine.pairingWindow, "the token is single-use")

        // Reconnect pinned: the engine knows the device now.
        val paired = h.open(ServerTrustPolicy.Pinned(outcome.spkiSha256))
        assertTrue(paired.host.authenticated)
        assertEquals(outcome.deviceId, paired.host.deviceId)
        assertEquals(h.engine.engine.engineId, paired.host.engine?.engineId)
    }

    @Test
    fun aPinPairsWithTheFingerprintOfTheHandshakeChecked() = runBlocking {
        val h = harness()
        val window = h.engine.openPairing()
        // Unknown host kind before auth_status: TLS 1.2 or 1.3, trust on first use.
        val session = h.open(ServerTrustPolicy.TrustOnFirstUse, SessionMode.Pairing)
        val captured = assertNotNull(h.lastTls?.serverCertificate)
        // What the screen shows to compare with the engine's own.
        assertEquals(Spki.shortFingerprint(h.engine.certificate.certificate), Spki.shortFingerprint(captured))

        val outcome = PairingClaim.claim(session, PairingCredential.Pin(window.pin), CLIENT, Spki.sha256(captured), h.lastCertificates)
        assertContentEquals(h.engine.spkiSha256, outcome.spkiSha256)
        val device = h.engine.devices.all().single()
        assertEquals(device.deviceId, outcome.deviceId)
        assertEquals(Spki.sha256(h.identity.certificate).toHex(), device.spkiSha256, "the engine trusts the certificate of the exchange")
        assertNull(h.engine.pairingWindow, "the PIN pairs one device")
        // The PIN never travels: no frame of the client carries it.
        val pin = window.pin.toByteArray(Charsets.US_ASCII)
        val sent = h.engine.connections.flatMap { it.received }.map { it.encode() }
        assertTrue(sent.isNotEmpty() && sent.none { it.contains(pin) }, "the PIN is not on the wire")
    }

    @Test
    fun aPinIsRefusedWhenTheClientSawAnotherServerCertificate(): Unit = runBlocking {
        // A machine in the middle: the client's TLS showed another certificate than the engine's own, so the
        // two sides bind the PIN to different certificates and the engine refuses the confirmation.
        val h = harness()
        val window = h.engine.openPairing()
        val session = h.open(ServerTrustPolicy.TrustOnFirstUse, SessionMode.Pairing)
        val other = PairingCertificates(server = FakeEngine().certificate.certificate, client = h.identity.certificate)
        val error = assertFailsWith<ConnectionError.InvalidCredentials> {
            PairingClaim.claim(session, PairingCredential.Pin(window.pin), CLIENT, assertNotNull(h.lastTls?.serverSpkiSha256), other)
        }
        assertFalse(error.reconnect)
        assertTrue(h.engine.devices.all().isEmpty())
        assertNotNull(h.engine.pairingWindow, "a failed attempt leaves the window open")
    }

    @Test
    fun aConfirmedPinWithACertificateThatIsNotTheOneOfTheHandshakeIsNotVerified() = runBlocking {
        val h = harness()
        val window = h.engine.openPairing()
        h.engine.claimCertificate = FakeEngine().certificate.certificate
        val session = h.open(ServerTrustPolicy.TrustOnFirstUse, SessionMode.Pairing)
        val error = assertFailsWith<ConnectionError.PairingNotVerified> {
            PairingClaim.claim(session, PairingCredential.Pin(window.pin), CLIENT, assertNotNull(h.lastTls?.serverSpkiSha256), h.lastCertificates)
        }
        assertFalse(error.reconnect)
    }

    @Test
    fun aTokenClaimWithACertificateThatIsNotTheFpIsRejected() = runBlocking {
        val h = harness()
        h.engine.openPairing()
        val link = query(h.engine.pairingLink("127.0.0.1"))
        val fp = assertNotNull(Spki.parsePin(link.getValue("fp")))
        h.engine.claimCertificate = FakeEngine().certificate.certificate
        val session = h.open(ServerTrustPolicy.Pinned(fp), SessionMode.Pairing)
        val error = assertFailsWith<ConnectionError.PinRejected> {
            PairingClaim.claim(session, PairingCredential.Token(link.getValue("t")), CLIENT, fp)
        }
        assertTrue(error.reconnect, "a paired engine would retry it; pairing shows it and stops")
    }

    @Test
    fun pairingClaimDoesNotTakeAPin() = runBlocking {
        val h = harness()
        val window = h.engine.openPairing()
        val session = h.open(ServerTrustPolicy.TrustOnFirstUse, SessionMode.Pairing)
        // The old shape, {pin, device_name}: KoeWire's pairing.claim has a token only.
        val error = assertFailsWith<CallException.Remote> { session.call(RpcMethods.PairingClaim.name, mapOf("pin" to KoeValue.Str(window.pin), "device_name" to KoeValue.Str("Pixel 9"))) }
        assertEquals(RpcErrorCode.InvalidParams, error.code)
        assertTrue(h.engine.devices.all().isEmpty())
    }

    @Test
    fun aSecondExchangeOnTheSameConnectionAbandonsBoth() = runBlocking {
        val h = harness()
        val window = h.engine.openPairing()
        val session = h.open(ServerTrustPolicy.TrustOnFirstUse, SessionMode.Pairing)
        fun exchange() = PinExchange.Initiator(window.pin, h.lastCertificates.server.encoded, h.identity.certificate.encoded).let {
            PairingPinExchangeParams(sid = it.sessionId, share = it.share, deviceName = "Pixel 9", client = CLIENT.toClientInfo())
        }
        session.call(RpcMethods.PairingPinExchange, exchange())
        val second = assertFailsWith<CallException.Remote> { session.call(RpcMethods.PairingPinExchange, exchange()) }
        assertEquals(RpcErrorCode.InvalidParams, second.code)
        // Nothing is pending any more: a confirmation has no exchange to settle.
        val confirm = assertFailsWith<CallException.Remote> {
            session.call(RpcMethods.PairingPinConfirm, PairingPinConfirmParams(confirmation = ByteArray(PinExchange.CONFIRMATION_SIZE)))
        }
        assertEquals(RpcErrorCode.InvalidParams, confirm.code)
        assertTrue(h.engine.devices.all().isEmpty())
    }

    @Test
    fun aWrongPinIsInvalidCredentialsAndTooManyAreRateLimited() = runBlocking {
        val h = harness(FakeEngine(maxPairingAttempts = 2).start())
        val window = h.engine.openPairing(pin = "111111")
        val session = h.open(ServerTrustPolicy.TrustOnFirstUse, SessionMode.Pairing)
        val spki = assertNotNull(h.lastTls?.serverSpkiSha256)
        repeat(2) {
            val error = assertFailsWith<ConnectionError.InvalidCredentials> {
                PairingClaim.claim(session, PairingCredential.Pin("222222"), CLIENT, spki, h.lastCertificates)
            }
            assertFalse(error.reconnect)
        }
        val limited = assertFailsWith<ConnectionError.TooManyAttempts> {
            PairingClaim.claim(session, PairingCredential.Pin(window.pin), CLIENT, spki, h.lastCertificates)
        }
        assertEquals(30_000, limited.retryAfterMs)
        assertTrue(h.engine.devices.all().isEmpty())
        assertEquals(SessionState.Open, session.state.value, "a refused claim does not end the connection")
    }

    @Test
    fun aClosedWindowIsPairingClosed() = runBlocking {
        val h = harness()
        val session = h.open(ServerTrustPolicy.TrustOnFirstUse, SessionMode.Pairing)
        val error = assertFailsWith<ConnectionError.PairingClosed> {
            PairingClaim.claim(session, PairingCredential.Pin("123456"), CLIENT, assertNotNull(h.lastTls?.serverSpkiSha256), h.lastCertificates)
        }
        assertFalse(error.reconnect)
    }

    @Test
    fun anUnpairedDeviceOnAPairedConnectionUnpairsOnlyThatHost() = runBlocking {
        val h = harness()
        val error = assertFailsWith<ConnectionError.Unpaired> { h.open() }
        assertTrue(error.forgetsHost)
        assertFalse(error.reconnect)
    }

    @Test
    fun aDevicePairedInOneRunOfTheEngineIsKnownInTheNext() = runBlocking {
        // What scripts/fake-hosts.sh --state-dir does: the same certificate and devices file in both runs.
        val dir = createTempDirectory("fake-engine").toFile()
        try {
            val first = FakeEngine(devices = FileDeviceStore(File(dir, "devices.json"))).start()
            val identity = harness(first).run {
                pairByPin()
                identity
            }
            first.close()
            val second = FakeEngine(engine = first.engine, certificate = first.certificate, devices = FileDeviceStore(File(dir, "devices.json"))).start()
            val session = EngineHarness(second, identity = identity).also { harnesses += it }.open()
            assertTrue(session.host.authenticated)
        } finally {
            dir.deleteRecursively()
        }
    }

    @Test
    fun pairingAgainUpdatesTheDeviceInsteadOfDuplicatingIt() = runBlocking {
        val h = harness()
        h.pairByPin()
        val session = h.open()
        session.close()
        // The same identity pairs again (a new window): still one device for it.
        val window = h.engine.openPairing()
        val pairing = h.open(ServerTrustPolicy.TrustOnFirstUse, SessionMode.Pairing)
        assertTrue(pairing.host.authenticated, "a known device is authenticated even when it comes to pair")
        PairingClaim.claim(pairing, PairingCredential.Pin(window.pin), CLIENT, assertNotNull(h.lastTls?.serverSpkiSha256), h.lastCertificates)
        assertEquals(1, h.engine.devices.all().size)
    }
}

/** Whether [part] appears in these bytes. */
private fun ByteArray.contains(part: ByteArray): Boolean =
    (0..size - part.size).any { i -> part.indices.all { this[i + it] == part[it] } }
