// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.koewire.Capability
import ai.koecode.koewire.ChatWatchParams
import ai.koecode.koewire.ClientInfo
import ai.koecode.koewire.ClientKind
import ai.koecode.koewire.DeviceCapability
import ai.koecode.koewire.Frame
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionSendParams
import ai.koecode.koewire.SessionSendResult
import java.security.cert.X509Certificate
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/** What the app is, as it tells every host (KoeWire `hello.client`, `pairing.claim.client`; the adapter's own `hello`). */
data class ClientDescription(
    /** The device's name, shown in the host's device list. */
    val deviceName: String,
    val appVersion: String,
    /** `Android 16 (API 36)`. */
    val osVersion: String,
    /** `Pixel 9`. */
    val deviceModel: String,
    val isTablet: Boolean,
    /** What the app does of what a KoeWire client may or may not do (`hello.capabilities`). */
    val capabilities: List<Capability> = emptyList(),
    /** The device calls the app answers (`hello.device_capabilities`). */
    val deviceCapabilities: List<DeviceCapability> = emptyList(),
) {
    fun toClientInfo(): ClientInfo = ClientInfo(
        kind = ClientKind.Android,
        isTablet = isTablet,
        deviceName = deviceName,
        appVersion = appVersion,
        osVersion = osVersion,
        deviceModel = deviceModel,
    )
}

/** Why a connection is opened. */
enum class SessionMode {
    /** To a paired engine: an unauthenticated answer means it forgot this device ([ConnectionError.Unpaired]). */
    Paired,

    /** To pair: the host is expected to answer unauthenticated, and the caller then claims ([PairingClaim]). */
    Pairing,
}

/** The protocol's timings. */
data class ProtocolTimeouts(
    /** A call without an answer in this time fails with [CallException.Timeout]. */
    val callMs: Long = DEFAULT_CALL_MS,
    /** From the WebSocket open to the end of the handshake (`auth_status` … `welcome`). */
    val handshakeMs: Long = 10_000,
) {
    companion object {
        const val DEFAULT_CALL_MS: Long = 15_000
        const val OUTBOX_TTL_MS: Long = 120_000
    }
}

/** Everything a protocol session needs besides its connection. */
class SessionContext(
    val client: ClientDescription,
    val mode: SessionMode,
    /** The host's memory between sessions; one per host, owned by its EngineConnection. */
    val continuity: SessionContinuity,
    /** The server's certificate from the TLS handshake (TlsInfo.serverCertificate), when there is TLS. */
    val serverCertificate: X509Certificate? = null,
    val timeouts: ProtocolTimeouts = ProtocolTimeouts(),
    val logger: ConnectionLogger = ConnectionLogger.NONE,
    /** Where the session's own coroutines (the reader, the resends) run. */
    val coroutineContext: CoroutineContext = Dispatchers.Default,
    /** The paired engine's id as the app knows it (EngineConnection.engineId); null while pairing. */
    val engineId: String? = null,
    /** Who answers the host's calls to this device; nobody while pairing. */
    val deviceRpc: DeviceRpcResponder = DeviceRpcResponder.NONE,
    /** The race owns the greeting deadline and commits the winner before effects. */
    val deferAdoption: Boolean = false,
    /** Sees every event of the session (frames with `seq`) before the state does: the connection's own needs. */
    val onEvent: (Frame) -> Unit = {},
)

/**
 * Where a host's event sequence is: the last `seq` received, and the engine run it belongs to
 * (`welcome.boot_id`: `seq` starts again from 0 when the engine restarts). Null [bootId] when the host
 * never sent one (an engine before `d876ccc`).
 */
data class SeqPosition(val seq: Long = 0, val bootId: String? = null) {
    /** Before any event: the first session starts from the host's own position instead of resyncing. */
    val isUnset: Boolean get() = seq == 0L && bootId == null
}

/**
 * What one host's sessions hand to the next one: the sequence [position],
 * the `chat.watch` subscription and the outbox of prompts. One per host, kept by its EngineConnection
 * across reconnections; a new pairing starts a new one.
 *
 * The position moves when an event is received, in the session's reader, in order with the events
 * themselves: the state applies every session's events in order, none skipped (EngineStore serves each
 * session the host opened, also one that closed before its turn), so what was received is applied.
 */
