// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import android.util.Log
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.DataInputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.URI
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64
import java.util.concurrent.ConcurrentHashMap
import kotlin.concurrent.thread

/**
 * An HTTP proxy for the web view tests, on `127.0.0.1` at a random port. It records every request line it
 * receives, with its headers, and answers every target itself: nothing listens
 * on the targets' ports, so a request that skips the proxy fails to load instead of passing by accident.
 *
 * What it answers, by path, whatever the host: `/api` a text any origin may read, `/app` a page that fetches
 * `/api` from the port in its `api` query and opens a WebSocket to its own host at `/hmr`, any WebSocket
 * upgrade an echo, anything else a small page. A request in absolute form (`GET http://host:port/path`) is
 * answered on its connection; a `CONNECT` gets `200` and then the tunnel's own requests are answered the same
 * way (a TLS handshake inside it is recorded and closed). A request that is not in proxy form gets `400`.
 * `/redirect` answers `302` to `/login` (a page titled [LOGIN_TITLE]) on the same host and port, or on the port in
 * its `port` query.
 * `/private` is a page that asks for its own credentials: `401` with `WWW-Authenticate: Basic` and the realm in its
 * `realm` query, until the request has an `Authorization`.
 *
 * With [credentials], every request without their `Proxy-Authorization` gets `407` with
 * `Proxy-Authenticate: Basic` and their realm, whatever its form, and opens nothing. [opened] lists the targets the
 * proxy did serve or tunnel to, the ones a real proxy would have dialled.
 */
class RecordingProxy(val credentials: Credentials? = null) : AutoCloseable {

    /** Basic credentials the proxy asks for, with the realm of its `407`. */
    data class Credentials(val user: String, val password: String, val realm: String) {
        /** The `Proxy-Authorization` they make. */
        val header: String get() = basic(user, password)

        companion object {
            fun random() = Credentials(randomText(), randomText(), randomText())
        }
    }

    /** A request as the proxy read it. [tunnelled] when it came inside a `CONNECT`; [line] is then its own line. */
    data class Received(val line: String, val headers: Map<String, String>, val tunnelled: Boolean)

    private val server = freshServer()
    val port: Int = server.localPort

    private val lock = Object()
    private val received = mutableListOf<Received>()
    private val opened = mutableListOf<String>()
    private val open = ConcurrentHashMap.newKeySet<Socket>()

    init {
        thread(name = "recording-proxy", isDaemon = true) {
            while (!server.isClosed) {
                val socket = runCatching { server.accept() }.getOrNull() ?: break
                open += socket
                thread(isDaemon = true) {
                    runCatching { serve(socket) }
                        // The web view closing a connection is no news; anything else is the proxy's own fault.
                        .onFailure { if (it !is IOException) Log.w(TAG, "proxy connection failed", it) }
                    open -= socket
                }
            }
        }
    }

    /** The targets (`host:port`) the proxy served or opened a tunnel to, in order. */
    fun opened(): List<String> = synchronized(lock) { opened.toList() }

    /** What the proxy has received so far, in order. */
    fun received(): List<Received> = synchronized(lock) { received.toList() }

    /** Waits until the proxy has received a request that [matches], at most [timeoutMs]. */
    fun await(what: String, timeoutMs: Long = WAIT_MS, matches: (Received) -> Boolean): Received {
        val until = System.currentTimeMillis() + timeoutMs
        synchronized(lock) {
            while (true) {
                received.firstOrNull(matches)?.let { return it }
                val left = until - System.currentTimeMillis()
                check(left > 0) { "Timed out waiting for $what; the proxy received ${received.map { it.line }}" }
                lock.wait(left)
            }
        }
    }

    override fun close() {
        server.close()
        open.forEach { runCatching { it.close() } }
    }

    private fun record(request: Received) = synchronized(lock) {
        received += request
        lock.notifyAll()
    }

    private fun open(target: String) = synchronized(lock) { opened += target }

    private fun serve(socket: Socket) = socket.use {
        val input = BufferedInputStream(it.getInputStream())
        val output = it.getOutputStream()
        while (true) {
            val head = readHead(input) ?: return
            record(Received(head.line, head.headers, tunnelled = false))
            val target = head.line.split(' ').getOrElse(1) { "" }
            when {
                credentials != null && head.headers["proxy-authorization"] != credentials.header -> {
                    head.headers["content-length"]?.toLongOrNull()?.let { length -> readExactly(input, length.toInt()) }
                    respond(
                        output, "407 Proxy Authentication Required", "text/html; charset=utf-8", CHALLENGE_PAGE.toByteArray(),
                        extra = "Proxy-Authenticate: Basic realm=\"${credentials.realm}\"\r\n",
                    )
                }
                head.line.startsWith("CONNECT ") -> {
                    open(target)
                    output.write("HTTP/1.1 200 Connection established\r\n\r\n".toByteArray())
                    output.flush()
                    tunnel(input, output)
                    return
                }
                target.startsWith("http://") -> {
                    val uri = URI(target)
                    open("${uri.host}:${uri.port}")
                    if (!answer(head, uri, input, output)) return
                }
                else -> {
                    respond(output, "400 Bad Request", "text/plain", "not a proxy request".toByteArray(), keepAlive = false)
                    return
                }
            }
        }
    }

