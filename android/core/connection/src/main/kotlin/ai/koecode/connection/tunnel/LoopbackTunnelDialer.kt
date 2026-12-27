// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tunnel

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.engine.ConnectionRoute
import ai.koecode.connection.engine.TailcatRoute
import ai.koecode.connection.log
import ai.koecode.connection.monotonicMs
import ai.koecode.connection.tls.ServerTrustPolicy
import java.io.Closeable
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.Socket
import java.net.SocketTimeoutException
import java.util.concurrent.Semaphore
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong

/**
 * Where an engine's live KoeWire connection goes, so its tunnels go the same way: the [route] it took (one of its
 * hosts, or its Tailcat tunnel, then [tailcat]), the engine's [port] and the [trust] that pins it.
 */
class TunnelWay(
    val route: ConnectionRoute,
    val port: Int,
    val trust: ServerTrustPolicy,
    val tailcat: TailcatRoute? = null,
) {
    override fun toString(): String = "TunnelWay($route, $port)"
}

/**
 * Opens raw TLS connections to an engine for its tunnels: the KoeWire's own TLS ([ai.koecode.connection.tls.MutualTls]:
 * TLS 1.3, the device's certificate, the engine's pin), with ALPN `http/1.1`, by the way of [TunnelWay]. Blocking.
 * The app's is [ai.koecode.connection.engine.TransportDialer]; the tests put a plain one behind it.
 */
fun interface TunnelSocketOpener {
    /**
     * A TLS socket to the engine by [way], its handshake done within [timeoutMs]. Throws
     * [TunnelException.PinRejected] when the server is not the pinned engine, [TunnelException.Unreachable]
     * when it cannot be reached.
     */
    fun openTls(way: TunnelWay, timeoutMs: Long): Socket

    companion object {
        /** No way to the engine: every tunnel fails as unreachable. */
        val NONE: TunnelSocketOpener = TunnelSocketOpener { _, _ -> throw TunnelException.Unreachable(IOException("No tunnel sockets")) }
    }
}

/** Why a tunnel did not open. None is retried: the caller fails that request and goes on. */
sealed class TunnelException(message: String, cause: Throwable? = null) : IOException(message, cause) {
    /** A short name for the log, the same for every engine. */
    abstract val reason: String

    /** No authenticated KoeWire connection to the engine now. */
    class NotConnected : TunnelException("No KoeWire connection") {
        override val reason = "not_connected"
    }

    /** The engine did not announce `localhost_tunnel`: it is older than the tunnel. */
    class Unsupported : TunnelException("The engine has no localhost_tunnel") {
        override val reason = "unsupported"
    }

    /** The engine answered [status] (`403`: nothing it admits listens there, `429`, `503`…). */
    class Refused(val status: Int) : TunnelException("The engine answered $status") {
        override val reason = "refused_$status"
    }

    /** The engine closed without an answer: it does not let this device in now (revoked, no live KoeWire). */
    class ClosedWithoutAnswer : TunnelException("The engine closed without an answer") {
        override val reason = "closed"
    }

    /** The answer was not HTTP. */
    class Malformed : TunnelException("The engine's answer is not HTTP") {
        override val reason = "malformed"
    }

    /** The answer's head was larger than [LoopbackTunnelDialer.MAX_HEAD_BYTES]. */
    class TooLarge : TunnelException("The engine's answer is too large") {
        override val reason = "too_large"
    }

    /** No answer in time. */
    class Timeout : TunnelException("No answer from the engine in time") {
        override val reason = "timeout"
    }

    /** The server is not the pinned engine. */
    class PinRejected(cause: Throwable? = null) : TunnelException("The server is not the paired engine", cause) {
        override val reason = "pin_rejected"
    }

    /** The engine cannot be reached that way. */
    class Unreachable(cause: Throwable? = null) : TunnelException("The engine cannot be reached: ${cause?.message}", cause) {
        override val reason = "unreachable"
    }

    /** The KoeWire connection ended (lost, revoked, moved to another route) while the tunnel opened. */
    class Ended : TunnelException("The KoeWire connection ended") {
        override val reason = "p4_closed"
    }
}

/** How long a tunnel may take to open. */
data class TunnelTimeouts(
    /** To reach the engine (TCP, or a stream in the Tailcat tunnel), and again for the TLS handshake. */
    val connectMs: Long = 10_000,
    /** From the `CONNECT` sent to the engine's whole answer. */
    val answerMs: Long = 10_000,
)

