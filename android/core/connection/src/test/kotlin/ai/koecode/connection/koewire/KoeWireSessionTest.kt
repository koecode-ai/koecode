// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.koewire

import ai.koecode.connection.Answer
import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ProtocolSide
import ai.koecode.connection.FrameChannel
import ai.koecode.connection.ProtocolTimeouts
import ai.koecode.connection.SessionContext
import ai.koecode.connection.SeqPosition
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionEvent
import ai.koecode.connection.SessionMode
import ai.koecode.connection.SessionState
import ai.koecode.connection.call
import ai.koecode.connection.testing.FramePipe
import ai.koecode.connection.transport.TransportConfig
import ai.koecode.koewire.Capability
import ai.koecode.koewire.ChatWatchParams
import ai.koecode.koewire.ClientKind
import ai.koecode.koewire.Close
import ai.koecode.koewire.CloseCode
import ai.koecode.koewire.EnginePingParams
import ai.koecode.koewire.EnginePingResult
import ai.koecode.koewire.Frame
import ai.koecode.koewire.Hello
import ai.koecode.koewire.KoeProtocol
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Message
import ai.koecode.koewire.Resync
import ai.koecode.koewire.ResyncComplete
import ai.koecode.koewire.Rpc
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.RpcResult
import ai.koecode.koewire.SessionRemoved
import ai.koecode.koewire.SessionSendParams
import ai.koecode.koewire.SessionSendResult
import ai.koecode.koewire.TerminalClosed
import ai.koecode.koewire.TerminalClosedReason
import ai.koecode.koewire.Welcome
import ai.koecode.koewire.failure
import ai.koecode.koewire.params
import ai.koecode.koewire.success
import java.io.File
import java.security.MessageDigest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.onEach
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

class KoeWireSessionTest {
    @Test
    fun bestSpeedRepliesAcrossDecoderBoundaries() {
        val vectors = File(requireNotNull(System.getProperty("koecode.vectorsDir")), "deflate")
        for (size in listOf(32768, 131072, 131073, 300000, 307200, 1048576)) {
            val data = File(vectors, "$size.bin").readBytes()
            val wire = data.copyOfRange(32, data.size)
            val plain = assertNotNull(inflateReply(wire, 1L shl 20), "size $size")
            assertEquals(size, plain.size)
            assertContentEquals(data.copyOfRange(0, 32), MessageDigest.getInstance("SHA-256").digest(plain))
            assertNull(inflateReply(wire, size - 1L))
            val truncated = wire.copyOfRange(0, wire.size - 5) + wire.copyOfRange(wire.size - 4, wire.size)
            assertNull(inflateReply(truncated, 1L shl 20))
        }
    }

    @Test
    fun compressedReply() {
        val wire = java.util.Base64.getDecoder().decode("wQAAkAB4nO3GsQkAMAgAsF3oZR7QCxw6Cf4/+EdJpmTXfVMnUkRERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERETk3ywD29KV")
        val limit = 1L shl 20
        assertContentEquals("KoeWire\r\n".repeat(4096).toByteArray(), inflateReply(wire, limit))
        for (index in listOf(1, 3, 4, 7, wire.lastIndex)) {
            val damaged = wire.copyOf()
            damaged[index] = (damaged[index].toInt() xor 1).toByte()
            assertNull(inflateReply(damaged, limit))
        }
        assertNull(inflateReply(wire.copyOf(wire.lastIndex), limit))
        assertNull(inflateReply(wire + 0.toByte(), limit))
    }

    private suspend fun TestScope.open(
        pipe: FramePipe,
        context: SessionContext = sessionContext(),
        welcome: Welcome = welcome(),
        authenticated: Boolean = welcome.authenticated,
    ): KoeWireSession {
        val engine = launch { pipe.acceptHello(welcome) }
        val session = KoeWireSession.open(pipe.client, authStatus(authenticated), context)
        engine.join()
        return session
    }

