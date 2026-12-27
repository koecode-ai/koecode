// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.connection.koewire.authStatus
import ai.koecode.connection.transport.TransportClose
import ai.koecode.connection.transport.TransportException
import ai.koecode.koewire.AuthStatusReason
import ai.koecode.koewire.CloseCode
import java.io.File
import java.io.IOException
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

class ConnectionSignalsTest {
    private val table = Json.parseToJsonElement(File(System.getProperty("koecode.connectionNotices")).readText()).jsonObject
    private fun rows(name: String) = table.getValue(name).jsonArray.map { it.jsonObject }
    private fun JsonObject.text(name: String) = getValue(name).jsonPrimitive.content
    private val texts = listOf("revoked", "update the app", "no_certificate", "network changed", "sin conexión")

    private fun checkError(expected: String, error: ConnectionError) {
        if (expected == "reconnect") {
            assertNull(error.reason)
            assertTrue(error.reconnect)
            assertFalse(error.forgetsHost)
        } else {
            assertEquals(expected, error.reason?.key)
            val row = rows("reasons").single { it.text("key") == expected }
            assertEquals(row.getValue("auto_retry").jsonPrimitive.boolean, error.reconnect)
        }
    }

    @Test
    fun allCloseCodesWithAndWithoutVersionEvidence() {
        val rows = rows("close")
        assertEquals(CloseCode.knownCases.toSet(), rows.map { CloseCode.of(it.text("code")) }.toSet())
        for (row in rows) for (text in texts) {
            val code = CloseCode.of(row.text("code"))
            checkError(row.text("outcome"), ConnectionError.fromClose(code, text))
            checkError(
                row["engine_older"]?.jsonPrimitive?.content ?: row.text("outcome"),
                ConnectionError.fromClose(code, text, ProtocolSide.Engine),
            )
        }
    }

    @Test
    fun allAuthReasonsForBothModesAndOverlappingVersions() {
        val rows = rows("auth_status")
        assertEquals(AuthStatusReason.knownCases.toSet(), rows.map { AuthStatusReason.of(it.text("code")) }.toSet())
        for (row in rows) for (mode in SessionMode.entries) for (text in texts) {
            val status = authStatus(false, 7).copy(reason = AuthStatusReason.of(row.text("code")), appVersion = text)
            assertEquals(AuthDecision.Authenticated, status.copy(authenticated = true).decision(mode))
            val field = if (mode == SessionMode.Pairing && "during_pairing" in row) "during_pairing" else "outcome"
            val decision = status.decision(mode)
            when (val expected = row.text(field)) {
                "continue_pairing" -> assertEquals(AuthDecision.ContinuePairing, decision)
                "continue_session" -> assertEquals(AuthDecision.ContinueSession, decision)
                else -> checkError(expected, assertIs<AuthDecision.Refused>(decision).error)
            }
            checkError("update_engine", assertIs<AuthDecision.Refused>(status.copy(protocolVersion = 4).decision(mode)).error)
            checkError("update_app", assertIs<AuthDecision.Refused>(status.copy(minProtocolVersion = 6).decision(mode)).error)
        }
    }

    @Test
    fun systemAndTransportCannotImpersonateAnEngineRefusal() {
        for (text in texts) {
            val cause = IOException(text)
            val failures = listOf(
                TransportException.Unreachable(cause), TransportException.ServerRejected(null, cause),
                TransportException.HandshakeFailed(cause), TransportException.UpgradeRefused(401),
                TransportException.Failed(cause), TransportException.NotConnected(),
            )
            for (failure in failures) checkError("unreachable", ConnectionError.fromTransport(failure))
            checkError("unreachable", ConnectionError.fromTransportClose(TransportClose.ByServer(1008, text)))
            checkError("unreachable", ConnectionError.fromTransportClose(TransportClose.Failure(cause)))
            checkError("reconnect", ConnectionError.ConnectionLost(text, signal = LossSignal.NetworkChanged))
            val stopped = ConnectionError.fromTransportClose(TransportClose.ByClient)
            assertFalse(stopped.reconnect)
            assertNull(stopped.reason)
            checkError("unreachable", ConnectionError.fromTransportClose(TransportClose.KeepAliveTimeout(Long.MAX_VALUE)))
        }
    }
}