/**
 * The tunnel dialer of one engine (protocol/schema/koewire/README.md, «Loopback tunnel»), shared by everything that wants a
 * stream to a port of the engine computer's loopback: the preview's proxy now, a port forward later. Nothing
 * in it is about web previews.
 *
 * It opens tunnels only while the engine's KoeWire connection is up and its `welcome` announced `localhost_tunnel`
 * ([attach]), and by that connection's way: the same host, or a new stream in the same Tailcat tunnel. For
 * each tunnel it opens a new TLS connection, sends exactly `CONNECT localhost:<port>`, and on `200` hands
 * over the stream ([LoopbackTunnel]). Any other answer, a head over [MAX_HEAD_BYTES], a close or no answer in
 * time is a [TunnelException], never retried. Which ports are allowed is the engine's decision alone.
 *
 * At most [maxOpening] tunnels open at once, from the socket to the engine's answer; the next ones wait their
 * turn, within [TunnelTimeouts.connectMs]. The engine closes at accept a connection of a device that already has
 * that many still pending through its Tailcat tunnel (handshake or `CONNECT` not done), and a page opens more
 * than that at once as it loads.
 *
 * When that KoeWire connection ends ([detach]: lost, revoked, unpaired, stopped, or replaced by one on another
 * route), every tunnel it opened, and every one still opening, is closed. Each tunnel is logged when it closes
 * (engine, port, why, bytes each way), never its bytes.
 */
