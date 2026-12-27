// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.terminals

import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.call
import ai.koecode.connection.log
import ai.koecode.koewire.Frame
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.TerminalClosed
import ai.koecode.koewire.TerminalDriveParams
import ai.koecode.koewire.TerminalDriver
import ai.koecode.koewire.TerminalIn
import ai.koecode.koewire.TerminalOut
import ai.koecode.koewire.TerminalResizeParams
import ai.koecode.koewire.TerminalSubscribeParams
import ai.koecode.koewire.TerminalSubscribeResult
import ai.koecode.koewire.TerminalUnsubscribeParams
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * The terminals an engine's screens follow, one entry per [TerminalKey], each with
 * an unlimited channel of its frames: `EngineStore.events` drops the oldest, a terminal's output cannot.
 *
 * Everything that reaches a channel does it under the store's [lock], the same one events are applied
 * under: so `terminal.subscribe` is called between two events, and the buffer it returns is in the channel
 * before any `terminal.out` read after it, even one read before the call resumed.
 *
 * - [open] registers the entry, then subscribes on the open session; [resubscribe] does it for every entry
 *   when a session opens ([TerminalFrame.Resubscribed] first, then the buffer the engine replays, then who
 *   drives, from the answer).
 * - A feed opened with `take` is the user's gesture that brings the terminal to this device (engine/docs/protocol.md,
 *   «Terminals: open on one device»): its first subscription has `drive`, only on the session open when it was
 *   opened (a take dies with its connection: no intent waits for the next one). Every other subscription takes
 *   nothing: opening a view, after a reconnection, to catch up or with the app started again, it says `resume`, and
 *   when the terminal is this device's the engine lets this connection drive its size. Where it is open is the
 *   engine's word alone (`open_on_device`, [terminalOpenOn]): the registry keeps no memory of its own.
 * - [deliver] hands each `terminal.out/driver/closed` of the session an entry is subscribed on to it.
 * - A channel holding more than [maxQueuedBytes] of output the screen has not taken is emptied and
 *   subscribed again: the engine's buffer replaces what was waiting, nothing is dropped silently.
 * - `terminal.unsubscribe` goes under the lock too, and only while no other feed follows the terminal:
 *   the engine's subscription is per connection, so a late one would cut a new feed's off.
 */