    /** Inside a `CONNECT`: plain HTTP (a WebSocket) is answered; TLS is recorded and closed. */
    private fun tunnel(input: BufferedInputStream, output: OutputStream) {
        input.mark(1)
        val first = input.read()
        if (first < 0) return
        if (first == TLS_HANDSHAKE) {
            record(Received(TLS_LINE, emptyMap(), tunnelled = true))
            return
        }
        input.reset()
        while (true) {
            val head = readHead(input) ?: return
            record(Received(head.line, head.headers, tunnelled = true))
            if (!answer(head, URI("http://tunnel" + head.line.split(' ').getOrElse(1) { "/" }), input, output)) return
        }
    }

    /** Answers one request; false when the connection is done. */
    private fun answer(head: Head, uri: URI, input: InputStream, output: OutputStream): Boolean {
        head.headers["content-length"]?.toLongOrNull()?.let { readExactly(input, it.toInt()) }
        if (head.headers["upgrade"].equals("websocket", ignoreCase = true)) {
            echo(head, input, output)
            return false
        }
        when (uri.rawPath) {
            "/private" -> if (head.headers["authorization"] == null) {
                val realm = uri.rawQuery?.substringAfter("realm=", "")?.substringBefore('&')?.takeIf { it.isNotEmpty() } ?: PAGE_REALM
                respond(
                    output, "401 Unauthorized", "text/html; charset=utf-8", CHALLENGE_PAGE.toByteArray(),
                    extra = "WWW-Authenticate: Basic realm=\"$realm\"\r\n",
                )
            } else {
                respond(output, "200 OK", "text/html; charset=utf-8", PAGE.toByteArray())
            }
            "/redirect" -> {
                val port = uri.rawQuery?.substringAfter("port=", "")?.substringBefore('&')?.takeIf { it.isNotEmpty() }
                val location = if (port == null) "/login" else "http://${uri.host}:$port/login"
                respond(output, "302 Found", "text/plain", ByteArray(0), extra = "Location: $location\r\n")
            }
            "/login" -> respond(output, "200 OK", "text/html; charset=utf-8", page(LOGIN_TITLE).toByteArray())
            "/api" -> respond(output, "200 OK", "text/plain", API_BODY.toByteArray(), extra = "Access-Control-Allow-Origin: *\r\n")
            "/app" -> respond(output, "200 OK", "text/html; charset=utf-8", APP_PAGE.toByteArray())
            else -> respond(output, "200 OK", "text/html; charset=utf-8", PAGE.toByteArray())
        }
        return true
    }

    private fun respond(
        output: OutputStream,
        status: String,
        type: String,
        body: ByteArray,
        extra: String = "",
        keepAlive: Boolean = true,
    ) {
        val head = "HTTP/1.1 $status\r\nContent-Type: $type\r\nContent-Length: ${body.size}\r\nCache-Control: no-store\r\n" +
            extra + "Connection: ${if (keepAlive) "keep-alive" else "close"}\r\n\r\n"
        output.write(head.toByteArray())
        output.write(body)
        output.flush()
    }

    /** A WebSocket that sends back every text or binary message (RFC 6455, unfragmented frames). */
    private fun echo(head: Head, input: InputStream, output: OutputStream) {
        val key = head.headers["sec-websocket-key"].orEmpty()
        val accept = Base64.getEncoder().encodeToString(
            MessageDigest.getInstance("SHA-1").digest((key + WEBSOCKET_GUID).toByteArray()),
        )
        output.write(
            ("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
                "Sec-WebSocket-Accept: $accept\r\n\r\n").toByteArray(),
        )
        output.flush()
        while (true) {
            val first = input.read()
            val second = input.read()
            if (first < 0 || second < 0) return
            var length = (second and 0x7f).toLong()
            if (length == 126L) length = readNumber(input, 2)
            if (length == 127L) length = readNumber(input, 8)
            val mask = if (second and 0x80 != 0) readExactly(input, 4) else null
            val payload = readExactly(input, length.toInt())
            mask?.let { m -> for (i in payload.indices) payload[i] = (payload[i].toInt() xor m[i % 4].toInt()).toByte() }
            when (val opcode = first and 0x0f) {
                OPCODE_CLOSE -> {
                    frame(output, OPCODE_CLOSE, ByteArray(0))
                    return
                }
                OPCODE_PING -> frame(output, OPCODE_PONG, payload)
                OPCODE_TEXT, OPCODE_BINARY -> frame(output, opcode, payload)
            }
        }
    }

    private fun readNumber(input: InputStream, bytes: Int): Long =
        readExactly(input, bytes).fold(0L) { n, b -> (n shl 8) or (b.toLong() and 0xff) }

