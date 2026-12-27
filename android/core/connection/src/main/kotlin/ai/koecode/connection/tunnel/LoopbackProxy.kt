// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tunnel

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import ai.koecode.connection.monotonicMs
import java.io.Closeable
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.SocketTimeoutException
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Locale
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.concurrent.thread

/**
 * Dials a host that is not loopback straight from the device, for the proxy's requests that do not go to the
 * engine. Blocking.
 */
fun interface DirectDialer {
    /** A TCP connection to [host] (as written, an IPv6 literal in brackets) and [port], within [timeoutMs]. */
    fun dial(host: String, port: Int, timeoutMs: Long): Socket

    companion object {
        /**
         * The system's resolver and sockets. It never connects to the device's own loopback or wildcard
         * address, whatever the name resolves to: a rebound name reaches nothing of this device.
         */
        val SYSTEM: DirectDialer = DirectDialer { host, port, timeoutMs ->
            val bare = host.removePrefix("[").removeSuffix("]")
            val addresses = InetAddress.getAllByName(bare)
            if (addresses.any { it.isLoopbackAddress || it.isAnyLocalAddress }) {
                throw IOException("Resolves to this device's loopback")
            }
            var last: IOException? = null
            for (address in addresses) {
                val socket = Socket()
                try {
                    socket.connect(InetSocketAddress(address, port), timeoutMs.coerceIn(1, Int.MAX_VALUE.toLong()).toInt())
                    return@DirectDialer socket
                } catch (e: IOException) {
                    runCatching { socket.close() }
                    last = e
                }
            }
            throw last ?: IOException("No address")
        }
    }
}

/** The proxy's limits. */
data class ProxyLimits(
    /** Client connections at once; one more is closed as it is accepted. */
    val maxConnections: Int = 64,
    /** The largest request head (request line and headers). */
    val maxHeadBytes: Int = 4096,
    /** How long a request head may take to arrive, from its connection or from its first byte. */
    val headTimeoutMs: Long = 10_000,
    /** How long a direct connection may take to open. */
    val directConnectMs: Long = 10_000,
)

/**
 * The local proxy of a preview: a thin adapter that gives a web view the engine computer's loopback through
 * one engine's [LoopbackTunnelDialer]. It is not a second way to the engine: every loopback stream is a tunnel
 * of that dialer, `CONNECT localhost:<port>`, and which ports open is the engine's decision.
 *
 * - It listens on `127.0.0.1` alone, on a random port, from [start] to [stop].
 * - It wants Basic credentials ([credentials], random for each run, never written anywhere) and answers `407`
 *   without them.
 * - It takes requests in proxy form only: `CONNECT host:port`, and requests whose target is an absolute
 *   `http://` URL, which it forwards in origin form without `Proxy-Authorization` or `Proxy-Connection`. A
 *   request in origin form (a page rebound to this port), another version, a target without a port or with a
 *   port out of range, or a head over [ProxyLimits.maxHeadBytes] gets `400` and is closed. A head that has not
 *   arrived in [ProxyLimits.headTimeoutMs] is closed.
 * - A loopback target ([Loopback], on the host as written) goes to the tunnel, never to the device's own
 *   loopback; any other target is dialled directly from the device with [direct].
 * - It tunnels from [start] to [stop], whatever the preview's main frame shows: a site of the internet opened in
 *   the preview reaches the engine computer's admitted ports as it would in a browser on that computer, and a
 *   sign-in that comes back to `localhost` (OAuth) reaches the page's server.
 * - One connection carries the requests of one target at a time: a request to another target closes the
 *   previous upstream and opens its own.
 * - At most [ProxyLimits.maxConnections] connections; the next ones are closed as they are accepted.
 *
 * [onTunnelFailed] hears each tunnel that did not open (its port and why), for the preview's error page.
 */
