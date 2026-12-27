// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.koewire

import ai.koecode.connection.Answer
import ai.koecode.connection.AuthDecision
import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.DeviceAnswer
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.FrameChannel
import ai.koecode.connection.ConnectionInfo
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.SeqPosition
import ai.koecode.connection.SessionContext
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionEvent
import ai.koecode.connection.SessionMode
import ai.koecode.connection.SessionState
import ai.koecode.connection.answerSafely
import ai.koecode.connection.awaitAnswer
import ai.koecode.connection.decision
import ai.koecode.connection.log
import ai.koecode.connection.transport.TransportConfig
import ai.koecode.connection.transport.WebSocketConnection
import ai.koecode.koewire.AuthStatus
import ai.koecode.koewire.ChatWatch
import ai.koecode.koewire.Capability
import ai.koecode.koewire.ChatWatchParams
import ai.koecode.koewire.Close
import ai.koecode.koewire.Frame
import ai.koecode.koewire.Hello
import ai.koecode.koewire.KoeProtocol
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.KoeWireException
import ai.koecode.koewire.Resync
import ai.koecode.koewire.ResyncComplete
import ai.koecode.koewire.Rpc
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.RpcResult
import ai.koecode.koewire.Welcome
import ai.koecode.koewire.failure
import java.io.IOException
import java.nio.ByteBuffer
import java.util.zip.DataFormatException
import java.util.zip.Inflater
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull

/**
 * A KoeWire session with an engine (protocol/schema/koewire/README.md «Connection»), after its `auth_status`:
 *
 * 1. `hello`;
 * 2. `welcome` opens it ([open] returns then), or `close {code}` ends it with [ConnectionError.fromClose];
 * 3. once authenticated, it picks up where the host's [SessionContinuity] left: `resync` from the last `seq` with the
 *    chats watched, and the outbox resent.
 *
 * Calls are `rpc`/`rpc_result` correlated by `id`. Events (frames with `seq`) move the host's last
 * `seq` and go up in order with the stream frames and the resync results. An `rpc` from the engine
 * (device RPC) goes to [SessionContext.deviceRpc] in its own coroutine ([onIncomingRpc]): its
 * result or error goes back as `rpc_result`, and a method it does not serve as `unknown_method`.
 *
 * The reader hands each frame to [onFrame], in order; when the channel ends, the session finishes with
 * what the engine said (`close`) or else with how the transport ended. Writes fail as
 * [CallException.Disconnected] once the session or its connection ended ([guarded]). It ends once
 * ([finish]): what waits fails, then the event queue, the connection and the session's coroutines end.
 */
