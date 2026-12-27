// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.tunnel.LoopbackProxy
import java.io.ByteArrayOutputStream
import java.io.Closeable
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.SocketTimeoutException
import java.net.URI
import java.security.SecureRandom
import java.util.Base64
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.concurrent.thread
import kotlin.test.fail
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * The daemon's development server for the tunnel's tests (`internal/testutil/devserver`): a page on [pagePort]
 * whose script reaches an API on [apiPort] and a WebSocket echo on the page's port, both answering only a
 * loopback `Host`. It ends when this closes its stdin.
 */
internal class DevServer private constructor(private val process: Process, val pagePort: Int, val apiPort: Int) : Closeable {
    override fun close() {
        runCatching { process.outputStream.close() }
        RealEngine.stop(process)
    }

    companion object {
        /** Starts [binary] listening on [bind] only, its errors to [log]. */
        fun start(binary: File, bind: String, log: File): DevServer {
            val process = ProcessBuilder(binary.path, "-bind", bind).redirectError(log).start()
            // Its first line: {"page_port":P,"api_port":Q}.
            val line = process.inputStream.bufferedReader().readLine()
            if (line == null) {
                RealEngine.stop(process)
                fail("the development server printed no ports; log ${log.path}")
            }
            val ports = Json.parseToJsonElement(line).jsonObject
            return DevServer(process, ports["page_port"]!!.jsonPrimitive.int, ports["api_port"]!!.jsonPrimitive.int)
        }
    }
}

/** An HTTP answer: its status, its headers (names in lower case) and its body. */
internal class HttpAnswer(val status: Int, val headers: Map<String, String>, val body: String) {
    fun header(name: String): String? = headers[name.lowercase()]

    override fun toString(): String = "HttpAnswer($status, $headers, ${body.take(200)})"

    companion object {
        fun parse(head: String, body: ByteArray = ByteArray(0)): HttpAnswer {
            val lines = head.trimEnd().split("\r\n")
            val status = lines.first().split(' ').getOrNull(1)?.toIntOrNull() ?: fail("not an HTTP answer: $head")
            val headers = lines.drop(1).associate { it.substringBefore(':').trim().lowercase() to it.substringAfter(':').trim() }
            return HttpAnswer(status, headers, String(body, Charsets.UTF_8))
        }
    }
}

/**
 * Plays the web view against the preview's [proxy] as Chromium does: requests in absolute form with the proxy's
 * Basic credentials, and a `CONNECT` for each WebSocket. It speaks raw HTTP/1.1, so a test sees exactly what
 * passed.
 */
internal class ProxyClient(private val proxy: LoopbackProxy) {
    private val authorization = "Proxy-Authorization: Basic " + Base64.getEncoder()
        .encodeToString("${proxy.credentials.username}:${proxy.credentials.password}".toByteArray(Charsets.UTF_8))

    private fun socket(): Socket = Socket(proxy.host, proxy.port).apply { soTimeout = READ_TIMEOUT_MS }

    /** `GET [url]` in absolute form, with [headers] and `Connection: close`: the whole answer. */
    fun get(url: String, headers: Map<String, String> = emptyMap()): HttpAnswer = socket().use { socket ->
        val uri = URI(url)
        val extra = headers.entries.joinToString("") { (name, value) -> "$name: $value\r\n" }
        socket.send("GET $url HTTP/1.1\r\nHost: ${uri.host}:${uri.port}\r\n$authorization\r\n${extra}Connection: close\r\n\r\n")
        val head = socket.getInputStream().readHead()
        HttpAnswer.parse(head, socket.getInputStream().readBytes())
    }

    /**
     * `CONNECT [authority]`: the socket after the proxy's `200`, or the status it answered instead (its socket
     * closed).
     */
    fun connect(authority: String): Connected {
        val socket = socket()
        try {
            socket.send("CONNECT $authority HTTP/1.1\r\nHost: $authority\r\n$authorization\r\n\r\n")
            val answer = HttpAnswer.parse(socket.getInputStream().readHead())
            if (answer.status != 200) socket.close()
            return Connected(answer.status, socket)
        } catch (e: IOException) {
            socket.close()
            throw e
        }
    }

    class Connected(val status: Int, val socket: Socket)
}

/** One request on a tunnel socket ([ProxyClient.connect]), kept alive: its answer, read by its `Content-Length`. */
internal fun Socket.getKeptAlive(path: String, authority: String): HttpAnswer {
    send("GET $path HTTP/1.1\r\nHost: $authority\r\n\r\n")
    val input = getInputStream()
    val head = input.readHead()
    val length = HttpAnswer.parse(head).header("content-length")?.toInt() ?: fail("no Content-Length: $head")
    return HttpAnswer.parse(head, input.readExactly(length))
}

/**
 * The WebSocket handshake to `/echo` on a tunnel socket, as the page's script does it from [origin], then one
 * text message: what comes back.
 */
