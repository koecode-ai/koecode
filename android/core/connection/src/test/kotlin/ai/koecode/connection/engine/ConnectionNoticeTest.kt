// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ConnectionInfo
import ai.koecode.connection.PairingFailure
import ai.koecode.connection.engine.ConnectionNotice.*
import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.*

class ConnectionNoticeTest {
    private val table = Json.parseToJsonElement(File(System.getProperty("koecode.connectionNotices")).readText()).jsonObject
    private fun JsonObject.text(name: String) = get(name)?.jsonPrimitive?.content
    private val host = ConnectionRoute.Host("a")
    private val info = ConnectionInfo(4, true, null, "", null, "client", null, capabilities = emptySet(), maxFrameBytes = 1, lastSeq = 0)

    @Test
    fun manualStopReplacesFailureUntilTheNextAttempt() {
        val projection = ConnectionPresentation()
        projection.accept(ConnectionState.Connected(host, info))
        projection.accept(ConnectionState.Unreachable(ConnectionError.Unreachable(), 1))
        projection.stopped()
        assertEquals(Disconnected, projection.notice.value)
        projection.accept(ConnectionState.Connecting(host))
        assertEquals(Reconnecting, projection.notice.value)
    }

    @Test
    fun transitions() = runTest {
        for (scenario in table.getValue("transitions").jsonArray.map { it.jsonObject }) {
            val projection = ConnectionPresentation()
            val changes = mutableListOf<ConnectionNotice>()
            val collector = backgroundScope.launch(start = CoroutineStart.UNDISPATCHED) { projection.changes.collect { changes.add(it) } }
            val expected = mutableListOf<ConnectionNotice>()
            for (step in scenario.getValue("steps").jsonArray.map { it.jsonObject }) {
                val signal = step.text("signal")
                when (signal) {
                    "attempt", "retry" -> projection.accept(ConnectionState.Connecting(host))
                    "reconnect" -> projection.accept(ConnectionState.Unreachable(ConnectionError.ClosedByHost("internal", ""), 1))
                    "abandon", "suspend" -> projection.accept(ConnectionState.Disconnected(), abandoned = signal == "abandon")
                    "connected" -> projection.accept(ConnectionState.Connected(host, info))
                    "candidate_failed", "resume_open" -> Unit
                    "unreachable", "Unreachable" -> projection.accept(ConnectionState.Unreachable(ConnectionError.Unreachable(), 1))
                    else -> projection.accept(ConnectionState.Disconnected(ConnectionError.Unpaired("", PairingFailure.entries.single {
                        it.name.replaceFirstChar(Char::lowercase) == signal
                    })))
                }
                val notice = checkNotNull(projection.notice.value)
                assertEquals(step.text("state"), when (notice) {
                    Disconnected -> "disconnected"
                    Connected -> "connected"
                    Connecting -> "connecting"
                    Reconnecting -> "reconnecting"
                    is Failed -> "failed"
                })
                assertEquals(step.text("reason"), (notice as? Failed)?.reason?.key)
                assertEquals(step.text("detail"), (notice as? Failed)?.detail?.name?.replaceFirstChar(Char::lowercase))
                if (step.getValue("announce").jsonPrimitive.boolean) expected.add(notice)
            }
            testScheduler.runCurrent()
            assertEquals(expected, changes, scenario.text("id"))
            collector.cancel()
        }
    }
}
