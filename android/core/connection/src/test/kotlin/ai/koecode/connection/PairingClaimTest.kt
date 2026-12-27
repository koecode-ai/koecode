// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.connection.koewire.ENGINE
import ai.koecode.connection.koewire.KoeWireSession
import ai.koecode.connection.koewire.acceptHello
import ai.koecode.connection.koewire.authStatus
import ai.koecode.connection.koewire.sessionContext
import ai.koecode.connection.koewire.welcome
import ai.koecode.connection.pairing.PinExchange
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.FramePipe
import ai.koecode.testing.fixtures.MtlsWebSocketServer
import ai.koecode.connection.tls.Spki
import ai.koecode.connection.tls.toHex
import ai.koecode.koewire.ClientKind
import ai.koecode.koewire.PairingClaimResult
import ai.koecode.koewire.PairingPinConfirmResult
import ai.koecode.koewire.PairingPinExchangeResult
import ai.koecode.koewire.Rpc
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.RpcResult
import ai.koecode.koewire.params
import ai.koecode.koewire.success
import java.security.SecureRandom
import java.security.cert.X509Certificate
import java.util.Base64
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeoutOrNull

class PairingClaimTest {
    private val engineCertificate = MtlsWebSocketServer.newServerCertificate("Sample-Engine").certificate
    private val engineSpki = Spki.sha256(engineCertificate)
    private val clientCertificate = MtlsWebSocketServer.newServerCertificate("KoeCode-Device").certificate

    /** What the app sees on a direct connection to the engine. */
    private val direct = PairingCertificates(server = engineCertificate, client = clientCertificate)

    /** A machine in the middle: the app sees its certificate, the engine sees the machine's client certificate. */
    private val mitmCertificate = MtlsWebSocketServer.newServerCertificate("Mitm-Server").certificate
    private val mitmClientCertificate = MtlsWebSocketServer.newServerCertificate("Mitm-Client").certificate
    private val throughMitm = PairingCertificates(server = mitmCertificate, client = clientCertificate)

    private val claimed = PairingClaimResult(
        deviceId = "9f8e7d6c-5b4a-4321-9876-0fedcba98765",
        engineCertificate = engineCertificate.encoded,
        engine = ENGINE,
    )

    private suspend fun TestScope.openUnauthenticated(pipe: FramePipe): KoeWireSession {
        launch { pipe.acceptHello(welcome(authenticated = false)) }
        return KoeWireSession.open(pipe.client, authStatus(authenticated = false), sessionContext(SessionMode.Pairing))
    }

    /** The PIN exchanges [claim] makes, to see them wiped. */
    private val exchanges = mutableListOf<PinExchange.Initiator>()

    private fun TestScope.claim(
        session: ProtocolSession,
        credential: PairingCredential,
        certificates: PairingCertificates? = direct,
        expected: ByteArray = engineSpki,
        logger: ConnectionLogger = ConnectionLogger.NONE,
    ) = async {
        runCatching {
            PairingClaim.claim(session, credential, CLIENT, expected, certificates, logger) { pin, server, client ->
                PinExchange.Initiator(pin, server, client).also { exchanges += it }
            }
        }
    }

    /** The engine's (or a machine in the middle's) side of `pairing.pin_exchange`: the client's request and its answer. */
    private class Exchange(val rpc: Rpc, val responder: PinExchange.Responder)

    /** Reads `pairing.pin_exchange` and answers it as an engine that has [pin] and sees these certificates. */
    private suspend fun FramePipe.answerExchange(pin: String, server: X509Certificate, client: X509Certificate): Exchange {
        val rpc = assertIs<Rpc>(receive().message)
        assertEquals(RpcMethods.PairingPinExchange.name, rpc.method)
        val params = rpc.params(RpcMethods.PairingPinExchange)
        val responder = PinExchange.Responder(pin, server.encoded, client.encoded, params.sid, params.share)
        send(RpcResult.success(rpc.id, RpcMethods.PairingPinExchange, PairingPinExchangeResult(share = responder.share)))
        return Exchange(rpc, responder)
    }