internal class TerminalRegistry(
    private val engineId: String,
    private val scope: CoroutineScope,
    private val lock: Mutex,
    /** The open protocol session, null while not connected. */
    private val currentSession: () -> ProtocolSession?,
    /** The device a session's agent terminal is open on, as its session says it. */
    private val agentTerminalOpenOn: (sessionId: String) -> String?,
    private val logger: ConnectionLogger,
    private val maxQueuedBytes: Long,
) {
    private val entries = ConcurrentHashMap<TerminalKey, Entry>()

    /** What is typed in terminals nobody follows, sent in order. */
    private val unfollowed by lazy {
        Channel<Pair<ProtocolSession, TerminalIn>>(Channel.UNLIMITED).also { typed ->
            scope.launch { for ((session, input) in typed) type(session, input) }
        }
    }

    /**
     * Registers [key] and subscribes it on the open session (or the next one), [cols]×[rows]; with [take], the first
     * subscription on the session open now takes the terminal (`drive`).
     */
    fun open(key: TerminalKey, cols: Int, rows: Int, take: Boolean = false): TerminalFeed {
        val entry = Entry(key, cols, rows, if (take) currentSession() else null)
        // A second screen on the same terminal takes it over: the first one's frames end.
        entries.put(key, entry)?.end()
        // The store is closed: nothing will subscribe it.
        if (!scope.isActive) entry.end()
        scope.launch { entry.outbox() }
        scope.launch { lock.withLock { currentSession()?.let { subscribe(entry, it) } } }
        return entry
    }

    /** [EngineStore.typeInTerminal]. */
    fun type(key: TerminalKey, bytes: ByteArray) {
        val entry = entries[key]
        val session = entry?.session ?: currentSession() ?: return
        if (bytes.isEmpty() || isElsewhere(key)) return
        if (entry?.session != null) entry.type(bytes) else unfollowed.trySend(session to TerminalIn(key.sessionId, key.slot, bytes))
    }

    /** [EngineStore.isTerminalElsewhere]: as its feed last said, or without one its session (the agent's terminal). */
    fun isElsewhere(key: TerminalKey): Boolean {
        val entry = entries[key]
        val session = entry?.session ?: currentSession() ?: return false
        val openOn = entry?.openOn ?: agentTerminalOpenOn(key.sessionId)?.takeIf { key.slot == TerminalKey.AGENT }.let { terminalOpenOn(session.host.terminalDevice, it, null) }
        return openOn is TerminalOpenOn.Elsewhere
    }

    /** `terminal.in` on [session]; a failure is only logged (a keystroke without connection is dropped). */
    private suspend fun type(session: ProtocolSession, input: TerminalIn) {
        try {
            session.send(Frame(input))
        } catch (e: CallException) {
            logger.log("terminal_send_failed", "engine_id" to engineId, "session_id" to input.sessionId, "slot" to input.slot, "error" to e::class.simpleName, "message" to e.message)
        }
    }

    /**
     * Under the lock: a stream frame of [session], to the terminal it belongs to (if any follows it there). Whether it
     * is a terminal's.
     */
    fun deliver(session: ProtocolSession, frame: Frame): Boolean {
        when (val m = frame.message) {
            is TerminalOut -> entryOn(session, m.sessionId, m.slot)?.output(m.data)
            is TerminalDriver -> entryOn(session, m.sessionId, m.slot)?.driver(session, m)
            is TerminalClosed -> entryOn(session, m.sessionId, m.slot)?.closed(m)
            else -> return false
        }
        return true
    }

    /** Under the lock, when [session] opens: every terminal open subscribes again, with its last size. */
    suspend fun resubscribe(session: ProtocolSession) {
        for (entry in entries.values.toList()) subscribe(entry, session)
    }

    /** The store closes: every feed's frames end. */
    fun endAll() {
        for (entry in entries.values.toList()) entry.end()
        entries.clear()
    }

    private fun entryOn(session: ProtocolSession, sessionId: String, slot: String): Entry? =
        entries[TerminalKey(sessionId, slot)]?.takeIf { it.session === session }

    /**
     * Under the lock: `terminal.subscribe` on [session], then [TerminalFrame.Resubscribed] (when it had been
     * subscribed before) and the buffer. A dropped connection leaves it to the next session; a refusal is
     * [TerminalFrame.Failed].
     */
    private suspend fun subscribe(entry: Entry, session: ProtocolSession) {
        if (!entry.wantsSubscription(session)) return
        val (cols, rows) = entry.size
        val drive = entry.takes(session)
        // A screen's subscription: the engine gives the terminal back while it is still this device's.
        val resume = !drive
        val result = try {
            session.call(RpcMethods.TerminalSubscribe, TerminalSubscribeParams(entry.key.sessionId, entry.key.slot, cols.toLong(), rows.toLong(), drive = drive, resume = if (resume) true else null))
        } catch (e: CallException.Disconnected) {
            return
        } catch (e: CallException) {
            logger.log("terminal_subscribe_failed", "engine_id" to engineId, "session_id" to entry.key.sessionId, "slot" to entry.key.slot, "error" to e::class.simpleName, "message" to e.message)
            entry.send(TerminalFrame.Failed(e))
            return
        }
        entry.subscribed(session, result)
    }

    /**
     * `terminal.unsubscribe` of [key] on [session], under the lock, unless a feed follows [key] again by
     * then: its `terminal.subscribe` (before or after this) keeps the connection's subscription.
     */
    private fun unsubscribe(key: TerminalKey, session: ProtocolSession) {
        scope.launch {
            lock.withLock {
                if (entries.containsKey(key)) return@withLock
                try {
                    session.call(RpcMethods.TerminalUnsubscribe, TerminalUnsubscribeParams(key.sessionId, key.slot))
                } catch (e: CallException) {
                    logger.log("terminal_send_failed", "engine_id" to engineId, "session_id" to key.sessionId, "slot" to key.slot, "error" to e::class.simpleName, "message" to e.message)
                }
            }
        }
    }

    /** One terminal followed: its channel of frames, its size and what it sends. */
    private inner class Entry(
        override val key: TerminalKey,
        cols: Int,
        rows: Int,
        /** The session the user's take goes through, until its first subscription there; null without one. */
        @Volatile private var takeOn: ProtocolSession?,
    ) : TerminalFeed {
        private val channel = Channel<TerminalFrame>(Channel.UNLIMITED)
        private val ops = Channel<Op>(Channel.UNLIMITED)

        /** Bytes of [TerminalFrame.Output] in [channel] the screen has not taken yet. */
        private val queuedBytes = AtomicLong()

        /** The session it is subscribed on; null before and once closed. */
        @Volatile var session: ProtocolSession? = null
            private set

        /**
         * Past its cap, subscribing again on [session]: the output read meanwhile is in the buffer that comes,
         * so it is skipped. Keys still go, the engine's subscription is alive.
         */
        @Volatile private var catchingUp = false

        /** The view's last size: the one it subscribes with. */
        @Volatile var size: Pair<Int, Int> = cols to rows
            private set

        @Volatile private var driving = false

        /** Where the engine last said it is open; null until it did. */
        @Volatile var openOn: TerminalOpenOn? = null
            private set
        var subscribedBefore = false
            private set

        private var closed = false

        /** `terminal.closed` came: the PTY is gone, nothing to subscribe to again. */
        private var ended = false

        override val frames: Flow<TerminalFrame> = flow {
            for (frame in channel) {
                if (frame is TerminalFrame.Output) queuedBytes.updateAndGet { (it - frame.bytes.size).coerceAtLeast(0) }
                emit(frame)
            }
        }

        override fun type(bytes: ByteArray) {
            if (bytes.isNotEmpty()) ops.trySend(Op.Type(bytes))
        }

        override fun resize(cols: Int, rows: Int) {
            size = cols to rows
            ops.trySend(Op.Resize(cols, rows))
        }

        override fun drive(cols: Int, rows: Int) {
            size = cols to rows
            ops.trySend(Op.Drive(cols, rows))
        }

        override fun close() {
            val subscribedOn = synchronized(this) {
                if (closed) return
                closed = true
                session.also { session = null }
            }
            entries.remove(key, this)
            channel.close()
            ops.close()
            if (subscribedOn != null && !ended) unsubscribe(key, subscribedOn)
        }

        /** Another screen opened the same terminal: this one's frames end, the engine keeps the subscription. */
        fun end() {
            synchronized(this) {
                closed = true
                session = null
            }
            channel.close()
            ops.close()
        }

        fun wantsSubscription(on: ProtocolSession): Boolean = synchronized(this) { !closed && !ended && (session !== on || catchingUp) }

        /** Whether a subscription on [on] takes the terminal: the take's first one, on its session. Asked once. */
        fun takes(on: ProtocolSession): Boolean = (takeOn === on).also { takeOn = null }

        /** The engine's answer to `terminal.subscribe` on [on]: its buffer, then who drives, as `terminal.driver`. */
        fun subscribed(on: ProtocolSession, result: TerminalSubscribeResult) {
            val isMe = drives(on, result.driverClientId)
            val openOn = terminalOpenOn(on.host.terminalDevice, result.openOnDevice, result.openOn)
            val stillOpen = synchronized(this) {
                if (!closed) {
                    session = on
                    driving = isMe
                    this.openOn = openOn
                    catchingUp = false
                }
                !closed
            }
            if (!stillOpen) {
                // Closed while the call was in flight: nobody follows it any more.
                unsubscribe(key, on)
                return
            }
            if (subscribedBefore) send(TerminalFrame.Resubscribed)
            subscribedBefore = true
            queuedBytes.addAndGet(result.buffer.size.toLong())
            send(TerminalFrame.Output(result.buffer))
            send(TerminalFrame.Driver(result.driverClientId, result.cols.toInt(), result.rows.toInt(), isMe, openOn))
        }

        fun output(bytes: ByteArray) {
            if (catchingUp) return
            if (queuedBytes.addAndGet(bytes.size.toLong()) <= maxQueuedBytes) {
                send(TerminalFrame.Output(bytes))
                return
            }
            // The screen is not keeping up (the app in the background, a chatty process): empty the channel
            // and ask the engine for its buffer again. The frames read until then are in that buffer.
            logger.log("terminal_overflow", "engine_id" to engineId, "session_id" to key.sessionId, "slot" to key.slot, "max_bytes" to maxQueuedBytes)
            catchingUp = true
            while (channel.tryReceive().isSuccess) Unit
            queuedBytes.set(0)
            scope.launch { lock.withLock { currentSession()?.let { subscribe(this@Entry, it) } } }
        }

        fun driver(on: ProtocolSession, m: TerminalDriver) {
            val isMe = drives(on, m.driverClientId)
            driving = isMe
            val openOn = terminalOpenOn(on.host.terminalDevice, m.openOnDevice, m.openOn)
            this.openOn = openOn
            send(TerminalFrame.Driver(m.driverClientId, m.cols.toInt(), m.rows.toInt(), isMe, openOn))
        }

        fun closed(m: TerminalClosed) {
            synchronized(this) { ended = true }
            send(TerminalFrame.Closed(m.reason))
        }

        fun send(frame: TerminalFrame) {
            channel.trySend(frame)
        }

        /** What the screen asked, sent in order: a keystroke never overtakes the resize before it. */
        suspend fun outbox() {
            for (op in ops) {
                val on = session
                when (op) {
                    is Op.Type -> on?.let { type(it, TerminalIn(key.sessionId, key.slot, op.bytes)) }
                    is Op.Resize -> if (driving) on?.let { send(it) { call(RpcMethods.TerminalResize, TerminalResizeParams(key.sessionId, key.slot, op.cols.toLong(), op.rows.toLong())) } }
                    is Op.Drive -> on?.let { send(it) { call(RpcMethods.TerminalDrive, TerminalDriveParams(key.sessionId, key.slot, op.cols.toLong(), op.rows.toLong())) } }
                }
            }
        }

        /** Runs [block] on [session]; a failure is only logged (a keystroke without connection is dropped). */
        private suspend fun send(session: ProtocolSession, block: suspend ProtocolSession.() -> Unit) {
            try {
                session.block()
            } catch (e: CallException) {
                logger.log("terminal_send_failed", "engine_id" to engineId, "session_id" to key.sessionId, "slot" to key.slot, "error" to e::class.simpleName, "message" to e.message)
            }
        }
    }

    /** Whether [driverClientId] is this connection, [on]. */
    private fun drives(on: ProtocolSession, driverClientId: String?): Boolean = driverClientId != null && driverClientId == on.host.clientId

    private sealed interface Op {
        class Type(val bytes: ByteArray) : Op

        data class Resize(val cols: Int, val rows: Int) : Op

        data class Drive(val cols: Int, val rows: Int) : Op
    }
}
