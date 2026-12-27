// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.control

import java.net.InetSocketAddress
import java.net.Socket
import java.net.SocketTimeoutException

/**
 * The fake engine's control port (testing/fake-engine `ControlServer`): plain HTTP on a
 * socket, because the app's network security config (rightly) forbids cleartext through HttpURLConnection,
 * and the tests run in the app's process or next to it.
 */
object HostControl {
    /**
     * Sends [method] [path] (with [body], JSON, if any) to [host]:[port] and returns the answer's body, failing
     * unless it is a 200. It waits [CONNECT_TIMEOUT_MS] for the connection and [timeoutMs] for the answer: on an
     * idle machine both take milliseconds, and the margin is for a loaded one (an emulator reaches the hosts
     * through qemu); a broken connection still fails, saying how long it waited.
     */
    fun request(host: String, port: Int, method: String, path: String, body: ByteArray? = null, timeoutMs: Int = ANSWER_TIMEOUT_MS): String {
        Socket().use { socket ->
            try {
                socket.connect(InetSocketAddress(host, port), CONNECT_TIMEOUT_MS)
            } catch (e: SocketTimeoutException) {
                throw SocketTimeoutException("$method $path: no connection to $host:$port in $CONNECT_TIMEOUT_MS ms").apply { initCause(e) }
            }
            socket.soTimeout = timeoutMs
            val content = if (body == null) "" else "Content-Type: application/json\r\nContent-Length: ${body.size}\r\n"
            val head = "$method $path HTTP/1.1\r\nHost: $host\r\n${content}Connection: close\r\n\r\n"
            socket.getOutputStream().apply {
                write(head.toByteArray())
                if (body != null) write(body)
                flush()
            }
            val response = try {
                socket.getInputStream().readBytes().decodeToString()
            } catch (e: SocketTimeoutException) {
                throw SocketTimeoutException("$method $path on $host:$port: no answer in $timeoutMs ms").apply { initCause(e) }
            }
            val status = response.substringBefore("\r\n")
            val text = response.substringAfter("\r\n\r\n")
            check(status.split(' ').getOrNull(1) == "200") { "$method $path on $host:$port: $status $text" }
            return text
        }
    }

    /** How long [request] waits for the connection to a control port. */
    const val CONNECT_TIMEOUT_MS = 20_000

    /** How long [request] waits for the answer, unless its caller says otherwise. */
    const val ANSWER_TIMEOUT_MS = 20_000
}

/**
 * Polls [condition] every [intervalMs] until it holds, failing after [timeoutMs] with «Timed out waiting
 * for [what]». For what the app does off the UI (connections, notifications), which the UI's own waits do
 * not see.
 */
fun pollUntil(what: String, timeoutMs: Long, intervalMs: Long, condition: () -> Boolean) {
    val until = System.currentTimeMillis() + timeoutMs
    while (!condition()) {
        check(System.currentTimeMillis() < until) { "Timed out waiting for $what" }
        Thread.sleep(intervalMs)
    }
}