class LoopbackProxy private constructor(
    private val tunnels: LoopbackTunnelDialer,
    private val direct: DirectDialer,
    private val limits: ProxyLimits,
    private val logger: ConnectionLogger,
    private val clock: () -> Long,
    private val onTunnelFailed: (port: Int, failure: TunnelException) -> Unit,
    /** The Basic credentials and realm of this run. */
    val credentials: ProxyCredentials,
) : Closeable {
    private val server = ServerSocket(0, BACKLOG, LOCALHOST)

    /** The port it listens on, on `127.0.0.1`. */
    val port: Int = server.localPort

    /** The host of the web view's proxy rule. */
    val host: String = LOCALHOST.hostAddress

    private val lock = Any()
    private val connections = HashSet<Connection>()
    private var stopped = false

    /** Client connections open now. */
    val connectionCount: Int get() = synchronized(lock) { connections.size }

    val isRunning: Boolean get() = synchronized(lock) { !stopped }

    private val acceptThread = thread(isDaemon = true, name = "loopback-proxy-accept") { acceptLoop() }

    init {
        logger.log("proxy_started", "engine_id" to tunnels.engineId, "port" to port)
    }

    /** Stops listening and closes every connection and the tunnels they hold. A stopped proxy stays stopped. */
    fun stop() {
        val closing = synchronized(lock) {
            if (stopped) return
            stopped = true
            connections.toList().also { connections.clear() }
        }
        // The JVM can keep the port listening until the blocked accept returns.
        // Wait outside lock so an accept racing stop can discard its socket.
        try {
            server.close()
            acceptThread.join()
        } finally {
            closing.forEach { it.close("proxy_stopped") }
        }
        logger.log("proxy_stopped", "engine_id" to tunnels.engineId, "port" to port)
    }

    override fun close() = stop()

    private fun acceptLoop() {
        while (true) {
            val socket = try {
                server.accept()
            } catch (_: IOException) {
                return
            }
            val connection = synchronized(lock) {
                when {
                    stopped -> null
                    connections.size >= limits.maxConnections -> null.also {
                        logger.log("proxy_full", "engine_id" to tunnels.engineId, "connections" to connections.size)
                    }
                    else -> Connection(socket).also { connections += it }
                }
            }
            if (connection == null) {
                runCatching { socket.close() }
                continue
            }
            thread(isDaemon = true, name = "loopback-proxy-conn") { connection.serve() }
        }
    }

    private fun verify(request: ProxyRequest): Boolean = request.proxyAuthorizations.any { value ->
        val scheme = value.substringBefore(' ')
        scheme.equals("Basic", ignoreCase = true) &&
            MessageDigest.isEqual(value.substringAfter(' ').trim().toByteArray(Charsets.ISO_8859_1), credentials.token)
    }

    /** Where a connection's requests go now: a tunnel to the engine, or a direct socket. */
    private class Upstream(val key: String, val tunnel: LoopbackTunnel?, val socket: Socket?) {
        val input: InputStream get() = tunnel?.input ?: socket!!.getInputStream()
        val output: OutputStream get() = tunnel?.output ?: socket!!.getOutputStream()

        /** Closed on purpose, to send the connection's next request elsewhere: its end is not the client's. */
        val retired = AtomicBoolean(false)

        fun close(reason: String) {
            tunnel?.close(reason)
            socket?.let { runCatching { it.close() } }
        }
    }

    /** Refused before any upstream: answered with [status] and the connection closed. */
    private class Refusal(val status: Int, val reason: String, val challenge: Boolean = false) : Exception(reason)

    private inner class Connection(private val socket: Socket) {
        private val client = ClientInput(socket, clock)
        private val out = socket.getOutputStream()
        private val writeLock = Any()
        private val closed = AtomicBoolean(false)

        @Volatile private var upstream: Upstream? = null
        private var authenticated = false

        fun serve() {
            try {
                socket.tcpNoDelay = true
                var first = true
                while (!closed.get()) {
                    val head = client.readHead(limits.maxHeadBytes, limits.headTimeoutMs, fromNow = first) ?: return
                    first = false
                    if (!handle(head)) return
                }
            } catch (e: Refusal) {
                refuse(e)
            } catch (_: IOException) {
                // The client or the upstream went away.
            } finally {
                close("closed")
            }
        }

        /** One request head; false when the connection is done (a `CONNECT` piped to its end). */
        private fun handle(head: ClientInput.Head): Boolean {
            val bytes = when (head) {
                ClientInput.Head.TooLarge -> throw Refusal(400, "head_too_large")
                ClientInput.Head.Timeout -> {
                    logger.log("proxy_refused", "engine_id" to tunnels.engineId, "status" to 0, "reason" to "head_timeout")
                    return false
                }
                is ClientInput.Head.Bytes -> head.bytes
            }
            val request = when (val parsed = ProxyRequest.parse(bytes)) {
                is BadProxyHead -> throw Refusal(400, parsed.reason)
                is ProxyRequest -> parsed
            }
            if (!authenticated) {
                if (!verify(request)) throw Refusal(407, "no_credentials", challenge = true)
                authenticated = true
            }
            val current = upstream
            val upstreamNow = if (current != null && current.key == request.target.key && !request.isConnect) {
                current
            } else {
                current?.let { retire(it) }
                open(request.target)
            }
            if (request.isConnect) {
                write("HTTP/1.1 200 Connection Established\r\n\r\n".toByteArray(Charsets.ISO_8859_1))
                startPump(upstreamNow)
                client.pipeTo(upstreamNow.output)
                return false
            }
            if (upstreamNow !== current) startPump(upstreamNow)
            val sink = upstreamNow.output
            sink.write(request.forwardedHead!!)
            when (val body = request.body) {
                ProxyRequest.Body.None -> Unit
                is ProxyRequest.Body.Length -> client.copyExactly(body.bytes, sink)
                ProxyRequest.Body.Chunked -> client.copyChunked(sink, limits.maxHeadBytes)
            }
            sink.flush()
            return true
        }

        /** A new upstream to [target]: a tunnel for a loopback one, a direct socket otherwise. */
        private fun open(target: ProxyTarget): Upstream {
            if (!target.isLoopback) {
                val socket = try {
                    direct.dial(target.host, target.port, limits.directConnectMs)
                } catch (e: IOException) {
                    throw Refusal(502, "direct_failed")
                }
                return adopt(Upstream(target.key, null, socket))
            }
            val tunnel = try {
                tunnels.open(target.port)
            } catch (e: TunnelException) {
                onTunnelFailed(target.port, e)
                throw Refusal(statusFor(e), "tunnel_${e.reason}")
            }
            return adopt(Upstream(target.key, tunnel, null))
        }

        /** Makes [candidate] this connection's upstream, unless the proxy stopped or the connection closed meanwhile. */
        private fun adopt(candidate: Upstream): Upstream {
            val adopted = synchronized(lock) {
                (!stopped && !closed.get()).also { if (it) upstream = candidate }
            }
            if (!adopted) {
                candidate.close("closed")
                throw IOException("Closed")
            }
            return candidate
        }

        private fun retire(old: Upstream) {
            old.retired.set(true)
            synchronized(lock) { if (upstream === old) upstream = null }
            old.close("next_target")
        }

        /** Copies the upstream's bytes to the client; when the upstream ends on its own, so does the connection. */
        private fun startPump(source: Upstream) {
            thread(isDaemon = true, name = "loopback-proxy-pump") {
                val buffer = ByteArray(BUFFER)
                try {
                    val input = source.input
                    while (true) {
                        val n = input.read(buffer)
                        if (n < 0) break
                        synchronized(writeLock) {
                            out.write(buffer, 0, n)
                            out.flush()
                        }
                    }
                } catch (_: IOException) {
                    // Either side closed.
                } finally {
                    if (!source.retired.get()) close("closed")
                }
            }
        }

        private fun write(bytes: ByteArray) {
            synchronized(writeLock) {
                out.write(bytes)
                out.flush()
            }
        }

        private fun refuse(refusal: Refusal) {
            logger.log("proxy_refused", "engine_id" to tunnels.engineId, "status" to refusal.status, "reason" to refusal.reason)
            val challenge = if (refusal.challenge) "Proxy-Authenticate: Basic realm=\"${credentials.realm}\"\r\n" else ""
            val head = "HTTP/1.1 ${refusal.status} ${REASONS[refusal.status] ?: "Error"}\r\n$challenge" +
                "Content-Length: 0\r\nConnection: close\r\n\r\n"
            runCatching { write(head.toByteArray(Charsets.ISO_8859_1)) }
            drainBeforeClose()
        }

        /**
         * Ends the answer and reads what the client still sends for a moment, so that closing does not reset
         * the connection and lose the answer on its way. A moment in all, by the wall clock: at most
         * [DRAIN_BYTES] and [DRAIN_MS] from its start, so a client that trickles bytes cannot hold the slot.
         */
        private fun drainBeforeClose() {
            runCatching {
                socket.shutdownOutput()
                val deadline = System.nanoTime() + DRAIN_MS * 1_000_000
                val sink = ByteArray(BUFFER)
                var left = DRAIN_BYTES
                while (left > 0) {
                    val wait = (deadline - System.nanoTime()) / 1_000_000
                    if (wait <= 0) break
                    socket.soTimeout = wait.toInt()
                    val n = socket.getInputStream().read(sink, 0, minOf(sink.size, left))
                    if (n < 0) break
                    left -= n
                }
            }
        }

        fun close(reason: String) {
            val last = synchronized(lock) {
                if (!closed.compareAndSet(false, true)) return
                connections -= this
                upstream.also { upstream = null }
            }
            last?.close(reason)
            runCatching { socket.close() }
        }
    }

    companion object {
        private const val BACKLOG = 50
        private const val BUFFER = 16 * 1024
        private const val DRAIN_MS = 1_000L
        private const val DRAIN_BYTES = 64 * 1024
        private val LOCALHOST: InetAddress = InetAddress.getByAddress("localhost", byteArrayOf(127, 0, 0, 1))

        private val REASONS = mapOf(
            400 to "Bad Request",
            403 to "Forbidden",
            407 to "Proxy Authentication Required",
            429 to "Too Many Requests",
            502 to "Bad Gateway",
            503 to "Service Unavailable",
            504 to "Gateway Timeout",
        )

        /** The engine's refusal as is when it is an error status; `504` for no answer; `502` otherwise. */
        private fun statusFor(e: TunnelException): Int = when (e) {
            is TunnelException.Refused -> e.status.takeIf { it in 400..599 } ?: 502
            is TunnelException.Timeout -> 504
            else -> 502
        }

        /** Starts a proxy to [tunnels]' engine with new random credentials. */
        fun start(
            tunnels: LoopbackTunnelDialer,
            direct: DirectDialer = DirectDialer.SYSTEM,
            limits: ProxyLimits = ProxyLimits(),
            logger: ConnectionLogger = ConnectionLogger.NONE,
            clock: () -> Long = ::monotonicMs,
            random: SecureRandom = SecureRandom(),
            onTunnelFailed: (port: Int, failure: TunnelException) -> Unit = { _, _ -> },
        ): LoopbackProxy {
            fun secret(bytes: Int): String = ByteArray(bytes).also(random::nextBytes).joinToString("") { "%02x".format(Locale.ROOT, it) }
            val credentials = ProxyCredentials(username = secret(12), password = secret(24), realm = "koecode-" + secret(12))
            return LoopbackProxy(tunnels, direct, limits, logger, clock, onTunnelFailed, credentials)
        }
    }
}

