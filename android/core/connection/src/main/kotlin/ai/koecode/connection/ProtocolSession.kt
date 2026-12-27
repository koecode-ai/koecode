// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.koewire.Capability
import ai.koecode.koewire.ChatWatchParams
import ai.koecode.koewire.EngineInfo
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.KoeWireException
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethod
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.withTimeoutOrNull

/**
 * A protocol session with one engine over one connection, spoken in KoeWire
 * ([ai.koecode.connection.koewire.KoeWireSession]). Everything above the connection only sees this.
 *
 * A session lives as long as its connection. What has to outlive it (the last `seq`, the `chat.watch`
 * subscription, the outbox of prompts) lives in the host's [SessionContinuity], and the next session
 * of that host picks it up: it resyncs, watches again and resends.
 *
 * [ProtocolOpener.open] returns a session once the handshake is done (`welcome` in KoeWire).
 */
interface ProtocolSession {
    /** The host, as the handshake described it (`auth_status` and `welcome`). */
    val host: ConnectionInfo

    /** The chats it watches since it opened: the [SessionContinuity.chatWatch] its resync said, null without a resync. */
    val watching: ChatWatchParams?

    /** Open until the connection ends; then closed for good, with the reason. */
    val state: StateFlow<SessionState>

    /**
     * Events (with their `seq`), stream frames and resync results, in order. One collector only;
     * what arrives before it collects is kept. Completes when the session closes.
     */
    val events: Flow<SessionEvent>

    /** What this session keeps for the next one of the same host. */
    val continuity: SessionContinuity

    /**
     * Calls [method] on the host and returns its answer. Throws [CallException]: [CallException.Remote]
     * with the host's error, [CallException.Timeout]
     * after [timeoutMs], [CallException.Disconnected] when the connection ends first.
     */
    suspend fun call(
        method: String,
        params: Map<String, KoeValue>? = null,
        timeoutMs: Long = ProtocolTimeouts.DEFAULT_CALL_MS,
    ): Answer<Map<String, KoeValue>>

    /** Sends a stream frame (`terminal.in`, `voice.handoff`). Throws [CallException.Disconnected] when closed. */
    suspend fun send(frame: Frame)

    /** Ends the session and its connection. Pending calls fail with [CallException.Disconnected]. */
    fun close()
}

/** What the handshake of a connection told about the engine. */
data class ConnectionInfo(
    /** The protocol of this connection (KoeWire `welcome.protocol_version`). */
    val protocolVersion: Long,
    /** Whether the host trusts this device. False only while pairing. */
    val authenticated: Boolean,
    /** The engine's identity. */
    val engine: EngineInfo?,
    /** The host's version (`auth_status.app_version`). */
    val appVersion: String,
    /** The host machine's name (`auth_status.hostname`). */
    val hostName: String?,
    /** The id the host gives this connection. */
    val clientId: String,
    /** This device's id on the host, when authenticated. */
    val deviceId: String?,
    /**
     * This device as the engine names it where a terminal is open (`welcome.terminal_device`): the same on every
     * connection of the device. Null when not authenticated.
     */
    val terminalDevice: String? = null,
    /** What the host may or may not do (KoeWire `welcome.capabilities`) and does. */
    val capabilities: Set<Capability>,
    /** The largest frame either side may send. */
    val maxFrameBytes: Long,
    /** The host's event sequence number when the session opened. */
    val lastSeq: Long,
)

/** The life of a [ProtocolSession]. */
sealed interface SessionState {
    data object Open : SessionState

    /** Ended; [error] is null when the app closed it. */
    data class Closed(val error: ConnectionError?) : SessionState
}

/** What a session delivers, in order. */
sealed interface SessionEvent {
    /** An event (`session.*`, `project.*`, `chat.upsert`, `engine.notice`), with its `seq`. */
    data class Event(val frame: Frame) : SessionEvent {
        val seq: Long get() = frame.seq ?: 0
    }

    /** A stream frame (`terminal.*`, `voice.handoff`…): live only, no `seq`, never replayed. */
    data class Stream(val frame: Frame) : SessionEvent

    /**
     * The end of the resync asked for when the session opened. With [gap] the host could not replay
     * what was missed: the state reloads with `session.list` (and `project.list`, `chat.history`).
     */
    data class Resynced(val lastSeq: Long, val replayed: Long, val gap: Boolean) : SessionEvent
}

/** Why a [ProtocolSession.call] failed. */
sealed class CallException(message: String, cause: Throwable? = null) : Exception(message, cause) {
    /** The host answered with an error. */
    class Remote(val method: String, val error: RpcError) :
        CallException("$method failed: ${error.code.rawValue}: ${error.message}") {
        val code: RpcErrorCode get() = error.code
    }

    /** No answer within the timeout. */
    class Timeout(val method: String, val timeoutMs: Long) : CallException("$method: no answer in $timeoutMs ms")

    /**
     * The connection ended before the answer ([reason] is null when the app closed it). [inFlight]: the
     * call had been sent (or was being sent), so the host may have done it; otherwise it never left.
     */
    class Disconnected(val method: String, val reason: ConnectionError?, val inFlight: Boolean = false) :
        CallException("$method: disconnected${reason?.message?.let { " ($it)" } ?: ""}", reason)

    /** A prompt of the outbox that could not be delivered within its time to live. */
    class Expired(val method: String, val ttlMs: Long) : CallException("$method: not delivered in $ttlMs ms")

    /** The host answered, but its result does not read as the schema's (a host that breaks the contract). */
    class Malformed(val method: String, cause: KoeWireException) : CallException("$method: malformed result: ${cause.message}", cause)

    /**
     * Whether the host may have done the call although no answer came: it left and its answer did not
     * arrive in time, or the connection dropped with it on its way.
     */
    val mayHaveArrived: Boolean get() = this is Timeout || (this is Disconnected && inFlight)
}

/** The answer of a call to [method], awaited at most [timeoutMs]: [CallException.Timeout] past it. */
suspend fun <T : Any> Deferred<T>.awaitAnswer(method: String, timeoutMs: Long): T =
    withTimeoutOrNull(timeoutMs) { await() } ?: throw CallException.Timeout(method, timeoutMs)

/** What the host answered, and the `seq` of its last event when it began the call: later events are not in it. */
data class Answer<out R>(val result: R, val asOfSeq: Long)

/** [call], for what the host's events keep up to date afterwards. */
suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> ProtocolSession.ask(
    method: RpcMethod<P, R>,
    params: P,
    timeoutMs: Long = ProtocolTimeouts.DEFAULT_CALL_MS,
): Answer<R> {
    val (fields, asOfSeq) = call(method.name, params.toFields(), timeoutMs)
    return try {
        Answer(method.result(KoeValue.Obj(fields)), asOfSeq)
    } catch (e: KoeWireException) {
        throw CallException.Malformed(method.name, e)
    }
}

/** Calls a method of the schema with its typed params and result. */
suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> ProtocolSession.call(
    method: RpcMethod<P, R>,
    params: P,
    timeoutMs: Long = ProtocolTimeouts.DEFAULT_CALL_MS,
): R = ask(method, params, timeoutMs).result

/**
 * Whether a connection with this `chat.watch` receives the `chat.upsert`s of [sessionId]
 * (protocol/schema/koewire/README.md «Which chats arrive»): none without a watch (null here), every
 * one with `all: true`, else those of `session_ids` (compared without case).
 */
fun ChatWatchParams?.covers(sessionId: String): Boolean {
    if (this == null) return false
    if (all == true) return true
    return sessionIds.orEmpty().any { it.equals(sessionId, ignoreCase = true) }
}