    /** [count] bytes, or an error at the end of the stream. */
    private fun readExactly(input: InputStream, count: Int): ByteArray =
        ByteArray(count).also { DataInputStream(input).readFully(it) }

    private fun frame(output: OutputStream, opcode: Int, payload: ByteArray) {
        output.write(0x80 or opcode)
        when {
            payload.size < 126 -> output.write(payload.size)
            else -> {
                output.write(126)
                output.write(payload.size shr 8)
                output.write(payload.size and 0xff)
            }
        }
        output.write(payload)
        output.flush()
    }

    private class Head(val line: String, val headers: Map<String, String>)

    /** The request line and headers, up to the blank line; null at the end of the stream. */
    private fun readHead(input: InputStream): Head? {
        val bytes = ByteArrayOutputStream()
        var matched = 0
        while (matched < 4) {
            val b = input.read()
            if (b < 0) return null
            bytes.write(b)
            check(bytes.size() <= MAX_HEAD) { "request head over $MAX_HEAD bytes" }
            matched = if (b == END_OF_HEAD[matched].code) matched + 1 else if (b == '\r'.code) 1 else 0
        }
        val lines = String(bytes.toByteArray(), Charsets.ISO_8859_1).split("\r\n").filter { it.isNotEmpty() }
        val headers = lines.drop(1).associate { it.substringBefore(':').trim().lowercase() to it.substringAfter(':').trim() }
        return Head(lines.first(), headers)
    }

    companion object {
        /** The longest any wait of these tests takes before it gives up: a safety net, never a pause. */
        const val WAIT_MS = 20_000L

        /** What the proxy records for a TLS handshake inside a `CONNECT`. */
        const val TLS_LINE = "TLS handshake"

        /** What `/api` answers. */
        const val API_BODY = "api-ok"

        /** The realm of `/private`'s `401` when its query names none. */
        const val PAGE_REALM = "a page"

        /** A `Proxy-Authorization` or `Authorization` header's value for Basic credentials. */
        fun basic(user: String, password: String): String =
            "Basic " + Base64.getEncoder().encodeToString("$user:$password".toByteArray())

        private val random = SecureRandom()

        /** Eight random bytes in hexadecimal: no character Basic or a quoted realm would need to escape. */
        private fun randomText(): String = ByteArray(8).also { random.nextBytes(it) }.joinToString("") { "%02x".format(it) }

        /**
         * Every port a proxy of this process had: WebView keeps the credentials it learns per proxy for the
         * process's life, so a new proxy on an old one's port would meet them.
         */
        private val usedPorts = mutableSetOf<Int>()

        private fun freshServer(): ServerSocket {
            while (true) {
                val server = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
                if (synchronized(usedPorts) { usedPorts.add(server.localPort) }) return server
                server.close()
            }
        }

        private const val TAG = "LoopbackProxy"
        private const val MAX_HEAD = 16 * 1024
        private const val END_OF_HEAD = "\r\n\r\n"
        private const val TLS_HANDSHAKE = 0x16
        private const val WEBSOCKET_GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
        private const val OPCODE_TEXT = 0x1
        private const val OPCODE_BINARY = 0x2
        private const val OPCODE_CLOSE = 0x8
        private const val OPCODE_PING = 0x9
        private const val OPCODE_PONG = 0xA

        /**
         * The head every page here has: an empty icon, so that WebView asks for no `favicon.ico` after the page
         * loaded, a request no test could wait for that would reach the proxy at any time.
         */
        const val HEAD = """<meta charset="utf-8"><link rel="icon" href="data:,">"""

        /** The body of a `407` or a `401`. */
        private val CHALLENGE_PAGE = """
            <!doctype html><html><head>$HEAD<title>challenge</title></head><body>challenge</body></html>
        """.trimIndent()

        private val PAGE = page("proxied")

        /** The title of the page `/redirect` leads to. */
        const val LOGIN_TITLE = "login"

        /** A small page titled [title]. */
        fun page(title: String): String = "<!doctype html><html><head>$HEAD<title>$title</title></head><body>$title</body></html>"

        /** Reports through the probe's JavaScript interface what its fetch and its WebSocket got. */
        private val APP_PAGE = """
            <!doctype html><html><head>$HEAD<title>app</title></head><body><script>
            var api = new URLSearchParams(location.search).get('api');
            fetch('http://' + location.hostname + ':' + api + '/api')
              .then(function (r) { return r.text(); })
              .then(function (t) { probe.report('fetch:' + t); })
              .catch(function (e) { probe.report('fetch-error:' + e); });
            var ws = new WebSocket('ws://' + location.host + '/hmr');
            ws.onopen = function () { probe.report('ws:open'); ws.send('ping'); };
            ws.onmessage = function (e) { probe.report('ws:' + e.data); };
            ws.onerror = function () { probe.report('ws-error'); };
            ws.onclose = function (e) { probe.report('ws-close:' + e.code + ':' + e.reason); };
            </script></body></html>
        """.trimIndent()
    }
}
