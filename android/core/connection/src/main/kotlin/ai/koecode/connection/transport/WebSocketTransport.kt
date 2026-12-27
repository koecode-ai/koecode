// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.transport

import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.FrameChannel
import ai.koecode.connection.identity.ClientIdentity
import ai.koecode.connection.log
import ai.koecode.connection.monotonicMs
import ai.koecode.connection.tls.MutualTls
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.tls.Spki
import ai.koecode.connection.tls.TlsAttempt
import java.net.ConnectException
import java.net.NoRouteToHostException
import java.net.PortUnreachableException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import javax.net.ssl.SSLException
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.ClosedSendChannelException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.Call
import okhttp3.ConnectionSpec
import okhttp3.EventListener
import okhttp3.Handshake
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.TlsVersion
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString

/**
 * Opens mTLS WebSocket connections to hosts: OkHttp 5 with
 * our own `SSLSocketFactory` per attempt (a fresh `SSLContext`, so no TLS session resumption), the
 * client identity in the key manager, the server judged by [ServerTrustPolicy], no hostname check,
 * TLS 1.3 only.
 *
 * One transport serves every host: the attempts share OkHttp's threads, never TLS state.
 */
class WebSocketTransport(
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    private val config: TransportConfig = TransportConfig(),
    /** Monotonic milliseconds; the tests move it by hand to simulate the idle time. */
    private val clock: () -> Long = ::monotonicMs,
    /** Where the keep-alive checks run. */
    private val context: CoroutineContext = Dispatchers.Default,
) {
    init {
        require(config.pingIntervalMs in 1 until config.idleTimeoutMs)
        require(config.keepAliveCheckMs > 0)
    }

    private val base: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(config.connectTimeoutMs, TimeUnit.MILLISECONDS)
        .readTimeout(0, TimeUnit.MILLISECONDS)
        .writeTimeout(config.connectTimeoutMs, TimeUnit.MILLISECONDS)
        .retryOnConnectionFailure(false)
        .followRedirects(false)
        .followSslRedirects(false)
        .build()

    /**
     * Connects to [endpoint] as [identity] and suspends until the WebSocket is open. Throws a
     * [TransportException] saying why it could not: [TransportException.ServerRejected] when the
     * server is not the pinned one, [TransportException.Unreachable] when the host cannot be reached…
     *
     * With a [tunnel], the connection is one stream inside it to [Endpoint.port] of the engine, and
     * [endpoint]'s host only names it ([Endpoint.tailcat]): the TLS (the platform's, never Tailcat's),
     * the identity, the pin, the frame limit and the timeouts are the same as over TCP.
     */
    suspend fun connect(
        endpoint: Endpoint,
        identity: ClientIdentity,
        trust: ServerTrustPolicy,
        tunnel: TailcatTunnel? = null,
    ): WebSocketConnection {
        val attempt = MutualTls.newAttempt(identity, trust)
        val capture = HandshakeCapture()
        val lastReceived = AtomicLong(clock())
        val limit = InboundFrameLimit(config.maxFrameBytes) { lastReceived.set(clock()) }
        val builder = base.newBuilder()
        if (tunnel != null) builder.socketFactory(TailcatSocketFactory(tunnel, endpoint.port)).dns(TailcatDns)
        val client = builder
            // Keep the dispatcher, never share a connection across trust decisions.
            .connectionPool(okhttp3.ConnectionPool(0, 1, TimeUnit.SECONDS))
            .eventListener(capture)
            .sslSocketFactory(FrameLimitSslSocketFactory(attempt.context.socketFactory, limit, if (tunnel == null) capture else null), attempt.trustManager)
            .hostnameVerifier { _, _ -> attempt.trustManager.accepted }
            .connectionSpecs(listOf(TLS_1_3_ONLY))
            .build()
        val connection = WebSocketConnection(endpoint, attempt, capture, limit, lastReceived, config, clock, context, logger)
        logger.log("connect", "endpoint" to endpoint.logLabel, "trust" to trust.toString(), "tailcat" to (tunnel != null))
        val request = Request.Builder().url(endpoint.url).build()
        val socket = client.newWebSocket(request, connection.listener)
        connection.attach(socket)
        return withTimeoutOrNull(config.connectTimeoutMs) { connection.awaitOpen() }
            ?: run {
                connection.close()
                throw TransportException.Unreachable(SocketTimeoutException("WebSocket setup timed out"))
            }
    }

    /** Releases OkHttp's threads. Connections still open are cancelled. */
    fun shutdown() {
        base.dispatcher.cancelAll()
        base.dispatcher.executorService.shutdown()
        base.connectionPool.evictAll()
    }

    private companion object {
        /** Engines speak TLS 1.3 only, also while pairing by PIN. */
        val TLS_1_3_ONLY: ConnectionSpec = ConnectionSpec.Builder(ConnectionSpec.MODERN_TLS).tlsVersions(TlsVersion.TLS_1_3).build()
    }
}

