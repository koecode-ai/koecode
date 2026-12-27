// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.connection.koewire.KoeWireSession
import ai.koecode.connection.koewire.acceptHello
import ai.koecode.connection.koewire.authStatus
import ai.koecode.connection.koewire.sessionContext
import ai.koecode.connection.testing.FramePipe
import ai.koecode.koewire.AuthStatusReason
import ai.koecode.koewire.Close
import ai.koecode.koewire.CloseCode
import ai.koecode.koewire.SessionRemoved
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest

class ProtocolOpenerTest {
    @Test
    fun versionsPrecedeCertificateRefusalEvenWithAnUnknownNewFrameShape() = runTest {
        for (malformed in listOf(false, true)) {
            val pipe = FramePipe()
            if (malformed) {
                pipe.sendBytes("""{"type":"auth_status","protocol_version":7,"min_protocol_version":6}""".encodeToByteArray())
            } else {
                pipe.send(authStatus(false, 7).copy(minProtocolVersion = 6, reason = AuthStatusReason.NoCertificate))
            }
            val error = assertFailsWith<ConnectionError.ProtocolIncompatible> {
                ProtocolOpener().open(pipe.client, sessionContext())
            }
            assertEquals(ProtocolSide.App, error.older)
            assertNull(pipe.poll())
        }
    }

    @Test
    fun aTrustedFirstCloseStopsRetryRegardlessOfItsText() = runTest {
        for (text in listOf("temporary network failure", "update the app")) {
            val pipe = FramePipe()
            pipe.send(Close(CloseCode.Revoked, text))
            val error = assertFailsWith<ConnectionError.Unpaired> { ProtocolOpener().open(pipe.client, sessionContext()) }
            assertFalse(error.reconnect)
            assertTrue(error.forgetsHost)
        }
    }

    @Test
    fun aCurrentAuthStatusGoesThroughKoeWire() = runTest {
        val pipe = FramePipe()
        launch {
            pipe.send(authStatus())
            pipe.acceptHello()
        }
        val session = ProtocolOpener().open(pipe.client, sessionContext())
        assertIs<KoeWireSession>(session)
        assertEquals(5, session.host.protocolVersion)
        session.close()
    }

    @Test
    fun aHostOlderThanKoeWireIsIncompatibleAndDoesNotReconnect() = runTest {
        val pipe = FramePipe()
        pipe.send(authStatus(version = 4))
        val error = assertFailsWith<ConnectionError.ProtocolIncompatible> { ProtocolOpener().open(pipe.client, sessionContext()) }
        assertFalse(error.reconnect)
        assertFalse(error.forgetsHost)
        assertTrue(pipe.isClosed)
        assertNull(pipe.poll(), "nothing sent to a host the app cannot speak to")
        assertEquals(ProtocolSide.Engine, error.older)
    }

    @Test
    fun anOlderAuthStatusThatDoesNotReadAsKoeWireIsStillIncompatible() = runTest {
        // Booleans as 0/1: not a valid KoeWire auth_status, but its version is readable.
        val quirky = """{"type":"auth_status","authenticated":1,"protocol_version":2,"min_protocol_version":1}""".encodeToByteArray()
        val pipe = FramePipe()
        pipe.sendBytes(quirky)
        assertFailsWith<ConnectionError.ProtocolIncompatible> { ProtocolOpener().open(pipe.client, sessionContext()) }
        assertTrue(pipe.isClosed)
    }

    @Test
    fun aFirstFrameOtherThanAuthStatusIsAProtocolViolation() = runTest {
        val pipe = FramePipe()
        pipe.send(SessionRemoved(sessionId = "s1"), seq = 1)
        assertFailsWith<ConnectionError.ProtocolViolation> { ProtocolOpener().open(pipe.client, sessionContext()) }
        assertTrue(pipe.isClosed)
    }

    @Test
    fun noAuthStatusInTimeIsALostConnectionNotAHostFault() = runTest {
        val pipe = FramePipe()
        val error = assertFailsWith<ConnectionError.ConnectionLost> { ProtocolOpener().open(pipe.client, sessionContext()) }
        assertFalse(error.hostFault)
        assertTrue(pipe.isClosed)
    }

    @Test
    fun aConnectionClosedBeforeAuthStatusIsLost() = runTest {
        val pipe = FramePipe()
        pipe.close()
        assertFailsWith<ConnectionError.ConnectionLost> { ProtocolOpener().open(pipe.client, sessionContext()) }
    }

    @Test
    fun anUnexpectedFailureClosesTheChannelToo() = runTest {
        var closed = false
        val broken = object : FrameChannel {
            override val incoming = flow<ByteArray> { throw IllegalStateException("broken transport") }
            override suspend fun send(frame: ByteArray) = Unit
            override fun close() {
                closed = true
            }
        }
        assertFailsWith<IllegalStateException> { ProtocolOpener().open(broken, sessionContext()) }
        assertTrue(closed)
    }
}
