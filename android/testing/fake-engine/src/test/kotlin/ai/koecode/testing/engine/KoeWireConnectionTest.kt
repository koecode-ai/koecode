// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.SessionEvent
import ai.koecode.connection.SessionState
import ai.koecode.connection.call
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.next
import ai.koecode.connection.testing.waitUntil
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.transport.Endpoint
import ai.koecode.connection.transport.TransportConfig
import ai.koecode.koewire.Capability
import ai.koecode.koewire.ChatWatchParams
import ai.koecode.koewire.EngineNotice
import ai.koecode.koewire.EngineNoticeLevel
import ai.koecode.koewire.EnginePingParams
import ai.koecode.koewire.Frame
import ai.koecode.koewire.Resync
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionListParams
import ai.koecode.testing.scenario.catalogText
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking

/**
 * A paired KoeWire connection against the fake engine over real mutual TLS: reconnection pinned,
 * another server, keep-alive, resync, revocation, call failures and the fixtures.
 */
class KoeWireConnectionTest {
    private val harnesses = mutableListOf<EngineHarness>()

    private suspend fun paired(
        engine: FakeEngine = FakeEngine().start(),
        transportConfig: TransportConfig = TransportConfig(),
    ): EngineHarness = EngineHarness(engine, transportConfig).also {
        harnesses += it
        it.pairByPin()
    }

    @AfterTest
    fun tearDown() = harnesses.forEach { it.close() }

    private fun notice(n: Int) = EngineNotice(level = EngineNoticeLevel.Info, message = catalogText("session_action_failed", "error" to "notice $n"))

    // --- Reconnection and the pin ---------------------------------------------------------------------

    @Test
    fun aDroppedConnectionReconnectsPinnedAsTheSameDevice() = runBlocking {
        val h = paired()
        val first = h.open()
        h.engine.dropConnections()
        waitUntil(what = "the session to close") { first.state.value is SessionState.Closed }
        val error = assertIs<ConnectionError>((first.state.value as SessionState.Closed).error)
        assertTrue(error.reconnect, "a dropped connection is retried: $error")

        val second = h.open(ServerTrustPolicy.Pinned(h.engine.spkiSha256))
        assertTrue(second.host.authenticated)
        assertEquals(first.host.deviceId, second.host.deviceId)
        assertEquals(2, h.engine.connections.count { it.authenticated })
    }

    @Test
    fun anotherServerIsRejectedByThePin() = runBlocking {
        val h = paired()
        val impostor = FakeEngine(engine = h.engine.engine).start()
        try {
            val error = assertFailsWith<ConnectionError.PinRejected> {
                h.connectSocket(h.pinned, to = Endpoint("127.0.0.1", impostor.port))
            }
            assertContentEquals(impostor.spkiSha256, error.presentedSpkiSha256)
            assertTrue(error.reconnect, "retried: another server at the address must not unpair the host")
            assertTrue(impostor.connections.isEmpty(), "no WebSocket is opened with a server that is not the pinned one")
        } finally {
            impostor.close()
        }
    }

    // --- Keep-alive -----------------------------------------------------------------------------------

    @Test
    fun theEnginesPongsKeepAQuietConnectionAlive() = runBlocking {
        // Pings every 100 ms, dead after 600 ms without traffic: 2 s without a single frame.
        val h = paired(transportConfig = TransportConfig(pingIntervalMs = 100, idleTimeoutMs = 600, keepAliveCheckMs = 50))
        val session = h.open()
        delay(2_000)
        assertEquals(SessionState.Open, session.state.value)
        assertTrue(session.call(RpcMethods.EnginePing, EnginePingParams()).ts > 0)
    }

    // --- Events and resync ----------------------------------------------------------------------

    @Test
    fun eventsCarryTheirSeqAndANewSessionResyncsFromTheLast() = runBlocking {
        val h = paired()
        val first = h.open()
        val events = h.collect(first)
        repeat(3) { h.engine.emit(notice(it + 1)) }
        val seqs = (1..3).map { assertIs<SessionEvent.Event>(events.next()).seq }
        assertEquals(listOf(1L, 2L, 3L), seqs)
        assertEquals(3, h.continuity.lastSeq)
        first.close()

        // Missed while disconnected.
        h.engine.emit(notice(4))
        h.engine.emit(notice(5))

        val second = h.open()
        val replayed = h.collect(second)
        assertEquals(listOf(4L, 5L), (1..2).map { assertIs<SessionEvent.Event>(replayed.next()).seq })
        assertEquals(SessionEvent.Resynced(lastSeq = 5, replayed = 2, gap = false), replayed.next())
        val resync = h.engine.connections.last().received.map { it.message }.filterIsInstance<Resync>().single()
        assertEquals(3, resync.lastSeq)
        assertEquals(5, h.continuity.lastSeq)

        // And live again.
        h.engine.emit(notice(6))
        assertEquals(6, assertIs<SessionEvent.Event>(replayed.next()).seq)
    }

