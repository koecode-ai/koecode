// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.testing

import ai.koecode.connection.engine.SecretCipher
import ai.koecode.connection.transport.TailcatTunnelClient
import ai.koecode.connection.transport.TunnelClosedException
import ai.koecode.connection.transport.TunnelPath
import ai.koecode.connection.transport.TunnelStream
import io.tailcat.ClientConfiguration
import io.tailcat.NodePrivateKey
import io.tailcat.PresharedKey
import io.tailcat.TailcatAddress
import java.security.GeneralSecurityException
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** A valid Tailcat address of a made-up engine (`tc…`), different on every call. */
fun tailcatAddress(region: Int = 902): String {
    val key = NodePrivateKey.generate()
    return TailcatAddress(key.publicKey, key.discoPublicKey, PresharedKey.generate(), regionID = region).encode()
}

/** AES-256-GCM in software, as the Keystore cipher of the app does it; [lose] forgets the key. */
class SoftwareSecretCipher : SecretCipher {
    @Volatile private var key: SecretKey = newKey()
    var seals = 0
        private set

    override fun seal(plain: ByteArray): ByteArray {
        seals++
        val iv = ByteArray(IV_BYTES).also(SecureRandom()::nextBytes)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, key, GCMParameterSpec(128, iv)) }
        return iv + cipher.doFinal(plain)
    }

    override fun open(sealed: ByteArray): ByteArray {
        if (sealed.size < IV_BYTES + 16) throw GeneralSecurityException("Too short")
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            .apply { init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, sealed, 0, IV_BYTES)) }
        return cipher.doFinal(sealed, IV_BYTES, sealed.size - IV_BYTES)
    }

    /** The key is gone, as after a restore to another phone. */
    fun lose() {
        key = newKey()
    }

    private fun newKey(): SecretKey = KeyGenerator.getInstance("AES").apply { init(256) }.generateKey()

    private companion object {
        const val IV_BYTES = 12
    }
}

/**
 * Fake tunnels for `TailcatClients(start = …)`: [start] makes one whose streams open (to nothing behind them), and
 * the counters say what the lifecycle did with them (started, closed, told of a network change, woken). [endAll]
 * ends the open ones from within, as a client that closed on its own: their streams no longer open.
 */
class FakeTunnelClients {
    @Volatile var started = 0
        private set
    @Volatile var closed = 0
        private set
    @Volatile var networkChanges = 0
        private set
    @Volatile var wakes = 0
        private set

    /** The path every open tunnel reports. */
    @Volatile var path: TunnelPath? = null

    /** The tunnels started and not closed. */
    val open: Int get() = synchronized(this) { started - closed }

    private val clients = mutableListOf<Client>()

    val start: (TailcatAddress, ClientConfiguration) -> TailcatTunnelClient = { _, _ ->
        synchronized(this) {
            started++
            Client().also { clients += it }
        }
    }

    /** Every tunnel open now ends by itself, not closed by its owner. */
    fun endAll() = synchronized(this) { clients.forEach { it.ended = true } }

    private inner class Client : TailcatTunnelClient {
        private var isClosed = false
        var ended = false

        override fun openStream(port: Int, timeoutMs: Long): TunnelStream = synchronized(this@FakeTunnelClients) {
            if (isClosed || ended) throw TunnelClosedException()
            NoStream
        }

        override fun notifyNetworkChanged() = synchronized(this@FakeTunnelClients) { if (!isClosed) networkChanges++ }

        override fun wake() = synchronized(this@FakeTunnelClients) { if (!isClosed) wakes++ }

        override val path: TunnelPath? get() = synchronized(this@FakeTunnelClients) { if (isClosed) null else this@FakeTunnelClients.path }

        override fun close() = synchronized(this@FakeTunnelClients) {
            if (!isClosed) closed++
            isClosed = true
        }
    }

    /** A stream with nothing behind it: the tests that open one only look at whether it opened. */
    private object NoStream : TunnelStream {
        override fun read(buffer: ByteArray, offset: Int, length: Int, timeoutMs: Long): Int = -1

        override fun write(buffer: ByteArray, offset: Int, length: Int) = Unit

        override fun shutdownOutput() = Unit

        override fun abort() = Unit
    }
}