class KoeWireSession private constructor(
    private val channel: FrameChannel,
    private val authStatus: AuthStatus,
    private val context: SessionContext,
) : ProtocolSession {
    /** Installed by the paired winner before replay. Snapshot the observer at request time. */
    internal var observeCall: (String) -> (suspend (KoeValue.Obj) -> Unit)? = { null }

    private class Pending(
        val method: String,
        val observe: (suspend (KoeValue.Obj) -> Unit)?,
        val result: CompletableDeferred<RpcResult> = CompletableDeferred(),
    )

    private val logger: ConnectionLogger = context.logger
    private val scope: CoroutineScope = CoroutineScope(SupervisorJob() + context.coroutineContext)
    private val eventQueue = Channel<SessionEvent>(Channel.UNLIMITED)
    private val finished = AtomicBoolean(false)
    private val mutableState = MutableStateFlow<SessionState>(SessionState.Open)

    /** What the engine said about the end of this connection (its `close`). */
    @Volatile private var closeError: ConnectionError? = null

    override val state: StateFlow<SessionState> = mutableState.asStateFlow()

    override val events: Flow<SessionEvent> = eventQueue.receiveAsFlow()

    override var continuity: SessionContinuity = context.continuity
        private set

    /** Whether the session ended. */
    private val isFinished: Boolean get() = finished.get()

    private val pending = ConcurrentHashMap<String, Pending>()
    private val nextId = AtomicLong()
    private val welcome = CompletableDeferred<Welcome>()

    /** The position to resync from, set by [onWelcome] when there is one. */
    @Volatile private var resyncFrom: SeqPosition? = null

    override var watching: ChatWatchParams? = null
        private set

    override lateinit var host: ConnectionInfo
        private set

    override suspend fun call(method: String, params: Map<String, KoeValue>?, timeoutMs: Long): Answer<Map<String, KoeValue>> {
        val call = start(method, params)
        val result = try {
            call.result.awaitAnswer(method, timeoutMs)
        } catch (e: CallException.Timeout) {
            logger.log("p4_call_timeout", "method" to method, "timeout_ms" to timeoutMs)
            throw e
        } finally {
            pending.values.remove(call)
        }
        result.error?.let { throw CallException.Remote(method, it) }
        return Answer(result.result ?: emptyMap(), result.asOfSeq ?: 0)
    }

    override suspend fun send(frame: Frame) = write(frame, frame.type)

    override fun close() = finish(null)

    /** Registers a call and sends its `rpc` now, so that what is sent next goes after it on the wire. */
    private suspend fun start(method: String, params: Map<String, KoeValue>?): Pending {
        requireOpen(method)
        val id = "a${nextId.incrementAndGet()}"
        val call = Pending(method, observeCall(method))
        pending[id] = call
        // The session may have ended between the check and the registration: nobody would answer.
        if (isFinished) {
            pending.remove(id)
            throw CallException.Disconnected(method, endError())
        }
        try {
            write(Frame(Rpc(id = id, method = method, params = params)), method)
        } catch (e: Throwable) {
            pending.remove(id)
            throw e
        }
        return call
    }

    private suspend fun write(frame: Frame, what: String) = guarded(what) { channel.send(frame.encode()) }

    /**
     * Hands [event] to the layers above, in order. False once the session ended: the layers above will
     * not see it, so it was not received (the next session resyncs it).
     */
    private fun emit(event: SessionEvent): Boolean = eventQueue.trySend(event).isSuccess

    /** Why calls fail once the session ended. */
    private fun endError(): ConnectionError? = (state.value as? SessionState.Closed)?.error ?: closeError

    /** Throws [CallException.Disconnected] for [what] once the session ended. */
    private fun requireOpen(what: String) {
        if (isFinished) throw CallException.Disconnected(what, endError())
    }

    /** Runs a write for [what]; on a session or connection that ended it is [CallException.Disconnected]. */
    private suspend fun guarded(what: String, write: suspend () -> Unit) {
        requireOpen(what)
        try {
            write()
        } catch (e: IOException) {
            throw CallException.Disconnected(what, endError())
        }
    }

    // --- Reading ----------------------------------------------------------------------------------------

    private fun startReading() {
        scope.launch {
            try {
                // A session closed by the app reads nothing more, also what its connection had buffered.
                channel.incoming.collect { if (!isFinished) onFrame(it) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                logger.log("p4_read_failed", "error" to e::class.simpleName)
            }
            finish(closeError ?: lostReason())
        }
    }

    private suspend fun lostReason(): ConnectionError {
        val ws = channel as? WebSocketConnection ?: return ConnectionError.ConnectionLost("Connection closed")
        val close = withTimeoutOrNull(1_000) { ws.closeReason.await() } ?: return ConnectionError.ConnectionLost("Connection closed")
        return ConnectionError.fromTransportClose(close)
    }

    // A held greeting must still see close and EOF. Keep all other frames private
    // until the owner commits this session, including calls and resync markers.
    private val buffered = ArrayDeque<Frame>()
    private var bufferedBytes = 0L
    private var adopted = !context.deferAdoption
    private lateinit var greeting: Welcome

    private suspend fun onFrame(wire: ByteArray) {
        val bytes = if (wire.firstOrNull() == 0xc1.toByte()) {
            val negotiated = ::greeting.isInitialized && greeting.authenticated &&
                Capability.Deflate in context.client.capabilities && Capability.Deflate in greeting.capabilities
            val plain = if (negotiated) withContext(Dispatchers.Default) { inflateReply(wire, greeting.maxFrameBytes) } else null
            if (plain == null) {
                finish(ConnectionError.ProtocolViolation("Invalid compressed KoeWire reply"))
                return
            }
            plain
        } else wire
        val frame = try {
            Frame.decode(bytes)
        } catch (e: KoeWireException) {
            logger.log("p4_frame_unreadable", "error" to e::class.simpleName, "bytes" to bytes.size)
            return
        }
        frame.decodeError?.let { logger.log("p4_frame_decode_error", "type" to frame.type, "seq" to frame.seq, "error" to it::class.simpleName) }
        if (isFinished) return
        // No request is sent by a held candidate. Process matched answers outside
        // the adoption monitor so a settings write may suspend before the next frame.
        val message = frame.message
        if (message is RpcResult) return onResult(message)
        accept(frame, bytes.size)
    }

    @Synchronized
    private fun accept(frame: Frame, size: Int) {
        if (isFinished) return
        if (!adopted && frame.message !is Welcome && frame.message !is Close) {
            bufferedBytes += size
            if (bufferedBytes > TransportConfig.AUTHENTICATED_MAX_FRAME_BYTES || buffered.size >= 4096) {
                finish(ConnectionError.ProtocolViolation("Pending session buffer full"))
            } else buffered.addLast(frame)
            return
        }
        dispatch(frame)
    }

    private fun dispatch(frame: Frame) {
        val message = frame.message
        when {
            message is Welcome -> onWelcome(message)
            message is Close -> onClose(message)
            message is Rpc -> onIncomingRpc(message)
            message is ResyncComplete -> onResyncComplete(message)
            frame.seq != null -> {
                runCatching { context.onEvent(frame) }.onFailure { logger.log("p4_event_tap_failed", "type" to frame.type, "error" to it::class.simpleName) }
                // Received only once it reaches the state: none after the session ended.
                if (emit(SessionEvent.Event(frame))) continuity.recordSeq(frame.seq!!)
            }
            message is AuthStatus || message is Hello || message is Resync ->
                logger.log("p4_unexpected", "type" to frame.type)
            // Stream frames, and those of a type this version does not know (the layers above skip them).
            else -> emit(SessionEvent.Stream(frame))
        }
    }

    private fun onClose(close: Close) {
        val error = ConnectionError.fromClose(close.code, close.message)
        logger.log("p4_close", "code" to close.code.takeIf { it.isKnown }?.rawValue)
        closeError = error
        welcome.completeExceptionally(error)
        // The WebSocket close follows; there is nothing left to wait for.
        finish(error)
    }

    private suspend fun onResult(result: RpcResult) {
        val call = pending[result.id]
        if (call == null) {
            logger.log("p4_result_unmatched")
            return
        }
        if (result.error == null && call.observe != null) {
            try {
                call.observe.invoke(KoeValue.Obj(result.result.orEmpty()))
            } catch (_: KoeWireException) {
                // A typed caller reports the malformed response. Keep the saved snapshot.
            }
        }
        if (pending.remove(result.id, call)) call.result.complete(result)
    }

    /**
     * Answers the engine's call to this device (device RPC) off the read loop,
     * in its own coroutine: [SessionContext.deviceRpc] is asked ([answerSafely]: at most 10 s, a failure
     * is `internal`), then its answer goes back as `rpc_result`. A session without a paired engine (while
     * pairing) answers `unknown_method` without asking. An answer the session can no longer send is logged.
     */
    private fun onIncomingRpc(rpc: Rpc) {
        logger.log("p4_device_rpc", "id" to rpc.id, "method" to rpc.method)
        scope.launch {
            val engineId = context.engineId
            val answer = if (engineId == null) {
                DeviceAnswer.Unknown
            } else {
                context.deviceRpc.answerSafely(engineId, rpc.method, rpc.params, logger)
            }
            val result = when (answer) {
                is DeviceAnswer.Result -> RpcResult(id = rpc.id, result = answer.value)
                is DeviceAnswer.Error -> RpcResult.failure(rpc.id, answer.code, answer.message)
                DeviceAnswer.Unknown -> RpcResult.failure(rpc.id, RpcErrorCode.UnknownMethod, "android client does not implement ${rpc.method}")
            }
            try {
                guarded("device_rpc") { channel.send(Frame(result).encode()) }
            } catch (e: CallException) {
                logger.log("p4_device_rpc_unanswered", "id" to rpc.id, "method" to rpc.method)
            }
        }
    }

    /**
     * Places the host's sequence before the reader takes the next frame, so the events that follow the
     * `welcome` move it from there and nothing else does: the first session starts at the engine's
     * position, a restarted engine (another `boot_id`, or a sequence behind ours) starts over with a
     * gap, and otherwise [resume] resyncs from ours.
     */
    private fun onWelcome(message: Welcome) {
        if (welcome.isCompleted) {
            logger.log("p4_unexpected", "type" to "welcome")
            return
        }
        greeting = message
        if (adopted) applyGreeting(message)
        welcome.complete(message)
    }

    private fun applyGreeting(message: Welcome) {
        if (message.authenticated && context.mode == SessionMode.Paired) {
            val at = continuity.position
            // Also a boot_id where there was none, or none where there was one: the engine was updated,
            // so it restarted and its seq started again from 0.
            val otherRun = at.bootId != message.bootId
            when {
                at.isUnset -> continuity.resetSeq(message.lastSeq, message.bootId)
                otherRun || message.lastSeq < at.seq -> {
                    logger.log("p4_seq_restarted", "last_seq" to at.seq, "boot_id" to at.bootId, "engine_last_seq" to message.lastSeq, "engine_boot_id" to message.bootId)
                    continuity.resetSeq(message.lastSeq, message.bootId)
                    emit(SessionEvent.Resynced(message.lastSeq, 0, gap = true))
                }
                else -> resyncFrom = at
            }
        }
    }

    internal fun adopt(shared: SessionContinuity = continuity) {
        synchronized(this) {
            check(!adopted)
            val end = state.value as? SessionState.Closed
            if (end != null) throw end.error ?: ConnectionError.ConnectionLost("Closed before adoption")
            continuity = shared
            applyGreeting(greeting)
            adopted = true
            while (buffered.isNotEmpty()) dispatch(buffered.removeFirst())
        }
    }

    internal suspend fun resumeWinner() {
        check(adopted && host.authenticated && context.mode == SessionMode.Paired)
        opening { resume() }
    }

    private fun onResyncComplete(done: ResyncComplete) {
        logger.log("p4_resync_complete", "last_seq" to done.lastSeq, "replayed" to done.replayed, "gap" to done.gap)
        if (done.gap) continuity.resetSeq(done.lastSeq) else continuity.recordSeq(done.lastSeq)
        emit(SessionEvent.Resynced(done.lastSeq, done.replayed, done.gap))
    }

    // --- Handshake --------------------------------------------------------------------------------------

    private suspend fun handshake() {
        startReading()
        write(Frame(hello()), "hello")
        val welcome = try {
            if (context.deferAdoption) welcome.await() else withTimeout(context.timeouts.handshakeMs) { welcome.await() }
        } catch (e: TimeoutCancellationException) {
            if (context.deferAdoption) throw e
            // As a missing auth_status (ProtocolOpener): a stalled handshake, not a host's fault.
            throw ConnectionError.ConnectionLost("No welcome within ${context.timeouts.handshakeMs} ms")
        }
        logger.log(
            "p4_welcome",
            "authenticated" to welcome.authenticated,
            "engine_id" to welcome.engine.engineId,
            "client_id" to welcome.clientId,
            "capabilities" to welcome.capabilities.joinToString(",") { it.rawValue },
            "last_seq" to welcome.lastSeq,
        )
        if (!welcome.authenticated && context.mode == SessionMode.Paired) {
            throw ConnectionError.Unpaired("welcome: not authenticated")
        }
        host = ConnectionInfo(
            protocolVersion = welcome.protocolVersion,
            authenticated = welcome.authenticated,
            engine = welcome.engine,
            appVersion = authStatus.appVersion,
            hostName = authStatus.hostname,
            clientId = welcome.clientId,
            deviceId = welcome.deviceId,
            terminalDevice = welcome.terminalDevice,
            capabilities = welcome.capabilities.toSet(),
            maxFrameBytes = welcome.maxFrameBytes,
            lastSeq = welcome.lastSeq,
        )
        if (context.deferAdoption) {
            if (welcome.protocolVersion !in KoeProtocol.MIN_VERSION.toLong()..KoeProtocol.VERSION.toLong()) {
                throw ConnectionError.ProtocolViolation("Invalid negotiated version")
            }
            if (context.engineId?.let { it != welcome.engine.engineId } == true ||
                authStatus.engine?.engineId?.let { it != welcome.engine.engineId } == true ||
                welcome.authenticated != authStatus.authenticated
            ) throw ConnectionError.ProtocolViolation("Inconsistent greeting")
        } else if (welcome.authenticated && context.mode == SessionMode.Paired) resume()
    }

    private fun hello(): Hello = Hello(
        protocolVersion = KoeProtocol.VERSION.toLong(),
        minProtocolVersion = KoeProtocol.MIN_VERSION.toLong(),
        client = context.client.toClientInfo(),
        capabilities = context.client.capabilities,
        deviceCapabilities = context.client.deviceCapabilities,
    )

    /** Picks up where the previous session of this host left: chats watched, missed events, prompts unsent. */
    private suspend fun resume() {
        // Where the welcome left the sequence (onWelcome): nothing to resync on a first session or after a restart.
        resyncFrom?.let { from ->
            logger.log("p4_resync", "last_seq" to from.seq, "boot_id" to from.bootId)
            // The chats go with it, not in the hello: several connections greet at once, and only this one stays.
            val watch = continuity.chatWatch
            write(Frame(Resync(from.seq, from.bootId, watch?.let { ChatWatch(sessionIds = it.sessionIds, all = it.all) })), "resync")
            watching = watch
            watch?.let(continuity::watchTaken)
        }
        continuity.outbox.flush(this, scope)
        // Only the authenticated winner probes. The reader retires the call on reply
        // and finish clears it on disconnect, even if a download delays it indefinitely.
        (channel as? WebSocketConnection)?.startKeepAlive {
            start(RpcMethods.EnginePing.name, emptyMap()).result
        }
    }

    /**
     * Runs the session's [handshake]. Whatever makes it fail finishes the session, so no reader or socket
     * is left open, and is thrown as a [ConnectionError] (cancellation as itself).
     */
    private suspend fun opening(handshake: suspend () -> Unit) {
        try {
            handshake()
        } catch (e: CancellationException) {
            finish(null)
            throw e
        } catch (e: ConnectionError) {
            finish(e)
            throw e
        } catch (e: CallException.Disconnected) {
            val error = e.reason ?: ConnectionError.ConnectionLost("Closed during the handshake")
            finish(error)
            throw error
        } catch (e: Exception) {
            // Anything else (an encoding failure…) must not leave the reader and the socket open.
            val error = ConnectionError.ConnectionLost("Handshake failed: ${e.message}", e)
            finish(error)
            throw error
        }
    }

    // --- End --------------------------------------------------------------------------------------------

    /**
     * Ends the session with [error] (null: closed by the app). Only the first call counts: the `welcome`
     * and the calls waiting fail, then the event queue, the connection and the session's coroutines end.
     */
    private fun finish(error: ConnectionError?) {
        if (!finished.compareAndSet(false, true)) return
        logger.log("p4_session_closed", "error" to error?.let { it::class.simpleName })
        mutableState.value = SessionState.Closed(error)
        welcome.completeExceptionally(error ?: ConnectionError.ConnectionLost("Closed by the client"))
        for (call in pending.values) call.result.completeExceptionally(CallException.Disconnected(call.method, error, inFlight = true))
        pending.clear()
        eventQueue.close()
        channel.close()
        scope.cancel()
    }

    companion object {
        /**
         * The largest inbound message from an engine, as the iPhone: before a
         * pinned engine knows this device, [TransportConfig.MAX_FRAME_BYTES] (while pairing by PIN the
         * server is not verified yet: that is where the risk is, and pairing messages are small); after,
         * [TransportConfig.AUTHENTICATED_MAX_FRAME_BYTES], above any engine's `max_frame_bytes`. A message
         * over it closes the connection, which reconnects.
         */
        fun maxInboundFrameBytes(authenticated: Boolean, context: SessionContext): Int =
            if (authenticated && context.mode == SessionMode.Paired) TransportConfig.AUTHENTICATED_MAX_FRAME_BYTES else TransportConfig.MAX_FRAME_BYTES

        /**
         * Opens a KoeWire session over [channel], whose first frame was [authStatus], and suspends until
         * `welcome`. Throws [ConnectionError]: [ConnectionError.Unpaired] when a paired engine does not
         * know this device, the error of the engine's `close`, [ConnectionError.ConnectionLost] when
         * no `welcome` comes in time.
         */
        suspend fun open(channel: FrameChannel, authStatus: AuthStatus, context: SessionContext): KoeWireSession {
            acceptAuthStatus(channel, authStatus, context)
            return KoeWireSession(channel, authStatus, context).apply { opening { handshake() } }
        }

        /**
         * Decide before hello or raising the inbound frame limit.
         */
        private fun acceptAuthStatus(channel: FrameChannel, authStatus: AuthStatus, context: SessionContext) {
            val reason = authStatus.reason?.takeIf { it.isKnown }?.rawValue
            context.logger.log(
                "p4_auth_status",
                "authenticated" to authStatus.authenticated,
                "reason" to reason,
                "protocol_version" to authStatus.protocolVersion,
                "min_protocol_version" to authStatus.minProtocolVersion,
            )
            val refused = when (val decision = authStatus.decision(context.mode)) {
                AuthDecision.Authenticated, AuthDecision.ContinuePairing -> null
                AuthDecision.ContinueSession -> ConnectionError.ProtocolViolation("Local session role on a device connection")
                is AuthDecision.Refused -> decision.error
            }
            if (refused !is ConnectionError.ProtocolIncompatible && context.deferAdoption &&
                context.engineId != null && authStatus.engine?.engineId?.let { it != context.engineId } == true
            ) throw ConnectionError.ProtocolViolation("Unexpected engine identity")
            if (refused != null) {
                channel.close()
                throw refused
            }
            channel.setMaxFrameBytes(maxInboundFrameBytes(authStatus.authenticated, context))
        }
    }
}

internal fun inflateReply(wire: ByteArray, limit: Long): ByteArray? {
    if (wire.size !in 6..TransportConfig.MAX_FRAME_BYTES || wire.size > limit || wire[0] != 0xc1.toByte()) return null
    val length = ByteBuffer.wrap(wire).getInt(1)
    if (length !in 1..TransportConfig.MAX_FRAME_BYTES || length > limit) return null
    val inflater = Inflater()
    return try {
        inflater.setInput(wire, 5, wire.size - 5)
        val output = ByteArray(length)
        var offset = 0
        while (offset < length) {
            val n = inflater.inflate(output, offset, length - offset)
            if (n == 0) return null
            offset += n
        }
        // Give the decoder room to consume the trailer and detect excess output.
        if (!inflater.finished() && inflater.inflate(ByteArray(1)) != 0) return null
        output.takeIf { inflater.finished() && inflater.remaining == 0 }
    } catch (_: DataFormatException) {
        null
    } finally {
        inflater.end()
    }
}
