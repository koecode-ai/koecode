// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import io.tailcat.NodePrivateKey
import io.tailcat.NodePublicKey
import java.security.GeneralSecurityException
import java.util.Base64
import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.Json

/**
 * The remote route to a paired engine: its Tailcat address (`tc`) and this device's node key for it.
 * Both are secrets: [toString] hides them, and the store writes them only sealed by a [SecretCipher]
 * (a non-exportable Keystore key on Android).
 *
 * - [tailcat]: the engine's address, null when the engine has no remote access (the key is kept, so
 *   the next registration reuses it).
 * - [nodeKey]: this device's X25519 node key for this engine only, made once and kept until the
 *   engine is unpaired: never one per attempt.
 */
class RemoteRoute(val tailcat: String?, val nodeKey: NodeKey?) {
    init {
        require(tailcat != null || nodeKey != null) { "An empty remote route" }
    }

    override fun equals(other: Any?): Boolean =
        other is RemoteRoute && other.tailcat == tailcat && other.nodeKey == nodeKey

    override fun hashCode(): Int = (tailcat?.hashCode() ?: 0) * 31 + (nodeKey?.hashCode() ?: 0)

    override fun toString(): String =
        "RemoteRoute(tailcat=${if (tailcat != null) "…" else "none"}, nodeKey=${if (nodeKey != null) "…" else "none"})"

    /** This route with [address] as the engine's address (null: no remote access); null when nothing is left. */
    fun withTailcat(address: String?): RemoteRoute? = if (address == null && nodeKey == null) null else RemoteRoute(address, nodeKey)

    internal companion object {
        /** What the store reads for a route it could not open; it becomes no route. */
        val UNREADABLE = RemoteRoute(null, NodeKey(ByteArray(NodeKey.BYTES)))
    }
}

/** This device's Tailcat node key (X25519) for one engine. [toString] never shows it. */
class NodeKey(raw: ByteArray) {
    private val raw: ByteArray = raw.copyOf()

    init {
        require(raw.size == BYTES) { "A node key is $BYTES bytes" }
    }

    /** The key for the Tailcat client. */
    val privateKey: NodePrivateKey get() = NodePrivateKey(raw)

    /** What the engine admits (`AllowClient`) and the registration sends. */
    val publicKey: NodePublicKey get() = privateKey.publicKey

    internal fun rawCopy(): ByteArray = raw.copyOf()

    override fun equals(other: Any?): Boolean = other is NodeKey && java.security.MessageDigest.isEqual(raw, other.raw)

    override fun hashCode(): Int = raw.contentHashCode()

    override fun toString(): String = "NodeKey(<redacted>)"

    companion object {
        const val BYTES: Int = 32

        fun generate(): NodeKey = NodeKey(NodePrivateKey.generate().rawValue)
    }
}

/**
 * Seals the secrets of the paired engines file. On Android an AES-GCM key of the Keystore that never
 * leaves it; the JVM tests use a software one. Both throw [GeneralSecurityException] when they cannot.
 */
interface SecretCipher {
    fun seal(plain: ByteArray): ByteArray

    /** Throws [GeneralSecurityException] for data it did not seal or that was changed (or a lost key). */
    fun open(sealed: ByteArray): ByteArray
}

/**
 * How a [RemoteRoute] is written in the paired engines file: base64 of the [cipher]'s sealed JSON.
 * Without a cipher or when sealing fails, the write fails before replacing
 * the file. A route that cannot be opened (the Keystore key lost after a restore, a changed file)
 * reads as [RemoteRoute.UNREADABLE], which the store turns into none.
 */
internal class SealedRemoteRouteSerializer(
    private val cipher: SecretCipher?,
    private val onError: (String, Throwable) -> Unit,
) : KSerializer<RemoteRoute> {
    override val descriptor: SerialDescriptor = PrimitiveSerialDescriptor("ai.koecode.SealedRemoteRoute", PrimitiveKind.STRING)

    @Serializable
    private class Payload(val tc: String? = null, val key: String? = null)

    override fun serialize(encoder: Encoder, value: RemoteRoute) {
        val sealed = if (value === RemoteRoute.UNREADABLE) null else cipher?.let { c ->
            try {
                val payload = Payload(value.tailcat, value.nodeKey?.rawCopy()?.let(base64::encodeToString))
                base64.encodeToString(c.seal(json.encodeToString(Payload.serializer(), payload).encodeToByteArray()))
            } catch (e: GeneralSecurityException) {
                onError("seal", e)
                null
            }
        }
        encoder.encodeString(sealed ?: throw java.io.IOException("Cannot seal remote route"))
    }

    override fun deserialize(decoder: Decoder): RemoteRoute {
        return try {
            // Inside the try: a value that is not a string (a changed file) is no route either.
            val text = decoder.decodeString()
            val c = cipher ?: throw GeneralSecurityException("No cipher")
            if (text.isEmpty()) throw GeneralSecurityException("Nothing sealed")
            val payload = json.decodeFromString(Payload.serializer(), c.open(base64d.decode(text)).decodeToString())
            val tailcat = payload.tc?.let(PairingLink::checkTailcat)
            val key = payload.key?.let { NodeKey(base64d.decode(it)) }
            RemoteRoute(tailcat, key)
        } catch (e: GeneralSecurityException) {
            onError("open", e)
            RemoteRoute.UNREADABLE
        } catch (e: IllegalArgumentException) {
            // Bad base64 or JSON (SerializationException is one too), a bad address or key.
            onError("open", e)
            RemoteRoute.UNREADABLE
        }
    }

    private companion object {
        val base64: Base64.Encoder = Base64.getEncoder()
        val base64d: Base64.Decoder = Base64.getDecoder()
        val json = Json { ignoreUnknownKeys = true }
    }
}