    @Test
    fun helloDescribesTheAndroidClientAndWelcomeOpens() = runTest {
        val pipe = FramePipe()
        val engine = async { pipe.acceptHello(welcome(capabilities = listOf(Capability.LocalhostTunnel, Capability.of("future")))) }
        val session = KoeWireSession.open(pipe.client, authStatus(), sessionContext())
        val hello = engine.await()

        assertEquals(5, hello.protocolVersion)
        assertEquals(5, hello.minProtocolVersion)
        assertEquals(ClientKind.Android, hello.client.kind)
        assertEquals(false, hello.client.isTablet)
        assertEquals("Pixel 9", hello.client.deviceName)
        assertEquals("Android 16 (API 36)", hello.client.osVersion)
        assertEquals("Pixel 9", hello.client.deviceModel)
        assertEquals(emptyList(), hello.capabilities)
        assertEquals(emptyList(), hello.deviceCapabilities)

        assertEquals(SessionState.Open, session.state.value)
        assertEquals(5, session.host.protocolVersion)
        assertTrue(session.host.authenticated)
        assertEquals(ENGINE.engineId, session.host.engine?.engineId)
        assertEquals("dev-box", session.host.hostName)
        assertEquals(setOf(Capability.LocalhostTunnel, Capability.of("future")), session.host.capabilities)
        session.close()
    }

    @Test
    fun protocolIncompatibleCloseFailsTheHandshakeWithoutReconnecting() = runTest {
        val pipe = FramePipe()
        launch {
            pipe.receive()
            pipe.send(Close(CloseCode.ProtocolIncompatible, "this engine needs protocol 5"))
        }
        val error = assertFailsWith<ConnectionError.ProtocolIncompatible> {
            KoeWireSession.open(pipe.client, authStatus(), sessionContext())
        }
        assertFalse(error.reconnect)
        assertFalse(error.forgetsHost)
        assertTrue(pipe.isClosed)
        assertNull(error.older, "the close does not say which side is older")
    }

    @Test
    fun anEngineWhoseOldestLineIsNewerThanTheAppsAsksToUpdateTheApp() = runTest {
        val pipe = FramePipe()
        val newer = authStatus(version = KoeProtocol.VERSION + 1L).copy(minProtocolVersion = KoeProtocol.VERSION + 1L)
        val error = assertFailsWith<ConnectionError.ProtocolIncompatible> { KoeWireSession.open(pipe.client, newer, sessionContext()) }
        assertEquals(ProtocolSide.App, error.older)
        assertFalse(error.reconnect)
        assertTrue(pipe.isClosed)
        assertNull(pipe.poll(), "no hello to an engine that cannot speak this app's line")
    }

    @Test
    fun revokedCloseUnpairsOnlyThisHostAndFailsPendingCalls() = runTest {
        val pipe = FramePipe()
        val session = open(pipe)
        val ping = async { runCatching { session.call(RpcMethods.EnginePing, EnginePingParams()) } }
        assertIs<Rpc>(pipe.receive().message)
        pipe.send(Close(CloseCode.Revoked, "device revoked"))

        val failure = assertIs<CallException.Disconnected>(ping.await().exceptionOrNull())
        assertIs<ConnectionError.Unpaired>(failure.reason)
        val state = assertIs<SessionState.Closed>(session.state.value)
        val error = assertIs<ConnectionError.Unpaired>(state.error)
        assertTrue(error.forgetsHost)
        assertFalse(error.reconnect)
    }

    @Test
    fun otherCloseCodesReconnect() = runTest {
        val pipe = FramePipe()
        val session = open(pipe)
        pipe.send(Close(CloseCode.SlowConsumer, "too slow"))
        val error = assertIs<ConnectionError.ClosedByHost>(assertIs<SessionState.Closed>(session.state.value).error)
        assertEquals("slow_consumer", error.code)
        assertTrue(error.reconnect)
    }

    /** S1: the inbound limit is raised only once a pinned host knows this device; while pairing it stays small. */
    @Test
    fun theInboundLimitIsRaisedOnlyForAPairedHostThatKnowsTheDevice() = runTest {
        val paired = FramePipe()
        open(paired, sessionContext(SessionMode.Paired)).close()
        assertEquals(TransportConfig.AUTHENTICATED_MAX_FRAME_BYTES, paired.maxFrameBytes)

        // While pairing the server is not verified: whatever it says, also «authenticated».
        for (authenticated in listOf(false, true)) {
            val pairing = FramePipe()
            open(pairing, sessionContext(SessionMode.Pairing), welcome(authenticated = authenticated)).close()
            assertEquals(TransportConfig.MAX_FRAME_BYTES, pairing.maxFrameBytes, "pairing, authenticated=$authenticated")
        }
    }