class LoopbackTunnelDialer(
    val engineId: String,
    private val opener: TunnelSocketOpener,
    private val timeouts: TunnelTimeouts = TunnelTimeouts(),
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    private val clock: () -> Long = ::monotonicMs,
    maxOpening: Int = MAX_OPENING,
) {
    private sealed interface Live {
        data object None : Live

        /** The connection is up, but its engine has no tunnel. */
        class Unsupported(val token: Any) : Live

        class Ready(val token: Any, val way: TunnelWay) : Live
    }

    private val lock = Any()
    private var live: Live = Live.None

    /** Sockets still opening and tunnels open, of the current connection. */
    private val opening = HashSet<Socket>()
    private val open = HashSet<LoopbackTunnel>()

    /** The turns to open a tunnel, taken in order. */
    private val turns = Semaphore(maxOpening, true)

    /** Whether a tunnel can be opened now (a KoeWire connection up, with `localhost_tunnel`). */
    val isReady: Boolean get() = synchronized(lock) { live is Live.Ready }

    /** How many tunnels are open now. */
    val openCount: Int get() = synchronized(lock) { open.size }

    /**
     * The KoeWire connection [token] (any object that names it) is up by [way]; [supported]: its `welcome`
     * announced `localhost_tunnel`. Tunnels of an earlier connection still open are closed.
     */
    fun attach(token: Any, way: TunnelWay, supported: Boolean) {
        val closing = synchronized(lock) {
            live = if (supported) Live.Ready(token, way) else Live.Unsupported(token)
            drain()
        }
        closeAll(closing, "p4_replaced")
    }

    /** The KoeWire connection [token] ended: no new tunnel, and every tunnel it opened is closed. */
    fun detach(token: Any) {
        val closing = synchronized(lock) {
            val current = live
            val mine = (current as? Live.Ready)?.token === token || (current as? Live.Unsupported)?.token === token
            if (!mine) return
            live = Live.None
            drain()
        }
        closeAll(closing, "p4_closed")
    }

    /**
     * Opens a tunnel to [port] of the engine computer's loopback. Blocking: at most [TunnelTimeouts.connectMs] for
     * its turn, and then [TunnelTimeouts.connectMs] plus [TunnelTimeouts.answerMs]. Throws [TunnelException].
     */
    fun open(port: Int): LoopbackTunnel {
        require(port in 1..65535) { "Port $port out of range" }
        val turn = try {
            turns.tryAcquire(timeouts.connectMs, TimeUnit.MILLISECONDS)
        } catch (_: InterruptedException) {
            Thread.currentThread().interrupt()
            throw fail(port, TunnelException.Ended())
        }
        if (!turn) throw fail(port, TunnelException.Timeout())
        try {
            return openInTurn(port)
        } finally {
            turns.release()
        }
    }

    private fun openInTurn(port: Int): LoopbackTunnel {
        val ready = when (val current = synchronized(lock) { live }) {
            Live.None -> throw fail(port, TunnelException.NotConnected())
            is Live.Unsupported -> throw fail(port, TunnelException.Unsupported())
            is Live.Ready -> current
        }
        val socket = try {
            opener.openTls(ready.way, timeouts.connectMs)
        } catch (e: TunnelException) {
            throw fail(port, e)
        } catch (e: IOException) {
            throw fail(port, TunnelException.Unreachable(e))
        }
        if (!track(ready.token) { opening += socket }) {
            closeQuietly(socket)
            throw fail(port, TunnelException.Ended())
        }
        try {
            val leftover = try {
                connect(socket, port)
            } catch (e: TunnelException) {
                throw if (stillLive(ready.token)) e else TunnelException.Ended()
            } catch (e: IOException) {
                // A socket closed under it by [detach], or a connection that broke.
                throw if (stillLive(ready.token)) TunnelException.ClosedWithoutAnswer() else TunnelException.Ended()
            }
            val tunnel = LoopbackTunnel(engineId, port, socket, leftover, clock, logger, ::forget)
            if (!track(ready.token) { opening -= socket; open += tunnel }) {
                tunnel.close("p4_closed")
                throw TunnelException.Ended()
            }
            logger.log("tunnel_open", "engine_id" to engineId, "port" to port, "route" to routeKind(ready.way))
            return tunnel
        } catch (e: TunnelException) {
            synchronized(lock) { opening -= socket }
            closeQuietly(socket)
            throw fail(port, e)
        }
    }

    /** Sends the request and reads the answer's head; on `200`, the bytes that came after it. */
    private fun connect(socket: Socket, port: Int): ByteArray {
        val deadline = clock() + timeouts.answerMs
        val request = connectRequest(port)
        socket.getOutputStream().apply {
            write(request.encodeToByteArray())
            flush()
        }
        val input = socket.getInputStream()
        val head = ByteArray(MAX_HEAD_BYTES)
        var filled = 0
        while (true) {
            val left = deadline - clock()
            if (left <= 0) throw TunnelException.Timeout()
            socket.soTimeout = left.coerceAtMost(Int.MAX_VALUE.toLong()).toInt()
            val read = try {
                input.read(head, filled, head.size - filled)
            } catch (e: SocketTimeoutException) {
                throw TunnelException.Timeout()
            }
            if (read < 0) {
                if (filled == 0) throw TunnelException.ClosedWithoutAnswer()
                throw if (looksLikeHttp(head, filled)) TunnelException.ClosedWithoutAnswer() else TunnelException.Malformed()
            }
            filled += read
            val end = headEnd(head, filled)
            if (end < 0) {
                if (!looksLikeHttp(head, filled)) throw TunnelException.Malformed()
                if (filled == head.size) throw TunnelException.TooLarge()
                continue
            }
            val status = status(String(head, 0, end, Charsets.ISO_8859_1)) ?: throw TunnelException.Malformed()
            if (status != 200) throw TunnelException.Refused(status)
            socket.soTimeout = 0
            return head.copyOfRange(end, filled)
        }
    }

    /** Runs [change] if [token] is still the live connection's. */
    private inline fun track(token: Any, change: () -> Unit): Boolean = synchronized(lock) {
        if (!liveIs(token)) return false
        change()
        true
    }

    private fun stillLive(token: Any): Boolean = synchronized(lock) { liveIs(token) }

    private fun liveIs(token: Any): Boolean = (live as? Live.Ready)?.token === token

    private fun forget(tunnel: LoopbackTunnel) {
        synchronized(lock) { open -= tunnel }
    }

    /** Under [lock]: takes every socket and tunnel of the connection that ends. */
    private fun drain(): List<Closeable> {
        val all = opening.toList() + open.toList()
        opening.clear()
        open.clear()
        return all
    }

    private fun closeAll(closing: List<Closeable>, reason: String) {
        for (item in closing) {
            if (item is LoopbackTunnel) item.close(reason) else closeQuietly(item)
        }
    }

    private fun fail(port: Int, e: TunnelException): TunnelException {
        logger.log("tunnel_failed", "engine_id" to engineId, "port" to port, "reason" to e.reason)
        return e
    }

    private fun routeKind(way: TunnelWay): String = if (way.route == ConnectionRoute.Tailcat) "tailcat" else "host"

    companion object {
        /** The largest answer head read from the engine; its own requests are limited the same. */
        const val MAX_HEAD_BYTES: Int = 4096

        /** Tunnels opening at once: the engine's cap on a device's pending connections through its Tailcat tunnel. */
        const val MAX_OPENING: Int = 4

        /** The `CONNECT` sent to the engine for [port], byte for byte: always to `localhost`, whatever the page wrote. */
        internal fun connectRequest(port: Int): String = "CONNECT localhost:$port HTTP/1.1\r\nHost: localhost:$port\r\n\r\n"

        private val STATUS = Regex("^HTTP/1\\.[01] (\\d{3})(?: .*)?$")

        private fun status(head: String): Int? = STATUS.matchEntire(head.substringBefore("\r\n"))?.groupValues?.get(1)?.toInt()

        /** The index just after the first CRLF CRLF, or -1. */
        private fun headEnd(buffer: ByteArray, length: Int): Int {
            for (i in 3 until length) {
                if (buffer[i - 3] == CR && buffer[i - 2] == LF && buffer[i - 1] == CR && buffer[i] == LF) return i + 1
            }
            return -1
        }

        /** Whether the first bytes can still be the start of `HTTP/1.x`. */
        private fun looksLikeHttp(buffer: ByteArray, length: Int): Boolean {
            val prefix = "HTTP/1."
            for (i in 0 until minOf(length, prefix.length)) if (buffer[i] != prefix[i].code.toByte()) return false
            return true
        }

        private const val CR: Byte = 13
        private const val LF: Byte = 10

        private fun closeQuietly(closeable: Closeable) {
            runCatching { closeable.close() }
        }
    }
}