/** Captures the handshake through `EventListener.secureConnectEnd`: OkHttp leaves `Response.handshake` null for WebSockets. */
internal class HandshakeCapture : EventListener() {
    @Volatile var endpoints: Pair<java.net.InetAddress, java.net.InetAddress>? = null
        private set

    fun connected(socket: java.net.Socket) {
        val remote = socket.inetAddress ?: return
        endpoints = socket.localAddress to remote
    }

    @Volatile var handshake: Handshake? = null
        private set

    override fun secureConnectEnd(call: Call, handshake: Handshake?) {
        this.handshake = handshake
    }
}

/**
 * One open mTLS WebSocket to a host: its frames as a [FrameChannel], its TLS facts, and how it
 * ended ([closeReason]).
 *
 * - While an engine ping is pending, each TLS read renews the deadline, even mid-message.
 * - A message larger than the limit ([TransportConfig.maxFrameBytes], or the one set by
 *   [setMaxFrameBytes]) closes the connection with [TransportClose.FrameTooLarge] as soon as its frame
 *   header arrives, before any of it is buffered ([FrameLimitInputStream]); so does a compressed one.
 * - Received frames wait in a small buffer; when it is full, OkHttp's reader waits for the session to
 *   take one, and TCP pushes back on the host instead of the phone's memory growing.
 */