    @Test
    fun aPairedHostThatDoesNotKnowTheDeviceUnpairsIt() = runTest {
        val pipe = FramePipe()
        val error = assertFailsWith<ConnectionError.Unpaired> {
            KoeWireSession.open(pipe.client, authStatus(authenticated = false), sessionContext(SessionMode.Paired))
        }
        assertTrue(error.forgetsHost)
        assertNull(pipe.poll(), "no hello to a host that does not know the device")
    }

    @Test
    fun welcomeWithoutAuthenticationUnpairsAPairedHost() = runTest {
        val pipe = FramePipe()
        launch { pipe.acceptHello(welcome(authenticated = false)) }
        assertFailsWith<ConnectionError.Unpaired> {
            KoeWireSession.open(pipe.client, authStatus(authenticated = true), sessionContext(SessionMode.Paired))
        }
    }

    @Test
    fun pairingModeOpensUnauthenticatedWithoutResuming() = runTest {
        val pipe = FramePipe()
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        continuity.recordSeq(10)
        val session = open(pipe, sessionContext(SessionMode.Pairing, continuity), welcome(authenticated = false))
        assertFalse(session.host.authenticated)
        assertNull(session.host.deviceId)
        assertNull(pipe.poll(), "no resync before authentication")
        session.close()
    }

    @Test
    fun noWelcomeInTimeIsALostConnectionNotAHostFault() = runTest {
        val pipe = FramePipe()
        val error = assertFailsWith<ConnectionError.ConnectionLost> {
            KoeWireSession.open(pipe.client, authStatus(), sessionContext())
        }
        assertFalse(error.hostFault)
    }

    @Test
    fun callsAreCorrelatedById() = runTest {
        val pipe = FramePipe()
        val session = open(pipe)
        val first = async { session.call("engine.ping") }
        val second = async { session.call("project.list", mapOf("x" to KoeValue.Int(1))) }
        val rpc1 = assertIs<Rpc>(pipe.receive().message)
        val rpc2 = assertIs<Rpc>(pipe.receive().message)
        assertEquals("engine.ping", rpc1.method)
        assertNull(rpc1.params)
        assertEquals("project.list", rpc2.method)
        assertTrue(rpc1.id != rpc2.id)

        // Answered in the other order.
        pipe.send(RpcResult(id = rpc2.id, asOfSeq = 7, result = mapOf("n" to KoeValue.Int(2))))
        pipe.send(RpcResult(id = rpc1.id, result = mapOf("ts" to KoeValue.Int(1))))
        assertEquals(Answer(mapOf("ts" to KoeValue.Int(1)), asOfSeq = 0), first.await())
        assertEquals(Answer(mapOf("n" to KoeValue.Int(2)), asOfSeq = 7), second.await())
        session.close()
    }

    @Test
    fun typedCallReadsTheResult() = runTest {
        val pipe = FramePipe()
        val session = open(pipe)
        val ping = async { session.call(RpcMethods.EnginePing, EnginePingParams()) }
        val rpc = assertIs<Rpc>(pipe.receive().message)
        pipe.send(RpcResult.success(rpc.id, RpcMethods.EnginePing, EnginePingResult(ts = 1234)))
        assertEquals(1234, ping.await().ts)
        session.close()
    }

    @Test
    fun anErrorResultIsTyped() = runTest {
        val pipe = FramePipe()
        val session = open(pipe)
        val call = async { runCatching { session.call("session.start") } }
        val rpc = assertIs<Rpc>(pipe.receive().message)
        pipe.send(RpcResult.failure(rpc.id, RpcErrorCode.NotFound, "no such session"))
        val error = assertIs<CallException.Remote>(call.await().exceptionOrNull())
        assertEquals(RpcErrorCode.NotFound, error.code)
        assertEquals("session.start", error.method)
        session.close()
    }

    @Test
    fun aCallWithoutAnswerTimesOutAfter15Seconds() = runTest {
        val pipe = FramePipe()
        val session = open(pipe)
        val started = testScheduler.currentTime
        val error = assertFailsWith<CallException.Timeout> { session.call("engine.ping") }
        assertEquals(15_000, testScheduler.currentTime - started)
        assertEquals("engine.ping", error.method)
        // A late answer is ignored.
        pipe.send(RpcResult(id = assertIs<Rpc>(pipe.receive().message).id, result = emptyMap()))
        assertEquals(SessionState.Open, session.state.value)
        session.close()
    }