/**
 * The client side of a proxy connection: request heads read within their limits, then the bytes after them
 * (a body, or a tunnel's stream) without losing any read ahead.
 */
private class ClientInput(private val socket: Socket, private val clock: () -> Long) {
    private val source = socket.getInputStream()
    private val buffer = ByteArray(16 * 1024)
    private var start = 0
    private var end = 0

    sealed interface Head {
        class Bytes(val bytes: ByteArray) : Head

        data object TooLarge : Head

        data object Timeout : Head
    }

    /**
     * The next request head, up to and with its blank line. [fromNow]: the time limit runs from now (a new
     * connection); otherwise from its first byte, so an idle kept-alive connection waits for the next request.
     * Null when the client closed before a byte.
     */
    fun readHead(maxBytes: Int, timeoutMs: Long, fromNow: Boolean): Head? {
        val head = ByteArray(maxBytes)
        var length = 0
        var deadline = if (fromNow) clock() + timeoutMs else null
        while (true) {
            while (start < end) {
                if (length == maxBytes) return Head.TooLarge
                head[length++] = buffer[start++]
                if (length >= 4 && head[length - 4] == CR && head[length - 3] == LF && head[length - 2] == CR && head[length - 1] == LF) {
                    socket.soTimeout = 0
                    return Head.Bytes(head.copyOf(length))
                }
            }
            if (length == maxBytes) return Head.TooLarge
            val wait = deadline?.let { it - clock() }
            if (wait != null && wait <= 0) return Head.Timeout
            socket.soTimeout = wait?.coerceAtMost(POLL_MS)?.toInt() ?: 0
            val n = try {
                source.read(buffer, 0, buffer.size)
            } catch (_: SocketTimeoutException) {
                continue
            }
            if (n < 0) {
                if (length == 0) return null
                throw IOException("Closed in the middle of a request head")
            }
            start = 0
            end = n
            if (deadline == null) deadline = clock() + timeoutMs
        }
    }