class SessionContinuity(
    outboxTtlMs: Long = ProtocolTimeouts.OUTBOX_TTL_MS,
    /** Monotonic milliseconds. */
    clock: () -> Long = ::monotonicMs,
) {
    /** The last event received from this host, and its engine run. A new session resyncs from it. */
    @Volatile var position: SeqPosition = SeqPosition()
        private set

    /** The last event `seq` received from this host; 0 before any. */
    val lastSeq: Long get() = position.seq

    /**
     * The last `chat.watch` asked for ([watchChats]), said again by every new session (the engine's watch is
     * per connection); null watches none.
     */
    @Volatile var chatWatch: ChatWatchParams? = null
        private set

    /** [chatWatch] has not reached the engine: its call failed. Asking for the same chats sends it again. */
    @Volatile var watchUnsent: Boolean = false
        private set

    /**
     * Chooses which chats arrive: remembers [watch] for every next session, and sends it now over [session]
     * when the host is connected. Throws [CallException] when that call fails ([watchUnsent] until another
     * call takes it). The only place [chatWatch] changes.
     */
    suspend fun watchChats(watch: ChatWatchParams, session: ProtocolSession?) {
        synchronized(this) {
            chatWatch = watch
            watchUnsent = session != null
        }
        if (session == null) return
        session.call(RpcMethods.ChatWatch, watch)
        watchTaken(watch)
    }

    /**
     * The engine took [watch]: the resync of a new session or a [watchChats] call. Changes nothing once a later watch
     * was asked for.
     */
    @Synchronized
    fun watchTaken(watch: ChatWatchParams) {
        if (chatWatch === watch) watchUnsent = false
    }

    /** The prompts not yet delivered. */
    val outbox: Outbox = Outbox(outboxTtlMs, clock)

    /**
     * Sends a prompt (`session.send`) through [outbox], over [session] when the host is connected, or
     * queued for its next session when it is not (null). When the connection drops before the answer,
     * the next session of this host resends it with the same `message_id` (idempotent), until it is
     * delivered or the outbox's time to live passes ([CallException.Expired]). A host's error is thrown
     * as [CallException.Remote] and not retried.
     */
    suspend fun sendPrompt(params: SessionSendParams, session: ProtocolSession?): SessionSendResult =
        outbox.submit(params, session)

    /** An event arrived: [seq] only ever moves forward. */
    fun recordSeq(seq: Long) {
        admit(seq)
    }

    /**
     * [seq] becomes the position if it is above it, in one step: false when it was received already,
     * also by another connection to the same host at the same time.
     */
    @Synchronized
    fun admit(seq: Long): Boolean {
        if (seq <= position.seq) return false
        position = position.copy(seq = seq)
        return true
    }

    /**
     * The host said where its sequence is: the first `welcome`, one after a restart, a `resync_complete`
     * with a gap. [bootId] is the run it belongs to.
     */
    @Synchronized
    fun resetSeq(seq: Long, bootId: String? = position.bootId) {
        position = SeqPosition(seq, bootId)
    }
}

/**
 * Prompts (`session.send`) waiting for their answer, kept across reconnections for [ttlMs]
 * `session.send` is idempotent by `message_id`, so a prompt resent (after a dropped
 * connection, or a call that timed out) is never duplicated.
 *
 * A prompt has at most one delivery running. One that ends without an answer hands the prompt to the
 * session open now: the same one after a timeout, the next one after a dropped connection. A prompt
 * only expires while no delivery runs: one in flight when its time runs out settles it when it ends, so
 * a late answer is not reported as [CallException.Expired] (and then resent by the user as a duplicate).
 */
class Outbox internal constructor(private val ttlMs: Long, private val clock: () -> Long) {
    private val sessions = kotlinx.coroutines.flow.MutableStateFlow<Pair<ProtocolSession, Map<String, ai.koecode.koewire.Session>>?>(null)

    fun observeSessions(connection: ProtocolSession, rows: Map<String, ai.koecode.koewire.Session>) {
        sessions.value = connection to rows
    }

    private inner class Entry(val params: SessionSendParams) {
        private val createdAt = clock()
        val result = CompletableDeferred<SessionSendResult>()

        /** Guarded by this entry: starting a delivery and expiring exclude each other. */
        private var inFlight = false

        /** How long it may still wait, in ms. */
        fun remainingMs(): Long = ttlMs - (clock() - createdAt)

        /** Starts a delivery, unless one runs or it was settled; past its time it expires instead. */
        fun begin(): Boolean = synchronized(this) {
            when {
                result.isCompleted || inFlight -> false
                remainingMs() <= 0 -> expireLocked()
                else -> {
                    inFlight = true
                    true
                }
            }
        }

        /** A delivery ended; if the prompt's time ran out meanwhile and it got no answer, it expires. */
        fun end() = synchronized(this) {
            inFlight = false
            if (remainingMs() <= 0) expireLocked()
        }

        /** Expires the prompt unless a delivery runs: that one settles it when it ends. */
        fun expireIfIdle() = synchronized(this) {
            if (!inFlight) expireLocked()
        }

        private fun expireLocked(): Boolean {
            result.completeExceptionally(CallException.Expired(RpcMethods.SessionSend.name, ttlMs))
            return false
        }
    }