    @Test
    fun aDeviceRpcGetsUnknownMethodAtOnce() = runTest {
        val pipe = FramePipe()
        val session = open(pipe)
        pipe.send(Rpc(id = "e1", method = "device.screenshot", params = emptyMap()))
        val answer = assertIs<RpcResult>(pipe.receive().message)
        assertEquals("e1", answer.id)
        assertEquals(RpcErrorCode.UnknownMethod, answer.error?.code)
        assertNull(answer.result)
        session.close()
    }

    @Test
    fun eventsCarryTheirSeqAndMoveTheHostsLastSeq() = runTest {
        val pipe = FramePipe()
        val session = open(pipe, welcome = welcome(lastSeq = 40))
        assertEquals(40, session.continuity.lastSeq)
        pipe.send(SessionRemoved(sessionId = "6f9619ff-8b86-d011-b42d-00c04fc964ff"), seq = 41)
        pipe.send(TerminalClosed(sessionId = "s1", slot = "main", reason = TerminalClosedReason.Exited))
        pipe.send(Frame(Message.Unknown("future.thing", KoeValue.obj("a" to 1))))
        pipe.sendBytes(byteArrayOf(1, 2, 3)) // not a frame: logged and skipped
        pipe.send(SessionRemoved(sessionId = "6f9619ff-8b86-d011-b42d-00c04fc964fe"), seq = 42)
        pipe.close()

        val events = session.events.toList()
        assertEquals(4, events.size)
        val first = assertIs<SessionEvent.Event>(events[0])
        assertEquals(41, first.seq)
        assertIs<SessionRemoved>(first.frame.message)
        assertIs<TerminalClosed>(assertIs<SessionEvent.Stream>(events[1]).frame.message)
        assertEquals("future.thing", assertIs<SessionEvent.Stream>(events[2]).frame.type)
        assertEquals(42, assertIs<SessionEvent.Event>(events[3]).seq)
        assertEquals(42, session.continuity.lastSeq)
        assertIs<ConnectionError.ConnectionLost>(assertIs<SessionState.Closed>(session.state.value).error)
    }

    @Test
    fun aNewSessionResyncsItsChatsFromTheLastSeq() = runTest {
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        val pipe1 = FramePipe()
        val first = open(pipe1, sessionContext(continuity = continuity), welcome(lastSeq = 5))
        val watch = async { continuity.watchChats(ChatWatchParams(sessionIds = listOf("s1")), first) }
        val watchRpc = assertIs<Rpc>(pipe1.receive().message)
        pipe1.send(RpcResult(id = watchRpc.id, result = emptyMap()))
        watch.await()
        pipe1.send(SessionRemoved(sessionId = "s1"), seq = 6)
        pipe1.send(SessionRemoved(sessionId = "s2"), seq = 7)
        runCurrent()
        pipe1.close()
        assertEquals(7, continuity.lastSeq)

        val pipe2 = FramePipe()
        val second = open(pipe2, sessionContext(continuity = continuity), welcome(lastSeq = 9))
        val resync = assertIs<Resync>(pipe2.receive().message)
        assertEquals(7, resync.lastSeq)
        assertEquals(listOf("s1"), resync.watch?.sessionIds)
        assertSame(continuity.chatWatch, second.watching)

        pipe2.send(SessionRemoved(sessionId = "s3"), seq = 8)
        pipe2.send(SessionRemoved(sessionId = "s4"), seq = 9)
        pipe2.send(ResyncComplete(lastSeq = 9, replayed = 2, gap = false))
        pipe2.close()
        val events = second.events.toList()
        assertEquals(listOf(8L, 9L), events.filterIsInstance<SessionEvent.Event>().map { it.seq })
        assertEquals(SessionEvent.Resynced(lastSeq = 9, replayed = 2, gap = false), events.last())
        assertEquals(9, continuity.lastSeq)
    }

