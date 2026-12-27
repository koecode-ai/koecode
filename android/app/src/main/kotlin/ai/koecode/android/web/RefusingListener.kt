// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import android.webkit.WebResourceResponse
import java.io.ByteArrayInputStream
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import kotlin.concurrent.thread

/**
 * A listener on this device's `127.0.0.1` that refuses everything: it resets each connection as soon as it is
 * accepted, without reading a byte. WebView's proxy override points loopback at it while no preview proxy is in
 * force ([PreviewProxies]), so a page that WebView keeps alive meanwhile (a WebSocket that reconnects, a service
 * worker) never reaches the device's own loopback, where another app could listen. Its port is held, so no other
 * app can take it.
 */
internal class RefusingListener private constructor(private val server: ServerSocket) : AutoCloseable {
    val host: String = HOST
    val port: Int = server.localPort

    /** Connections refused so far. */
    @Volatile var refused = 0
        private set

    private val acceptThread = thread(name = "preview-refusal", isDaemon = true) { refuseAll() }

    private fun refuseAll() {
        while (!server.isClosed) {
            val socket = runCatching { server.accept() }.getOrNull() ?: break
            runCatching {
                // A reset, not an orderly close: nothing of the request is read and nothing is answered.
                socket.setSoLinger(true, 0)
                socket.close()
            }
            refused++
        }
    }

    override fun close() {
        // A pending accept can keep the port bound beyond ServerSocket.close().
        server.close()
        acceptThread.join()
    }

    companion object {
        const val HOST = "127.0.0.1"

        fun start(): RefusingListener {
            val server = ServerSocket()
            server.bind(InetSocketAddress(InetAddress.getByName(HOST), 0), BACKLOG)
            return RefusingListener(server)
        }

        private const val BACKLOG = 16
    }
}

/** The answer WebView's clients give a loopback request while no proxy is in force. */
internal object PreviewRefusal {
    /** An empty `403`, never the device's loopback. */
    fun response() = WebResourceResponse("text/plain", "utf-8", 403, "Forbidden", emptyMap(), ByteArrayInputStream(ByteArray(0)))
}
