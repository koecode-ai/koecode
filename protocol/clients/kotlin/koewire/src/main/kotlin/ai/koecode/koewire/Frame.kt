// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package ai.koecode.koewire

/** Who sends a message. */
enum class Direction(val raw: String) {
    ServerToClient("s2c"),
    ClientToServer("c2s"),
    Both("both"),
}

/** A message of the KoeWire catalog, as the schema describes it (extensions x-*). */
data class MessageInfo(
    val direction: Direction,
    /** Not an event: carries no `seq` and is never replayed by resync. */
    val ephemeral: Boolean,
    /** Documentation area. */
    val area: String,
    /** Capability the message needs, if any. */
    val capability: Capability?,
)

/**
 * One protocol KoeWire frame: a flat map with `type` (`session.patch`), the
 * engine's sequence number `seq` (events only, at least 1), and the fields of
 * the message.
 */
data class Frame(
    val message: Message,
    /** The engine's sequence number: present on events, absent on every other frame. */
    val seq: Long? = null,
    /**
     * Set by [decode] when the frame has a known type but could not be read as
     * it (a required field missing, a field of the wrong type, a nil): [message]
     * is then [Message.Unknown], so the caller can log it and go on.
     */
    val decodeError: KoeWireException? = null,
) {
    init {
        require(seq == null || seq >= 1) { "seq must be at least 1" }
    }

    /** The frame's `type`. */
    val type: String get() = message.messageType.rawValue

    /** The frame as one map: the message's fields, `type` and `seq`. */
    fun toValue(): KoeValue {
        val m = LinkedHashMap(message.toValue().asMap ?: emptyMap())
        m["type"] = KoeValue.Str(type)
        seq?.let { m["seq"] = KoeValue.Int(it) }
        return KoeValue.Obj(m)
    }

    /**
     * The frame as MessagePack: keys as the schema names them, absent
     * optionals omitted, integers in their shortest form, bin fields as bin,
     * numbers as float64, map keys sorted.
     */
    fun encode(): ByteArray = KoeMsgPack.write(toValue())

    /** The frame as JSON text (bin fields as base64 strings). */
    fun encodeJson(): String = KoeJson.write(toValue())

    companion object {
        /**
         * Reads one frame, MessagePack or JSON text (a MessagePack map starts
         * with a fixmap, map16 or map32 byte; JSON with `{`), with the strict
         * rules of schema/koewire/README.md «Encoding». A type this library does
         * not know is returned as [Message.Unknown] without error; a known type
         * that fails to read is returned as [Message.Unknown] with
         * [decodeError] set. It throws [KoeWireException] only when the bytes
         * are not a frame (or `type`/`seq` are wrong).
         */
        fun decode(bytes: ByteArray): Frame = when {
            KoeProtocol.isMessagePack(bytes) -> decodeValue(KoeMsgPack.read(bytes), json = false)
            KoeProtocol.isJsonObject(bytes) -> decodeValue(KoeJson.read(bytes.toString(Charsets.UTF_8)), json = true)
            else -> throw KoeWireException.NotAFrame()
        }

        /** Reads one frame sent as JSON text. */
        fun decodeJson(text: String): Frame = decode(text.toByteArray(Charsets.UTF_8))

        /**
         * [decode] for a frame already read into a value. With [json], bin
         * fields are read from base64 strings; without it, from MessagePack bin.
         */
        fun decodeValue(value: KoeValue, json: Boolean = false): Frame {
            val all = value.asMap ?: throw KoeWireException.NotAFrame()
            val type = (all["type"] as? KoeValue.Str)?.value
            if (type.isNullOrEmpty()) throw KoeWireException.NoType()
            val context = KoeContext.frame(json)
            var seq: Long? = null
            all["seq"]?.let { s ->
                // A nil seq is an error like any other nil field.
                val n = (s as? KoeValue.Int)?.value
                if (n == null || n < 1) throw KoeWireException.BadSeq(type)
                seq = n
            }
            val rest = KoeValue.Obj(all.filterKeys { it != "type" && it != "seq" })
            val messageType = MessageType.of(type)
            return try {
                Frame(readMessage(messageType, rest, context), seq)
            } catch (e: KoeWireException) {
                Frame(Message.Unknown(type, rest), seq, e)
            }
        }
    }
}

/** Facts about the protocol; the versions are generated from the schema. */
object KoeProtocol {
    /** Protocol line of the schema (koecode.asyncapi.yaml info.x-protocol-version). */
    const val VERSION: Int = KOE_PROTOCOL_VERSION

    /** Oldest protocol line this schema still speaks. */
    const val MIN_VERSION: Int = KOE_MIN_PROTOCOL_VERSION

    /**
     * Whether the bytes start like a MessagePack map (fixmap, map16 or
     * map32): binary frames are told from JSON ones this way.
     */
    fun isMessagePack(bytes: ByteArray): Boolean {
        if (bytes.isEmpty()) return false
        val c = bytes[0].toInt() and 0xff
        return c in 0x80..0x8f || c == 0xde || c == 0xdf
    }

    internal fun isJsonObject(bytes: ByteArray): Boolean {
        val c = bytes.firstOrNull { it != ' '.code.toByte() && it != '\t'.code.toByte() && it != '\n'.code.toByte() && it != '\r'.code.toByte() }
        return c == '{'.code.toByte()
    }
}