    @Test
    fun aWatchTheEngineRefusedIsUnsentUntilANewSessionsResyncSaysIt() = runTest {
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        val watch = ChatWatchParams(sessionIds = listOf("s1"))
        val pipe1 = FramePipe()
        val first = open(pipe1, sessionContext(continuity = continuity))
        continuity.recordSeq(3)
        val asked = async { runCatching { continuity.watchChats(watch, first) } }
        val rpc = assertIs<Rpc>(pipe1.receive().message)
        pipe1.send(RpcResult.failure(rpc.id, RpcErrorCode.Unavailable, "busy"))
        assertIs<CallException.Remote>(asked.await().exceptionOrNull())
        assertEquals(watch, continuity.chatWatch, "remembered even so")
        assertTrue(continuity.watchUnsent)
        pipe1.close()

        val pipe2 = FramePipe()
        open(pipe2, sessionContext(continuity = continuity), welcome(lastSeq = 5))
        assertFalse(continuity.watchUnsent)
        pipe2.close()
    }

    @Test
    fun aWatchAskedForOfflineIsRememberedAndNotUnsent() {
        val continuity = SessionContinuity()
        val watch = ChatWatchParams(sessionIds = listOf("s1"))
        runBlocking { continuity.watchChats(watch, null) }
        assertEquals(watch, continuity.chatWatch)
        assertFalse(continuity.watchUnsent, "the next session says it")
    }

    @Test
    fun aGapTooLargeIsSignalled() = runTest {
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        continuity.recordSeq(3)
        val pipe = FramePipe()
        val session = open(pipe, sessionContext(continuity = continuity), welcome(lastSeq = 5_000))
        assertEquals(3, assertIs<Resync>(pipe.receive().message).lastSeq)
        pipe.send(ResyncComplete(lastSeq = 5_000, replayed = 0, gap = true))
        pipe.close()
        assertEquals(listOf<SessionEvent>(SessionEvent.Resynced(5_000, 0, gap = true)), session.events.toList())
        assertEquals(5_000, continuity.lastSeq)
    }

    @Test
    fun anEngineWhoseSequenceWentBackIsAGap() = runTest {
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        continuity.recordSeq(300)
        val pipe = FramePipe()
        val session = open(pipe, sessionContext(continuity = continuity), welcome(lastSeq = 2))
        assertNull(pipe.poll(), "no resync from a seq the engine never reached")
        pipe.close()
        assertEquals(listOf<SessionEvent>(SessionEvent.Resynced(2, 0, gap = true)), session.events.toList())
        assertEquals(2, continuity.lastSeq)
    }

    @Test
    fun eventsRightAfterTheFirstWelcomeAreNotUndone() = runTest {
        // The reader may take events that follow the welcome before the handshake goes on: the position
        // the welcome gives must not be written after them.
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        val pipe = FramePipe()
        val engine = launch {
            assertIs<Hello>(pipe.receive().message)
            pipe.send(welcome(lastSeq = 40, bootId = "run-1"))
            pipe.send(SessionRemoved(sessionId = "s1"), seq = 41)
        }
        val session = KoeWireSession.open(pipe.client, authStatus(), sessionContext(continuity = continuity))
        engine.join()
        runCurrent()
        assertEquals(SeqPosition(41, "run-1"), continuity.position)
        assertNull(pipe.poll(), "no resync on the first session")
        session.close()
    }

    @Test
    fun theResyncCarriesTheRunOfItsSeq() = runTest {
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        continuity.resetSeq(10, "run-1")
        val pipe = FramePipe()
        val session = open(pipe, sessionContext(continuity = continuity), welcome(lastSeq = 50, bootId = "run-1"))
        val resync = assertIs<Resync>(pipe.receive().message)
        assertEquals(10, resync.lastSeq)
        assertEquals("run-1", resync.bootId)
        session.close()
    }

    @Test
    fun anotherRunOfTheEngineIsAGapEvenWithItsSeqAhead() = runTest {
        // seq starts again from 0 at every start: 50 of another run says nothing about our 10.
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        continuity.resetSeq(10, "run-1")
        val pipe = FramePipe()
        val session = open(pipe, sessionContext(continuity = continuity), welcome(lastSeq = 50, bootId = "run-2"))
        assertNull(pipe.poll(), "no resync into another run")
        pipe.close()
        assertEquals(listOf<SessionEvent>(SessionEvent.Resynced(50, 0, gap = true)), session.events.toList())
        assertEquals(SeqPosition(50, "run-2"), continuity.position)
    }