    private val lock = Any()
    private val entries = LinkedHashMap<String, Entry>()

    /** The last session that flushed, and its scope: prompts submitted or handed off while it is open go through it. */
    private var current: Pair<ProtocolSession, CoroutineScope>? = null

    /** How many prompts are waiting. */
    fun size(): Int = synchronized(lock) { entries.size }

    /** The `message_id`s waiting, oldest first. */
    fun pending(): List<String> = synchronized(lock) { entries.keys.toList() }

    /**
     * Queues [params] (or joins the prompt already queued with its `message_id`), sends it now if
     * [session] or the last session that flushed is open, and waits for the answer from whichever
     * session delivers it. Without an open session (the host is not connected) it only waits: the next
     * session of the host flushes it.
     */
    internal suspend fun submit(params: SessionSendParams, session: ProtocolSession?): SessionSendResult {
        // Under the lock that flush takes: a prompt queued before a flush is flushed, one queued after
        // it sees that session.
        val (entry, target) = synchronized(lock) {
            val entry = entries.getOrPut(params.messageId) { newEntry(params) }
            entry to (session?.takeIf { it.isOpen } ?: current?.first?.takeIf { it.isOpen })
        }
        if (target != null) deliver(entry, target)
        val remaining = entry.remainingMs()
        if (remaining > 0) withTimeoutOrNull(remaining) { entry.result.await() }?.let { return it }
        entry.expireIfIdle()
        return entry.result.await()
    }

    /**
     * Resends every prompt still waiting through [session], just opened (each protocol session does it
     * once its handshake is done), in [scope]; the expired ones expire.
     */
    fun flush(session: ProtocolSession, scope: CoroutineScope) {
        val waiting = synchronized(lock) {
            current = session to scope
            entries.values.toList()
        }
        for (entry in waiting) scope.launch { deliver(entry, session) }
    }

    private fun newEntry(params: SessionSendParams): Entry = Entry(params).also { entry ->
        entry.result.invokeOnCompletion { synchronized(lock) { entries.remove(params.messageId, entry) } }
    }

    private suspend fun deliver(entry: Entry, session: ProtocolSession) {
        // Await older prompts only in this session, without holding the
        // outbox lock while they reconnect or wait for image support.
        val prior = synchronized(lock) {
            entries.values.takeWhile { it !== entry }.filter { it.params.sessionId == entry.params.sessionId }
        }
        for (older in prior) older.result.join()
        if (!session.isOpen || !entry.begin()) return
        var tryAgain = false
        try {
            if (!entry.params.images.isNullOrEmpty()) {
                // submit can start on the UI thread to preserve enqueue order.
                kotlinx.coroutines.yield()
                session.imageProblem(entry.params, sessions)?.let { code ->
                    entry.result.completeExceptionally(ImageRejected(code))
                    return
                }
            }
            entry.result.complete(session.call(RpcMethods.SessionSend, entry.params))
        } catch (e: CallException.Remote) {
            // The host refused it (a session that no longer exists…): resending would not help.
            entry.result.completeExceptionally(e)
        } catch (_: CallException.Timeout) {
            tryAgain = true
        } catch (_: CallException) {
            // Disconnected: the next session of this host sends it.
        } catch (e: CancellationException) {
            // Whoever submitted it stopped waiting: the prompt stays queued, so it goes on
            // without them, or nothing would deliver it before the next connection.
            tryAgain = true
            throw e
        } finally {
            entry.end()
            if (!entry.result.isCompleted) handOff(entry, session, tryAgain)
        }
    }

    /**
     * A delivery over [failed] ended without an answer: the session open now tries again, [failed]
     * itself only when [tryAgain] (it timed out, or its caller was cancelled, and it is still open).
     */
    private fun handOff(entry: Entry, failed: ProtocolSession, tryAgain: Boolean) {
        val (next, scope) = synchronized(lock) { current } ?: return
        if (next.isOpen && (next !== failed || tryAgain)) scope.launch { deliver(entry, next) }
    }

    private val ProtocolSession.isOpen: Boolean get() = state.value == SessionState.Open
}