internal fun Socket.webSocketEcho(authority: String, origin: String, message: String): String {
    val random = SecureRandom()
    val key = Base64.getEncoder().encodeToString(ByteArray(16).also(random::nextBytes))
    send(
        "GET /echo HTTP/1.1\r\nHost: $authority\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
            "Sec-WebSocket-Key: $key\r\nSec-WebSocket-Version: 13\r\nOrigin: $origin\r\n\r\n",
    )
    val input = getInputStream()
    val answer = HttpAnswer.parse(input.readHead())
    if (answer.status != 101) fail("the WebSocket was not accepted: $answer")
    // One masked text frame, as a client sends it.
    val payload = message.toByteArray(Charsets.UTF_8)
    require(payload.size < 126)
    val mask = ByteArray(4).also(random::nextBytes)
    val frame = byteArrayOf(0x81.toByte(), (0x80 or payload.size).toByte()) + mask +
        ByteArray(payload.size) { (payload[it].toInt() xor mask[it % 4].toInt()).toByte() }
    getOutputStream().apply {
        write(frame)
        flush()
    }
    // The server's frame, unmasked.
    val first = input.readExactly(2)
    if (first[0] != 0x81.toByte()) fail("not a text frame: ${first[0]}")
    val length = first[1].toInt() and 0x7f
    if (length >= 126) fail("an echo larger than sent")
    return String(input.readExactly(length), Charsets.UTF_8)
}

/** Whether the other side closes this socket within [timeoutMs] (an end or a reset; not data). */
internal fun Socket.closedByPeerWithin(timeoutMs: Int): Boolean {
    soTimeout = timeoutMs
    return try {
        getInputStream().read() < 0
    } catch (_: SocketTimeoutException) {
        false
    } catch (_: IOException) {
        true
    }
}

internal fun Socket.send(text: String) {
    getOutputStream().apply {
        write(text.toByteArray(Charsets.ISO_8859_1))
        flush()
    }
}

/** A head up to its empty line, read a byte at a time so that nothing after it is taken. */
internal fun InputStream.readHead(): String {
    val head = ByteArrayOutputStream()
    while (true) {
        val b = read()
        if (b < 0) throw IOException("Closed before the end of the head: ${head.toString(Charsets.ISO_8859_1)}")
        head.write(b)
        val bytes = head.size()
        if (bytes >= 4 && head.toByteArray().let { String(it, bytes - 4, 4, Charsets.ISO_8859_1) } == "\r\n\r\n") {
            return head.toString(Charsets.ISO_8859_1)
        }
        if (bytes > 16 * 1024) throw IOException("A head too large")
    }
}

internal fun InputStream.readExactly(count: Int): ByteArray {
    val bytes = ByteArray(count)
    var filled = 0
    while (filled < count) {
        val n = read(bytes, filled, count - filled)
        if (n < 0) throw IOException("Closed after $filled of $count bytes")
        filled += n
    }
    return bytes
}

/**
 * A second address of the engine that a test can take away: it listens on [address]:[port] and pipes each
 * connection to the engine at 127.0.0.1:[port]. A pairing link that names [address] makes the device reach the
 * engine through here, so cutting it moves the device's connection to another route while the engine stays up.
 */
internal class HostForwarder(private val address: InetAddress, private val port: Int) : Closeable {
    private var server: ServerSocket? = null

    /** The connections piped now, oldest first. */
    val connections = CopyOnWriteArrayList<Piped>()

    /** Listens (again). */
    fun listen() {
        val socket = ServerSocket()
        socket.reuseAddress = true
        socket.bind(InetSocketAddress(address, port))
        server = socket
        thread(isDaemon = true, name = "host-forwarder") {
            while (true) {
                val client = try {
                    socket.accept()
                } catch (_: IOException) {
                    return@thread
                }
                val engine = try {
                    Socket(InetAddress.getByAddress(byteArrayOf(127, 0, 0, 1)), port)
                } catch (_: IOException) {
                    client.close()
                    continue
                }
                val piped = Piped(client, engine)
                connections += piped
                piped.start()
            }
        }
    }

    /** No new connection reaches the engine this way; the open ones go on. */
    fun stopListening() {
        server?.close()
        server = null
    }

    override fun close() {
        stopListening()
        connections.forEach { it.close() }
    }

    inner class Piped(private val client: Socket, private val engine: Socket) : Closeable {
        fun start() {
            pump(client.getInputStream(), engine.getOutputStream())
            pump(engine.getInputStream(), client.getOutputStream())
        }

        private fun pump(from: InputStream, to: OutputStream) = thread(isDaemon = true, name = "host-forwarder-pump") {
            try {
                from.copyTo(to, 16 * 1024)
            } catch (_: IOException) {
                // Either side closed.
            } finally {
                close()
            }
        }

        override fun close() {
            connections -= this
            runCatching { client.close() }
            runCatching { engine.close() }
        }
    }
}

private const val READ_TIMEOUT_MS = 20_000