    @Test
    fun aRunFirstSeenAfterOurSeqIsAnotherRun() = runTest {
        // The engine was updated to one that sends boot_id, so it restarted and its seq started again
        // from 0; resyncing from our 10 would skip the new run's first 10 events.
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        continuity.resetSeq(10)
        val pipe = FramePipe()
        val session = open(pipe, sessionContext(continuity = continuity), welcome(lastSeq = 50, bootId = "run-1"))
        assertNull(pipe.poll(), "no resync into another run")
        pipe.close()
        assertEquals(listOf<SessionEvent>(SessionEvent.Resynced(50, 0, gap = true)), session.events.toList())
        assertEquals(SeqPosition(50, "run-1"), continuity.position)
    }

    @Test
    fun eventsReadAfterTheAppClosedTheSessionAreNotReceived() = runTest {
        // A session closed by the app (the network changed, the app went to the background) used to
        // read what its connection had buffered, and move the position past events the state never got.
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        val pipe = FramePipe()
        lateinit var session: KoeWireSession
        var first = true
        val closingChannel = object : FrameChannel by pipe.client {
            // The app closes the session just as the reader takes the first buffered event.
            override val incoming = pipe.client.incoming.onEach { bytes ->
                if (Frame.decode(bytes).seq != null && first) {
                    first = false
                    session.close()
                }
            }

            // Like a connection whose buffer still holds frames when it is closed.
            override fun close() = Unit
        }
        val engine = launch { pipe.acceptHello(welcome(lastSeq = 40)) }
        session = KoeWireSession.open(closingChannel, authStatus(), sessionContext(continuity = continuity))
        engine.join()
        pipe.send(SessionRemoved(sessionId = "s1"), seq = 41)
        pipe.send(SessionRemoved(sessionId = "s2"), seq = 42)
        runCurrent()
        assertEquals(40, continuity.lastSeq)
        assertEquals(emptyList(), session.events.toList())
    }

    private val prompt = SessionSendParams(
        sessionId = "6f9619ff-8b86-d011-b42d-00c04fc964ff",
        messageId = "0b0e2c9a-1111-4222-8333-944455556666",
        text = "hola",
    )

    @Test
    fun aPromptIsResentWithTheSameMessageIdAfterReconnecting() = runTest {
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        val pipe1 = FramePipe()
        val first = open(pipe1, sessionContext(continuity = continuity))
        val sent = async { first.continuity.sendPrompt(prompt, first) }
        val rpc1 = assertIs<Rpc>(pipe1.receive().message)
        assertEquals(prompt, rpc1.params(RpcMethods.SessionSend))
        pipe1.close() // dropped before the answer
        runCurrent()
        assertEquals(listOf(prompt.messageId), continuity.outbox.pending())

        advanceTimeBy(30_000)
        val pipe2 = FramePipe()
        open(pipe2, sessionContext(continuity = continuity))
        val rpc2 = assertIs<Rpc>(pipe2.receive().message)
        assertEquals(RpcMethods.SessionSend.name, rpc2.method)
        assertEquals(prompt.messageId, rpc2.params(RpcMethods.SessionSend).messageId)
        pipe2.send(RpcResult.success(rpc2.id, RpcMethods.SessionSend, SessionSendResult(itemId = prompt.messageId)))
        assertEquals(prompt.messageId, sent.await().itemId)
        assertEquals(0, continuity.outbox.size())
        pipe2.close()
    }

    @Test
    fun aPromptExpiresAfter120Seconds() = runTest {
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        val pipe1 = FramePipe()
        val first = open(pipe1, sessionContext(continuity = continuity))
        val sent = async { runCatching { first.continuity.sendPrompt(prompt, first) } }
        pipe1.receive()
        pipe1.close()
        advanceTimeBy(120_001)
        assertIs<CallException.Expired>(sent.await().exceptionOrNull())
        assertEquals(0, continuity.outbox.size())

        // A session opened later does not send it.
        val pipe2 = FramePipe()
        open(pipe2, sessionContext(continuity = continuity))
        runCurrent()
        assertNull(pipe2.poll())
        pipe2.close()
    }