    /** Reads `pairing.pin_confirm`: the client's `Ta` and the call. */
    private suspend fun FramePipe.receiveConfirm(): Pair<Rpc, ByteArray> {
        val rpc = assertIs<Rpc>(receive().message)
        assertEquals(RpcMethods.PairingPinConfirm.name, rpc.method)
        return rpc to rpc.params(RpcMethods.PairingPinConfirm).confirmation
    }

    private suspend fun FramePipe.sendConfirmed(rpc: Rpc, tb: ByteArray, certificate: X509Certificate = engineCertificate) = send(
        RpcResult.success(
            rpc.id,
            RpcMethods.PairingPinConfirm,
            PairingPinConfirmResult(deviceId = claimed.deviceId, engineCertificate = certificate.encoded, engine = ENGINE, confirmation = tb),
        ),
    )

    private fun assertWiped() {
        assertTrue(exchanges.isNotEmpty(), "no PIN exchange was made")
        assertTrue(exchanges.all { it.used }, "a PIN exchange was left with its secrets")
    }

    // --- The token ----------------------------------------------------------------------------------

    @Test
    fun aTokenClaimPinsTheCertificateOfTheQr() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Token("t0k3n"), certificates = null)
        val rpc = assertIs<Rpc>(pipe.receive().message)
        assertEquals(RpcMethods.PairingClaim.name, rpc.method)
        val params = rpc.params(RpcMethods.PairingClaim)
        assertEquals("t0k3n", params.token)
        assertNull(rpc.params?.get("pin"))
        assertEquals("Pixel 9", params.deviceName)
        assertEquals(ClientKind.Android, params.client.kind)
        pipe.send(RpcResult.success(rpc.id, RpcMethods.PairingClaim, claimed))

        val result = outcome.await().getOrThrow()
        assertEquals(claimed.deviceId, result.deviceId)
        assertContentEquals(engineSpki, result.spkiSha256)
        assertEquals(ENGINE, result.engine)
        assertEquals(engineCertificate, result.certificate)
        assertTrue(exchanges.isEmpty())
        session.close()
    }

    @Test
    fun aTokenClaimWithAnotherCertificateIsRejected() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Token("t0k3n"), certificates = null, expected = Spki.sha256(mitmCertificate))
        val rpc = assertIs<Rpc>(pipe.receive().message)
        pipe.send(RpcResult.success(rpc.id, RpcMethods.PairingClaim, claimed))
        val error = assertIs<ConnectionError.PinRejected>(outcome.await().exceptionOrNull())
        assertContentEquals(engineSpki, error.presentedSpkiSha256)
        session.close()
    }

    // --- The right PIN ------------------------------------------------------------------------------

    @Test
    fun theRightPinPairsByTheExchangeWithoutSendingIt() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Pin("123456"))

        val exchange = pipe.answerExchange("123456", engineCertificate, clientCertificate)
        assertNull(exchange.rpc.params?.get("pin"))
        val params = exchange.rpc.params(RpcMethods.PairingPinExchange)
        assertEquals(PinExchange.SID_SIZE, params.sid.size)
        assertEquals(PinExchange.SHARE_SIZE, params.share.size)
        assertEquals("Pixel 9", params.deviceName)
        assertEquals(ClientKind.Android, params.client.kind)

        val (confirm, ta) = pipe.receiveConfirm()
        assertEquals(PinExchange.CONFIRMATION_SIZE, ta.size)
        val tb = assertNotNull(exchange.responder.verify(ta), "the engine rejected the right PIN")
        pipe.sendConfirmed(confirm, tb)

        val result = outcome.await().getOrThrow()
        assertEquals(claimed.deviceId, result.deviceId)
        assertEquals(engineCertificate, result.certificate)
        assertContentEquals(engineSpki, result.spkiSha256)
        assertEquals(ENGINE, result.engine)
        assertWiped()
        session.close()
    }

    @Test
    fun anEnginePinNeedsTheConnectionsCertificates() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Pin("123456"), certificates = null)
        assertIs<ConnectionError.HandshakeFailed>(outcome.await().exceptionOrNull())
        assertNull(withTimeoutOrNull(100) { pipe.receive() }, "nothing is sent without the certificates")
        session.close()
    }

    // --- A wrong PIN --------------------------------------------------------------------------------

    @Test
    fun aWrongPinIsInvalidCredentials() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Pin("000000"))
        val exchange = pipe.answerExchange("123456", engineCertificate, clientCertificate)
        val (confirm, ta) = pipe.receiveConfirm()
        assertNull(exchange.responder.verify(ta), "the engine accepted a wrong PIN")
        pipe.send(RpcResult(id = confirm.id, error = RpcError(RpcErrorCode.InvalidCredentials, "wrong pin")))

        val error = assertIs<ConnectionError.InvalidCredentials>(outcome.await().exceptionOrNull())
        assertEquals("wrong pin", error.message)
        assertWiped()
        session.close()
    }

    // --- A machine in the middle, with the right PIN ------------------------------------------------

    @Test
    fun aRelayingMachineInTheMiddleIsInvalidCredentials() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        // The app sees the machine's certificate; the engine sees the machine's client certificate.
        val outcome = claim(session, PairingCredential.Pin("123456"), certificates = throughMitm, expected = Spki.sha256(mitmCertificate))
        val exchange = pipe.answerExchange("123456", engineCertificate, mitmClientCertificate)
        val (confirm, ta) = pipe.receiveConfirm()
        assertNull(exchange.responder.verify(ta), "the engine accepted a relayed exchange")
        pipe.send(RpcResult(id = confirm.id, error = RpcError(RpcErrorCode.InvalidCredentials, "invalid credentials")))

        assertIs<ConnectionError.InvalidCredentials>(outcome.await().exceptionOrNull())
        assertWiped()
        session.close()
    }

    @Test
    fun aMachineInTheMiddleThatGuessesAWrongPinFailsTheEnginesConfirmation() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Pin("123456"), certificates = throughMitm, expected = Spki.sha256(mitmCertificate))
        // It plays the engine with a candidate PIN; without the right one it cannot make a Tb that checks.
        pipe.answerExchange("999999", mitmCertificate, clientCertificate)
        val (confirm, _) = pipe.receiveConfirm()
        pipe.sendConfirmed(confirm, ByteArray(PinExchange.CONFIRMATION_SIZE).also { SecureRandom().nextBytes(it) }, mitmCertificate)

        assertIs<ConnectionError.PairingNotVerified>(outcome.await().exceptionOrNull())
        assertWiped()
        session.close()
    }

    @Test
    fun aConfirmationThatDoesNotMatchIsNotVerified() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Pin("123456"))
        val exchange = pipe.answerExchange("123456", engineCertificate, clientCertificate)
        val (confirm, ta) = pipe.receiveConfirm()
        val tb = assertNotNull(exchange.responder.verify(ta))
        tb[0] = (tb[0].toInt() xor 1).toByte()
        pipe.sendConfirmed(confirm, tb)

        assertIs<ConnectionError.PairingNotVerified>(outcome.await().exceptionOrNull())
        assertWiped()
        session.close()
    }

    @Test
    fun anEngineCertificateThatIsNotTheOneOfTlsIsNotVerified() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        // The machine knows the PIN (it guessed right) and answers for the app's view of the connection,
        // but hands over the real engine's certificate to be pinned.
        val outcome = claim(session, PairingCredential.Pin("123456"), certificates = throughMitm, expected = Spki.sha256(mitmCertificate))
        val exchange = pipe.answerExchange("123456", mitmCertificate, clientCertificate)
        val (confirm, ta) = pipe.receiveConfirm()
        pipe.sendConfirmed(confirm, assertNotNull(exchange.responder.verify(ta)), certificate = engineCertificate)

        assertIs<ConnectionError.PairingNotVerified>(outcome.await().exceptionOrNull())
        assertWiped()
        session.close()
    }

    @Test
    fun anUnusableEngineShareIsNotVerifiedAndNotConfirmed() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Pin("123456"))
        val rpc = assertIs<Rpc>(pipe.receive().message)
        // A low-order share: the shared secret would be the neutral element whatever the PIN.
        pipe.send(RpcResult.success(rpc.id, RpcMethods.PairingPinExchange, PairingPinExchangeResult(share = ByteArray(PinExchange.SHARE_SIZE))))

        assertIs<ConnectionError.PairingNotVerified>(outcome.await().exceptionOrNull())
        assertNull(withTimeoutOrNull(100) { pipe.receive() }, "no pairing.pin_confirm after an unusable share")
        assertWiped()
        session.close()
    }

    @Test
    fun theNewErrorIsNotInvalidCredentials() {
        val error: ConnectionError = ConnectionError.PairingNotVerified("x")
        assertFalse(error is ConnectionError.InvalidCredentials)
        assertFalse(error.reconnect)
        assertFalse(error.forgetsHost)
    }

    // --- The engine's other errors ------------------------------------------------------------------

    private suspend fun TestScope.exchangeFailing(error: RpcError): ConnectionError {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Pin("000000"))
        val rpc = assertIs<Rpc>(pipe.receive().message)
        assertEquals(RpcMethods.PairingPinExchange.name, rpc.method)
        pipe.send(RpcResult(id = rpc.id, error = error))
        val failure = assertIs<ConnectionError>(outcome.await().exceptionOrNull())
        assertWiped()
        session.close()
        return failure
    }

    @Test
    fun aClosedWindowIsPairingClosed() = runTest {
        assertIs<ConnectionError.PairingClosed>(exchangeFailing(RpcError(RpcErrorCode.PairingClosed, "no window")))
    }

    @Test
    fun tooManyAttemptsKeepsTheRetryTime() = runTest {
        val error = assertIs<ConnectionError.TooManyAttempts>(
            exchangeFailing(RpcError(RpcErrorCode.RateLimited, "too many pairing attempts", retryAfterMs = 30_000)),
        )
        assertEquals(30_000, error.retryAfterMs)
    }

    @Test
    fun anotherCodeIsARefusal() = runTest {
        val error = assertIs<ConnectionError.PairingRefused>(exchangeFailing(RpcError(RpcErrorCode.Internal, "boom")))
        assertEquals("internal", error.code)
    }

    @Test
    fun aWindowClosedBeforeTheConfirmationIsPairingClosed() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Pin("123456"))
        pipe.answerExchange("123456", engineCertificate, clientCertificate)
        val (confirm, _) = pipe.receiveConfirm()
        pipe.send(RpcResult(id = confirm.id, error = RpcError(RpcErrorCode.PairingClosed, "window replaced")))
        assertIs<ConnectionError.PairingClosed>(outcome.await().exceptionOrNull())
        assertWiped()
        session.close()
    }

    // --- A cut or a cancellation halfway ------------------------------------------------------------

    @Test
    fun aConnectionLostDuringTheTokenClaimIsItsError() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Token("t"), certificates = null)
        pipe.receive()
        pipe.close()
        assertFailsWith<ConnectionError.ConnectionLost> { outcome.await().getOrThrow() }
    }

    @Test
    fun aConnectionLostDuringTheExchangeIsItsError() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Pin("123456"))
        pipe.receive()
        pipe.close()
        assertFailsWith<ConnectionError.ConnectionLost> { outcome.await().getOrThrow() }
        assertWiped()
    }

    @Test
    fun aConnectionLostBeforeTheConfirmationsAnswerIsItsError() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Pin("123456"))
        pipe.answerExchange("123456", engineCertificate, clientCertificate)
        pipe.receiveConfirm()
        pipe.close()
        assertFailsWith<ConnectionError.ConnectionLost> { outcome.await().getOrThrow() }
        assertWiped()
    }

    @Test
    fun aCancelledExchangeIsAbandoned() = runTest {
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = async {
            PairingClaim.claim(session, PairingCredential.Pin("123456"), CLIENT, engineSpki, direct, ConnectionLogger.NONE) { pin, server, client ->
                PinExchange.Initiator(pin, server, client).also { exchanges += it }
            }
        }
        pipe.answerExchange("123456", engineCertificate, clientCertificate)
        pipe.receiveConfirm()
        outcome.cancel()
        assertFailsWith<CancellationException> { outcome.await() }
        assertTrue(outcome.isCancelled)
        assertWiped()
        session.close()
    }

    // --- No PIN nor secret in the logs --------------------------------------------------------------

    private class RecordingLogger : ConnectionLogger {
        val lines = mutableListOf<String>()

        override fun log(event: String, fields: Map<String, Any?>) {
            lines += "$event ${fields.entries.joinToString { (k, v) -> "$k=${render(v)}" }}"
        }

        private fun render(value: Any?): String = when (value) {
            is ByteArray -> value.toHex()
            else -> value.toString()
        }
    }

    private fun RecordingLogger.assertNothingOf(secrets: List<ByteArray>, pin: String) {
        assertTrue(lines.isNotEmpty(), "nothing was logged")
        val encoder = Base64.getEncoder()
        val forms = secrets.flatMap { listOf(it.toHex(), it.toHex().uppercase(), encoder.encodeToString(it), encoder.withoutPadding().encodeToString(it)) }
        for (line in lines) {
            assertFalse(line.contains(pin), "the PIN is in the log: $line")
            for (form in forms) assertFalse(line.contains(form), "a secret of the exchange is in the log: $line")
        }
    }

    @Test
    fun theLogsGetNeitherThePinNorTheExchangesSecrets() = runTest {
        val pin = "482913"
        val logger = RecordingLogger()

        // A pairing that works.
        val pipe = FramePipe()
        val session = openUnauthenticated(pipe)
        val outcome = claim(session, PairingCredential.Pin(pin), logger = logger)
        val exchange = pipe.answerExchange(pin, engineCertificate, clientCertificate)
        val sid = exchange.rpc.params(RpcMethods.PairingPinExchange).sid
        val (confirm, ta) = pipe.receiveConfirm()
        val tb = assertNotNull(exchange.responder.verify(ta))
        pipe.sendConfirmed(confirm, tb)
        outcome.await().getOrThrow()
        session.close()

        // One a machine in the middle answers.
        val pipe2 = FramePipe()
        val session2 = openUnauthenticated(pipe2)
        val failed = claim(session2, PairingCredential.Pin(pin), certificates = throughMitm, logger = logger)
        val mitm = pipe2.answerExchange(pin, mitmCertificate, clientCertificate)
        val (confirm2, ta2) = pipe2.receiveConfirm()
        val tb2 = assertNotNull(mitm.responder.verify(ta2))
        pipe2.sendConfirmed(confirm2, tb2, certificate = engineCertificate)
        assertIs<ConnectionError.PairingNotVerified>(failed.await().exceptionOrNull())
        session2.close()

        // And a wrong PIN.
        val pipe3 = FramePipe()
        val session3 = openUnauthenticated(pipe3)
        val wrong = claim(session3, PairingCredential.Pin(pin), logger = logger)
        pipe3.answerExchange("111111", engineCertificate, clientCertificate)
        val (confirm3, ta3) = pipe3.receiveConfirm()
        pipe3.send(RpcResult(id = confirm3.id, error = RpcError(RpcErrorCode.InvalidCredentials, "wrong pin")))
        assertIs<ConnectionError.InvalidCredentials>(wrong.await().exceptionOrNull())
        session3.close()

        logger.assertNothingOf(listOf(sid, ta, tb, ta2, tb2, ta3), pin)
        assertTrue(logger.lines.any { it.startsWith("pairing_failed") })
        assertEquals("Pin(…)", PairingCredential.Pin(pin).toString())
        assertFalse(exchanges.any { it.toString().contains(pin) })
    }
}