class WebSocketConnection internal constructor(
    val endpoint: Endpoint,
    private val attempt: TlsAttempt,
    internal val capture: HandshakeCapture,
    private val limit: InboundFrameLimit,
    private val lastReceived: AtomicLong,
    private val config: TransportConfig,
    private val clock: () -> Long,
    context: CoroutineContext,
    private val logger: ConnectionLogger,
) : FrameChannel {
    private val scope = CoroutineScope(SupervisorJob() + context)
    private val frames = Channel<ByteArray>(FRAME_BUFFER)
    private val opened = CompletableDeferred<Unit>()
    private val finished = AtomicBoolean(false)
    @Volatile private var socket: WebSocket? = null

    private val closed = CompletableDeferred<TransportClose>()

    /** How the connection ended; completes once, when it does. */
    val closeReason: Deferred<TransportClose> get() = closed

    /** The TLS handshake; set once the connection is open. */
    lateinit var tls: TlsInfo
        private set

    override fun setMaxFrameBytes(bytes: Int) {
        limit.bytes = bytes
    }

    override val incoming: Flow<ByteArray> = frames.receiveAsFlow()

    override suspend fun send(frame: ByteArray) {
        val ws = socket
        if (ws == null || finished.get() || !ws.send(frame.toByteString())) throw TransportException.NotConnected()
    }

    /** Closes the connection cleanly (WebSocket close 1000). */
    override fun close() {
        socket?.close(1000, null)
        finish(TransportClose.ByClient, cancelSocket = false)
        // Nobody reads any more: what was buffered is dropped (the next session resyncs it), and OkHttp's
        // reader thread, if it waits in [inbound] for room, is let go (a closed channel keeps a waiting
        // sender until its frame is taken). Also after another end, whose [finish] kept the buffer for the
        // session to read.
        while (frames.tryReceive().isSuccess) Unit
    }

    internal fun attach(webSocket: WebSocket) {
        socket = webSocket
    }

    internal suspend fun awaitOpen(): WebSocketConnection {
        try {
            opened.await()
        } catch (e: Throwable) {
            socket?.cancel()
            scope.cancel()
            throw e
        }
        return this
    }

    internal val listener = object : WebSocketListener() {
        override fun onOpen(webSocket: WebSocket, response: Response) {
            val handshake = response.handshake ?: capture.handshake
            tls = TlsInfo(
                tlsVersion = handshake?.tlsVersion?.javaName ?: "unknown",
                cipherSuite = handshake?.cipherSuite?.javaName ?: "unknown",
                serverCertificate = attempt.trustManager.capturedCertificate,
                clientCertificateSent = attempt.keyManager.clientCertificateRequests > 0,
            )
            logger.log(
                "open",
                "endpoint" to endpoint.logLabel,
                "tls_version" to tls.tlsVersion,
                "cipher_suite" to tls.cipherSuite,
                "client_certificate_sent" to tls.clientCertificateSent,
            )
            opened.complete(Unit)
        }

        override fun onMessage(webSocket: WebSocket, bytes: ByteString) = inbound(bytes.toByteArray())

        override fun onMessage(webSocket: WebSocket, text: String) = inbound(text.encodeToByteArray())

        override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
            webSocket.close(1000, null)
            finish(TransportClose.ByServer(code, reason), cancelSocket = false)
        }

        override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
            finish(TransportClose.ByServer(code, reason), cancelSocket = false)
        }

        override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
            if (!opened.isCompleted) {
                val error = classify(t, response)
                logger.log("connect_failed", "endpoint" to endpoint.logLabel, "error" to error::class.simpleName)
                opened.completeExceptionally(error)
                scope.cancel()
                return
            }
            val tooLarge = generateSequence(t) { it.cause }.filterIsInstance<FrameTooLargeException>().firstOrNull()
            if (tooLarge != null) {
                logger.log("frame_too_large", "endpoint" to endpoint.logLabel, "bytes" to tooLarge.bytes, "limit" to tooLarge.limit)
                finish(TransportClose.FrameTooLarge(tooLarge.bytes, tooLarge.limit), cancelSocket = true)
                return
            }
            finish(TransportClose.Failure(t), cancelSocket = true)
        }
    }

    /** Runs on OkHttp's reader thread, which waits here while the buffer is full. */
    private fun inbound(frame: ByteArray) {
        try {
            runBlocking { frames.send(frame) }
        } catch (_: ClosedSendChannelException) {
            // The connection finished meanwhile.
        }
    }

    // OkHttp's pingInterval would disconnect during a download with the pong queued behind it.
    // Android's System.nanoTime excludes deep sleep, so suspension spends none of the budget.
    internal fun startKeepAlive(ping: suspend () -> Deferred<*>) {
        scope.launch {
            val timeout = config.idleTimeoutMs - config.pingIntervalMs
            while (isActive) {
                delay(config.pingIntervalMs)
                val reply = try {
                    ping()
                } catch (e: CallException.Disconnected) {
                    finish(TransportClose.Failure(e), cancelSocket = true)
                    return@launch
                }
                var since = clock()
                while (!reply.isCompleted) {
                    val now = clock()
                    val idle = now - lastReceived.get()
                    val remaining = timeout - minOf(now - since, idle)
                    if (remaining <= 0) {
                        logger.log("keepalive_dead", "endpoint" to endpoint.logLabel, "idle_ms" to idle)
                        finish(TransportClose.KeepAliveTimeout(idle), cancelSocket = true)
                        return@launch
                    }
                    val wait = minOf(config.keepAliveCheckMs, remaining)
                    withTimeoutOrNull(wait) { reply.join() }
                    // A frozen process also held up the reader. Give it time to catch up on thaw.
                    val woke = clock()
                    if (woke - now - wait >= (timeout + 1) / 2) since = woke
                }
            }
        }
    }

    private fun finish(reason: TransportClose, cancelSocket: Boolean) {
        if (!finished.compareAndSet(false, true)) return
        if (cancelSocket) socket?.cancel()
        if (!opened.isCompleted) opened.completeExceptionally(TransportException.NotConnected())
        logger.log("closed", "endpoint" to endpoint.logLabel, "reason" to reason::class.simpleName)
        frames.close()
        closed.complete(reason)
        scope.cancel()
    }

    private fun classify(t: Throwable, response: Response?): TransportException {
        if (attempt.trustManager.rejectedServer) {
            return TransportException.ServerRejected(attempt.trustManager.capturedCertificate?.let { Spki.sha256(it) }, t)
        }
        if (response != null && response.code != 101) return TransportException.UpgradeRefused(response.code)
        // OkHttp tries every address of the host (localhost is ::1 and 127.0.0.1) and reports the last
        // failure, with the earlier ones suppressed: a TLS failure on any route says more than a refusal.
        val all = generateSequence(t) { it.cause }.flatMap { sequenceOf(it) + it.suppressed.asSequence() }.toList()
        return when {
            all.any { it is SSLException } -> TransportException.HandshakeFailed(t)
            all.any {
                it is UnknownHostException || it is ConnectException || it is NoRouteToHostException ||
                    it is PortUnreachableException || it is SocketTimeoutException
            } -> TransportException.Unreachable(t)
            else -> TransportException.Failed(t)
        }
    }

    private companion object {
        /** Frames received and not yet taken by the session: at most this many messages of the limit's size. */
        const val FRAME_BUFFER = 8
    }
}