    @Test
    fun aPromptThatTimesOutIsSentAgainOnTheSameSession() = runTest {
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        val pipe = FramePipe()
        val session = open(pipe, sessionContext(continuity = continuity))
        val sent = async { session.continuity.sendPrompt(prompt, session) }
        assertIs<Rpc>(pipe.receive().message)
        advanceTimeBy(ProtocolTimeouts.DEFAULT_CALL_MS + 1) // no answer: the session stays open
        val again = assertIs<Rpc>(pipe.receive().message)
        assertEquals(prompt.messageId, again.params(RpcMethods.SessionSend).messageId)
        pipe.send(RpcResult.success(again.id, RpcMethods.SessionSend, SessionSendResult(itemId = prompt.messageId)))
        assertEquals(prompt.messageId, sent.await().itemId)
        session.close()
    }

    @Test
    fun aPromptInFlightWhenItsTimeRunsOutTakesItsLateAnswer() = runTest {
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        val pipe1 = FramePipe()
        val first = open(pipe1, sessionContext(continuity = continuity))
        val sent = async { runCatching { first.continuity.sendPrompt(prompt, first) } }
        pipe1.receive()
        pipe1.close()
        advanceTimeBy(110_000)
        // The next session resends it 10 s before its time runs out, and the answer comes 5 s after.
        val pipe2 = FramePipe()
        open(pipe2, sessionContext(continuity = continuity))
        val rpc = assertIs<Rpc>(pipe2.receive().message)
        advanceTimeBy(15_000)
        assertFalse(sent.isCompleted)
        pipe2.send(RpcResult.success(rpc.id, RpcMethods.SessionSend, SessionSendResult(itemId = prompt.messageId)))
        assertEquals(prompt.messageId, sent.await().getOrThrow().itemId)
        assertEquals(0, continuity.outbox.size())
        pipe2.close()
    }

    @Test
    fun aPromptWhoseCallerStopsWaitingIsStillDelivered() = runTest {
        // The caller is cancelled during its delivery: something must still deliver the queued prompt
        // before the next connection.
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        val pipe = FramePipe()
        val session = open(pipe, sessionContext(continuity = continuity))
        val caller = launch { continuity.sendPrompt(prompt, session) }
        assertIs<Rpc>(pipe.receive().message)
        caller.cancel()
        runCurrent()
        val again = assertIs<Rpc>(assertNotNull(pipe.poll(), "the prompt goes on without its caller").message)
        assertEquals(prompt.messageId, again.params(RpcMethods.SessionSend).messageId)
        pipe.send(RpcResult.success(again.id, RpcMethods.SessionSend, SessionSendResult(itemId = prompt.messageId)))
        runCurrent()
        assertEquals(0, continuity.outbox.size())
        session.close()
    }

    @Test
    fun aPromptQueuedWithoutASessionGoesThroughTheOneThatFlushed() = runTest {
        // The caller saw no session yet, but one had just opened and flushed.
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        val pipe = FramePipe()
        open(pipe, sessionContext(continuity = continuity))
        runCurrent()
        val sent = async { continuity.sendPrompt(prompt, session = null) }
        val rpc = assertIs<Rpc>(pipe.receive().message)
        pipe.send(RpcResult.success(rpc.id, RpcMethods.SessionSend, SessionSendResult(itemId = prompt.messageId)))
        assertEquals(prompt.messageId, sent.await().itemId)
        pipe.close()
    }

    @Test
    fun aPromptTheHostRefusesIsNotResent() = runTest {
        val continuity = SessionContinuity(clock = { testScheduler.currentTime })
        val pipe = FramePipe()
        val session = open(pipe, sessionContext(continuity = continuity))
        val sent = async { runCatching { session.continuity.sendPrompt(prompt, session) } }
        val rpc = assertIs<Rpc>(pipe.receive().message)
        pipe.send(RpcResult.failure(rpc.id, RpcErrorCode.NotFound, "no such session"))
        assertEquals(RpcErrorCode.NotFound, assertIs<CallException.Remote>(sent.await().exceptionOrNull()).code)
        assertEquals(0, continuity.outbox.size())
        session.close()
    }

    @Test
    fun closingFailsPendingCallsAndClosesTheChannel() = runTest {
        val pipe = FramePipe()
        val session = open(pipe)
        val call = async { runCatching { session.call("engine.ping") } }
        pipe.receive()
        session.close()
        val error = assertIs<CallException.Disconnected>(call.await().exceptionOrNull())
        assertNull(error.reason)
        assertEquals(SessionState.Closed(null), session.state.value)
        assertTrue(pipe.isClosed)
        assertFailsWith<CallException.Disconnected> { session.call("engine.ping") }
    }
}
