// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.transport

import io.tailcat.ConnectionPath
import io.tailcat.TailcatClient
import io.tailcat.TailcatClosedException
import io.tailcat.TailcatConnection
import io.tailcat.TailcatTimeoutException
import io.tailcat.stack.TailcatTransportException
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.ConnectException
import java.net.InetAddress
import java.net.Socket
import java.net.SocketAddress
import java.net.SocketException
import java.net.SocketTimeoutException
import javax.net.SocketFactory

/**
 * The remote route to one engine: a Tailcat tunnel ([TailcatClient]) that opens TCP streams to the
 * engine's port. An interface so the tests can put a plain TCP socket (or nothing) behind it.
 */
interface TailcatTunnel {
    /** Opens a stream to [port] of the engine, waiting at most [timeoutMs]. Throws [IOException]. */
    fun openStream(port: Int, timeoutMs: Long): TunnelStream
}

/** One TCP stream inside a [TailcatTunnel]. */
interface TunnelStream {
    /** Reads up to [length] bytes, -1 at the end, [SocketTimeoutException] after [timeoutMs] (0: no limit). */
    fun read(buffer: ByteArray, offset: Int, length: Int, timeoutMs: Long): Int

    /** Writes every byte. */
    fun write(buffer: ByteArray, offset: Int, length: Int)

    /** No more bytes from us. */
    fun shutdownOutput()

    /** Drops the stream at once. */
    fun abort()
}

/**
 * A started tunnel as the app keeps it: besides its streams, what its lifecycle asks of it. An
 * interface so the lifecycle tests can count these calls on a fake.
 */
interface TailcatTunnelClient : TailcatTunnel {
    /** The device's network changed: the tunnel looks for its path again. */
    fun notifyNetworkChanged()

    /** The app came back to the foreground: the tunnel checks its path now. */
    fun wake()

    /** Stops the tunnel: its relay connection, timers and streams. */
    fun close()

    /** How the tunnel reaches the engine now; null when it cannot tell (closed, not started). */
    val path: TunnelPath? get() = null
}

/**
 * The tunnel's client is closed: no stream opens through it ever again. Its owner forgets it, so the next dial
 * starts the tunnel again instead of reusing one that can never carry anything.
 */
class TunnelClosedException(cause: Throwable? = null) : ConnectException("Tailcat: the tunnel is closed") {
    init {
        if (cause != null) initCause(cause)
    }
}

/** How a tunnel reaches its engine: straight to it, or through a relay because the networks allow no other way. */
enum class TunnelPath { Direct, Relay }

/** A [TailcatTunnel] over a real Tailcat client. */
class TailcatClientTunnel(val client: TailcatClient) : TailcatTunnelClient {
    override fun notifyNetworkChanged() = client.notifyNetworkChanged()

    override fun wake() = client.wake()

    override fun close() = client.close()

    override val path: TunnelPath?
        get() = when (runCatching { client.path }.getOrNull()) {
            is ConnectionPath.Direct -> TunnelPath.Direct
            ConnectionPath.Relay -> TunnelPath.Relay
            null -> null
        }

    override fun openStream(port: Int, timeoutMs: Long): TunnelStream {
        val connection = try {
            client.dialTCP(port, timeoutMs)
        } catch (e: Exception) {
            throw streamFailure(e, port)
        }
        return ConnectionStream(connection)
    }

    override fun toString(): String = "TailcatClientTunnel(path=$path)"

    private class ConnectionStream(private val connection: TailcatConnection) : TunnelStream {
        override fun read(buffer: ByteArray, offset: Int, length: Int, timeoutMs: Long): Int = try {
            connection.read(buffer, offset, length, timeoutMs)
        } catch (e: TailcatTimeoutException) {
            throw SocketTimeoutException("Read timed out").apply { initCause(e) }
        } catch (e: IOException) {
            throw e
        } catch (e: Exception) {
            throw IOException("Tailcat: ${e::class.simpleName}", e)
        }

        override fun write(buffer: ByteArray, offset: Int, length: Int) = try {
            // Returns once the engine acknowledged the bytes.
            connection.write(buffer, offset, length)
        } catch (e: IOException) {
            throw e
        } catch (e: Exception) {
            throw IOException("Tailcat: ${e::class.simpleName}", e)
        }

        override fun shutdownOutput() {
            runCatching { connection.shutdownOutput() }
        }

        override fun abort() {
            runCatching { connection.abort() }
        }
    }
}

/**
 * Why a stream to [port] did not open, as the socket layer says it. A closed client says so with
 * [TunnelClosedException]: the client's own [TailcatClosedException], or its stack's
 * [TailcatTransportException.Reason.CLOSED] (a client's stack closes only with the client).
 */
internal fun streamFailure(e: Exception, port: Int): IOException = when {
    e is TailcatClosedException -> TunnelClosedException(e)
    e is TailcatTransportException && e.reason == TailcatTransportException.Reason.CLOSED -> TunnelClosedException(e)
    e is TailcatTimeoutException -> SocketTimeoutException("Tailcat: no stream to port $port").apply { initCause(e) }
    e is IOException -> e
    // A rejected peer, a stack failure: the engine is out of reach this way.
    else -> ConnectException("Tailcat: ${e::class.simpleName}").apply { initCause(e) }
}