    /** The next bytes: those read ahead first. */
    private fun read(into: ByteArray, max: Int): Int {
        if (start < end) {
            val n = minOf(max, end - start)
            buffer.copyInto(into, 0, start, start + n)
            start += n
            return n
        }
        return source.read(into, 0, max)
    }

    /** Copies exactly [count] bytes to [sink]. */
    fun copyExactly(count: Long, sink: OutputStream) {
        val chunk = ByteArray(BUFFER)
        var left = count
        while (left > 0) {
            val n = read(chunk, minOf(left, chunk.size.toLong()).toInt())
            if (n < 0) throw IOException("Closed in the middle of a body")
            sink.write(chunk, 0, n)
            left -= n
        }
    }

    /** Copies a chunked body to [sink] as it is, to the end of its trailer; each line at most [maxLine] bytes. */
    fun copyChunked(sink: OutputStream, maxLine: Int) {
        while (true) {
            val line = line(maxLine)
            sink.write(line)
            val size = String(line, Charsets.ISO_8859_1).trimEnd('\r', '\n').substringBefore(';').trim()
            if (size.isEmpty() || size.length > 15 || !size.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' }) {
                throw IOException("Bad chunk size")
            }
            val bytes = size.toLong(16)
            if (bytes == 0L) break
            copyExactly(bytes + 2, sink)
        }
        while (true) {
            val trailer = line(maxLine)
            sink.write(trailer)
            if (trailer.size == 2) return
        }
    }

    /** One line, with its CRLF. */
    private fun line(maxLine: Int): ByteArray {
        val line = java.io.ByteArrayOutputStream()
        val one = ByteArray(1)
        while (true) {
            if (line.size() >= maxLine) throw IOException("Line too long")
            if (read(one, 1) < 0) throw IOException("Closed in the middle of a body")
            line.write(one[0].toInt())
            if (one[0] == LF) {
                val bytes = line.toByteArray()
                if (bytes.size < 2 || bytes[bytes.size - 2] != CR) throw IOException("Bare line feed")
                return bytes
            }
        }
    }

    /** Copies everything left to [sink] until the client closes; the bytes read ahead first. */
    fun pipeTo(sink: OutputStream) {
        val chunk = ByteArray(BUFFER)
        while (true) {
            val n = read(chunk, chunk.size)
            if (n < 0) return
            sink.write(chunk, 0, n)
            sink.flush()
        }
    }

    private companion object {
        const val BUFFER = 16 * 1024
        const val POLL_MS = 250L
        const val CR: Byte = 13
        const val LF: Byte = 10
    }
}