/**
 * One open tunnel: a byte stream to a port of the engine computer's loopback. [input] starts with whatever
 * came after the engine's `200` in the same read. Closing it, from either side or by its dialer, closes the
 * connection and logs it once with its bytes each way.
 */
class LoopbackTunnel internal constructor(
    val engineId: String,
    val port: Int,
    private val socket: Socket,
    leftover: ByteArray,
    private val clock: () -> Long,
    private val logger: ConnectionLogger,
    private val onClosed: (LoopbackTunnel) -> Unit,
) : Closeable {
    private val openedAt = clock()
    private val closed = AtomicBoolean(false)
    private val up = AtomicLong()
    private val down = AtomicLong()

    /** Bytes sent to the server. */
    val bytesUp: Long get() = up.get()

    /** Bytes received from the server. */
    val bytesDown: Long get() = down.get()

    val isClosed: Boolean get() = closed.get()

    val input: InputStream = object : InputStream() {
        private var pending = leftover
        private var offset = 0
        private val source = socket.getInputStream()

        override fun read(): Int {
            val one = ByteArray(1)
            return if (read(one, 0, 1) < 0) -1 else one[0].toInt() and 0xff
        }

        override fun read(b: ByteArray, off: Int, len: Int): Int {
            if (len == 0) return 0
            if (offset < pending.size) {
                val n = minOf(len, pending.size - offset)
                pending.copyInto(b, off, offset, offset + n)
                offset += n
                if (offset == pending.size) pending = EMPTY
                down.addAndGet(n.toLong())
                return n
            }
            val n = source.read(b, off, len)
            if (n > 0) down.addAndGet(n.toLong())
            return n
        }

        override fun close() = this@LoopbackTunnel.close()
    }

    val output: OutputStream = object : OutputStream() {
        private val sink = socket.getOutputStream()

        override fun write(b: Int) = write(byteArrayOf(b.toByte()), 0, 1)

        override fun write(b: ByteArray, off: Int, len: Int) {
            sink.write(b, off, len)
            up.addAndGet(len.toLong())
        }

        override fun flush() = sink.flush()

        override fun close() = this@LoopbackTunnel.close()
    }

    /** Closes it; [reason] goes to the log (`closed` by its user, `p4_closed` when the connection ended…). */
    fun close(reason: String) {
        if (!closed.compareAndSet(false, true)) return
        runCatching { socket.close() }
        onClosed(this)
        logger.log(
            "tunnel_closed",
            "engine_id" to engineId,
            "port" to port,
            "reason" to reason,
            "bytes_up" to bytesUp,
            "bytes_down" to bytesDown,
            "duration_ms" to (clock() - openedAt),
        )
    }

    override fun close() = close("closed")

    override fun toString(): String = "LoopbackTunnel($engineId, $port)"

    private companion object {
        val EMPTY = ByteArray(0)
    }
}
