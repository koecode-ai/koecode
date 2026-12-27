// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.koewire.KoeJson
import ai.koecode.koewire.PushPayload
import ai.koecode.koewire.PushResolved
import java.util.Base64
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerializationException

/**
 * A data message of the relay (`{k, p}`, contract «Push shapes»), decrypted and read: the engine's `PushPayload` or
 * `PushResolved` (KoeWire schema, version 2).
 */
sealed interface PushMessage {
    val id: String
    val engineId: String

    data class Alert(val payload: PushPayload) : PushMessage {
        override val id get() = payload.alert.id
        override val engineId get() = payload.engineId
    }

    data class Resolved(val resolved: PushResolved) : PushMessage {
        override val id get() = resolved.id
        override val engineId get() = resolved.engineId
    }

    /**
     * Why a message is dropped; never its content. [NotJson] is also a payload of version 2 without a field the schema
     * requires (an id among them); [NoId], one whose ids are blank.
     */
    enum class Dropped { UnknownKind, NotBase64, Undecryptable, NotJson, UnknownVersion, NoId, WrongEngine }

    sealed interface Read {
        data class Message(val message: PushMessage) : Read

        data class Drop(val reason: Dropped) : Read
    }

    companion object {
        const val VERSION = 2L
        const val KIND_ALERT = "alert"
        const val KIND_RESOLVED = "resolved"
        const val FIELD_KIND = "k"
        const val FIELD_PAYLOAD = "p"

        /**
         * [data], an FCM data message, read with [keys]. The engine it names must be the one whose secret opened it:
         * an engine cannot write as another.
         */
        fun read(data: Map<String, String>, keys: PushKeys): Read {
            val kind = data[FIELD_KIND]
            if (kind != KIND_ALERT && kind != KIND_RESOLVED) return Read.Drop(Dropped.UnknownKind)
            val body = try {
                Base64.getUrlDecoder().decode(data[FIELD_PAYLOAD].orEmpty())
            } catch (_: IllegalArgumentException) {
                return Read.Drop(Dropped.NotBase64)
            }
            val opened = when (val result = WebPushDecrypter.decrypt(body, keys)) {
                is WebPushDecrypter.Result.Plain -> result
                is WebPushDecrypter.Result.Refused -> return Read.Drop(Dropped.Undecryptable)
            }
            val text = try {
                opened.bytes.decodeToString(throwOnInvalidSequence = true)
            } catch (_: CharacterCodingException) {
                return Read.Drop(Dropped.NotJson)
            }
            // The version first, so a later one with another shape is told apart from one that is not JSON.
            val version = decode(VersionOnly.serializer(), text) ?: return Read.Drop(Dropped.NotJson)
            if (version.v != VERSION) return Read.Drop(Dropped.UnknownVersion)
            val message = if (kind == KIND_ALERT) {
                decode(PushPayload.serializer(), text)?.let(::Alert)
            } else {
                decode(PushResolved.serializer(), text)?.let(::Resolved)
            } ?: return Read.Drop(Dropped.NotJson)
            if (message.id.isBlank() || message.engineId.isBlank()) return Read.Drop(Dropped.NoId)
            if (message.engineId != opened.engineId) return Read.Drop(Dropped.WrongEngine)
            return Read.Message(message)
        }

        private fun <T> decode(serializer: KSerializer<T>, text: String): T? =
            try {
                KoeJson.json.decodeFromString(serializer, text)
            } catch (_: SerializationException) {
                null
            } catch (_: IllegalArgumentException) {
                null
            }
    }
}

@kotlinx.serialization.Serializable
private data class VersionOnly(val v: Long)