/**
 * A [Socket] whose bytes travel as one TCP stream inside a [TailcatTunnel], to [port] of the engine.
 * OkHttp takes it from [TailcatSocketFactory] as its raw socket and layers our own TLS on it
 * (`SSLSocketFactory.createSocket(socket, host, port, autoClose)`), so TLS 1.3, mTLS, the SPKI pin,
 * the frame limit and the WebSocket are the same as on TCP. The address OkHttp passes to [connect]
 * is ignored: the tunnel only reaches its engine.
 */
internal class TailcatSocket(private val tunnel: TailcatTunnel, private val port: Int) : Socket() {
    @Volatile private var stream: TunnelStream? = null
    @Volatile private var closed = false
    @Volatile private var readTimeoutMs = 0
    @Volatile private var outputShut = false

    override fun connect(endpoint: SocketAddress?) = connect(endpoint, 0)

    override fun connect(endpoint: SocketAddress?, timeout: Int) {
        if (closed) throw SocketException("Socket is closed")
        val opened = tunnel.openStream(port, if (timeout > 0) timeout.toLong() else DEFAULT_CONNECT_TIMEOUT_MS)
        if (closed) {
            opened.abort()
            throw SocketException("Socket is closed")
        }
        stream = opened
    }

    private fun stream(): TunnelStream = stream ?: throw SocketException("Socket is not connected")

    private val input = object : InputStream() {
        override fun read(): Int {
            val one = ByteArray(1)
            return if (read(one, 0, 1) < 0) -1 else one[0].toInt() and 0xff
        }

        override fun read(b: ByteArray, off: Int, len: Int): Int {
            if (len == 0) return 0
            if (closed) throw SocketException("Socket closed")
            return try {
                stream().read(b, off, len, readTimeoutMs.toLong())
            } catch (e: IOException) {
                if (closed) throw SocketException("Socket closed")
                throw e
            }
        }
    }

    private val output = object : OutputStream() {
        override fun write(b: Int) = write(byteArrayOf(b.toByte()), 0, 1)

        override fun write(b: ByteArray, off: Int, len: Int) {
            if (len == 0) return
            if (closed) throw SocketException("Socket closed")
            try {
                stream().write(b, off, len)
            } catch (e: IOException) {
                if (closed) throw SocketException("Socket closed")
                throw e
            }
        }
    }

    override fun getInputStream(): InputStream = input
    override fun getOutputStream(): OutputStream = output
    override fun isConnected(): Boolean = stream != null
    override fun isBound(): Boolean = stream != null
    override fun isClosed(): Boolean = closed
    override fun isInputShutdown(): Boolean = closed
    override fun isOutputShutdown(): Boolean = closed || outputShut

    override fun close() {
        if (closed) return
        closed = true
        stream?.abort()
    }

    override fun shutdownOutput() {
        outputShut = true
        stream().shutdownOutput()
    }

    override fun shutdownInput() = Unit

    override fun setSoTimeout(timeout: Int) {
        readTimeoutMs = timeout
    }

    override fun getSoTimeout(): Int = readTimeoutMs

    // There is no OS socket under it: the options are accepted and ignored.
    override fun setTcpNoDelay(on: Boolean) = Unit
    override fun getTcpNoDelay(): Boolean = true
    override fun setKeepAlive(on: Boolean) = Unit
    override fun getKeepAlive(): Boolean = false
    override fun setSoLinger(on: Boolean, linger: Int) = Unit
    override fun getSoLinger(): Int = -1
    override fun setReceiveBufferSize(size: Int) = Unit
    override fun getReceiveBufferSize(): Int = BUFFER_SIZE
    override fun setSendBufferSize(size: Int) = Unit
    override fun getSendBufferSize(): Int = BUFFER_SIZE
    override fun getInetAddress(): InetAddress = TailcatDns.ADDRESS
    override fun getPort(): Int = port
    override fun getLocalPort(): Int = -1

    // Never the tunnel's address: it is a secret.
    override fun toString(): String = "TailcatSocket[port=$port]"

    private companion object {
        const val DEFAULT_CONNECT_TIMEOUT_MS = 30_000L
        const val BUFFER_SIZE = 65_536
    }
}

/** Makes [TailcatSocket]s on one tunnel: every connection to the engine reuses it. */
internal class TailcatSocketFactory(private val tunnel: TailcatTunnel, private val port: Int) : SocketFactory() {
    override fun createSocket(): Socket = TailcatSocket(tunnel, port)
    override fun createSocket(host: String?, port: Int): Socket = createSocket().apply { connect(null) }
    override fun createSocket(host: String?, port: Int, localHost: InetAddress?, localPort: Int): Socket = createSocket(host, port)
    override fun createSocket(host: InetAddress?, port: Int): Socket = createSocket(null as String?, port)
    override fun createSocket(address: InetAddress?, port: Int, localAddress: InetAddress?, localPort: Int): Socket =
        createSocket(null as String?, port)
}

/** OkHttp's DNS for [Endpoint.TAILCAT_HOST]: a placeholder address, never dialled (the socket is the tunnel's). */
internal object TailcatDns : okhttp3.Dns {
    val ADDRESS: InetAddress = InetAddress.getByAddress(Endpoint.TAILCAT_HOST, byteArrayOf(127, 0, 0, 1))

    override fun lookup(hostname: String): List<InetAddress> = listOf(ADDRESS)
}