    @Test
    fun aRevokedDeviceIsUnpairedFromThatHostOnly() = runBlocking {
        val h = paired()
        val session = h.open()
        val call = async { runCatching { session.call(RpcMethods.SessionList, SessionListParams()) } }
        h.engine.revoke(assertNotNull(session.host.deviceId))
        waitUntil(what = "the session to close") { session.state.value is SessionState.Closed }
        val error = assertIs<ConnectionError.Unpaired>((session.state.value as SessionState.Closed).error)
        assertTrue(error.forgetsHost)
        assertFalse(error.reconnect)
        call.await()
        assertTrue(h.engine.devices.all().isEmpty())
    }

    @Test
    fun aCallThatFailsThrowsTheEnginesError() = runBlocking {
        val h = paired()
        h.engine.onRpc(RpcMethods.SessionList.name) { _, _ -> FakeEngine.RpcAnswer.Error(RpcErrorCode.Unavailable, "busy") }
        val session = h.open()
        val error = assertFailsWith<CallException.Remote> { session.call(RpcMethods.SessionList, SessionListParams()) }
        assertEquals(RpcErrorCode.Unavailable, error.code)
        assertEquals("busy", error.error.message)
        // A method the engine does not have.
        val unknown = assertFailsWith<CallException.Remote> { session.call("engine.teleport") }
        assertEquals(RpcErrorCode.UnknownMethod, unknown.code)
        assertEquals(SessionState.Open, session.state.value, "an error answer does not end the connection")
    }

    @Test
    fun aCallWithoutAnswerTimesOut() = runBlocking {
        val h = paired()
        h.engine.holdAnswers(RpcMethods.SessionList.name)
        val session = h.open()
        val error = assertFailsWith<CallException.Timeout> { session.call(RpcMethods.SessionList.name, timeoutMs = 300) }
        assertEquals(300, error.timeoutMs)
        assertEquals(SessionState.Open, session.state.value)
        assertTrue(session.call(RpcMethods.EnginePing, EnginePingParams()).ts > 0, "the connection still works")
    }

    // --- Fixtures -------------------------------------------------------------------------------------

    @Test
    fun theSchemaFixturesReachTheAppInOrder() = runBlocking {
        val h = paired()
        // Every addition announced: the engine sends an addition's events only to a client that did.
        val session = h.open(client = CLIENT.copy(capabilities = Capability.knownCases))
        h.continuity.watchChats(ChatWatchParams(all = true), session)
        val events = h.collect(session)
        val fixtures = ContractFixtures.load()
        val replay = h.engine.replayFixtures(fixtures)
        assertTrue(replay.events.size >= 20, "the fixtures have events: ${replay.events}")
        assertTrue(replay.streams.isNotEmpty(), "and stream frames: ${replay.streams}")

        val expected = fixtures.filter { it.name in replay.events || it.name in replay.streams }
        val received = expected.map { events.next() }
        for ((fixture, event) in expected.zip(received)) {
            val frame = when (event) {
                is SessionEvent.Event -> event.frame.also { assertTrue(fixture.name in replay.events, "${fixture.name} came as an event") }
                is SessionEvent.Stream -> event.frame.also {
                    assertTrue(fixture.name in replay.streams, "${fixture.name} came as a stream frame")
                    assertNull(it.seq)
                }
                is SessionEvent.Resynced -> error("unexpected $event")
            }
            assertNull(frame.decodeError, fixture.name)
            // Compared as encoded (some messages hold byte arrays, which data classes compare by reference).
            assertContentEquals(Frame(fixture.frame.message).encode(), Frame(frame.message).encode(), fixture.name)
        }
        val seqs = received.filterIsInstance<SessionEvent.Event>().map { it.seq }
        assertEquals((1L..replay.events.size).toList(), seqs)
        assertEquals(replay.events.size.toLong(), h.continuity.lastSeq)
    }
}
