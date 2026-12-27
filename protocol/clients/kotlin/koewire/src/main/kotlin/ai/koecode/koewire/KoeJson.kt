// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package ai.koecode.koewire

import java.util.Base64
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerializationException
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonDecoder
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonEncoder
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/**
 * JSON text of protocol KoeWire with `kotlinx.serialization.json`.
 *
 * [read] and [write] convert JSON text ⇄ [KoeValue]; [Frame] uses them so that
 * JSON frames get the same strict reading as MessagePack ones: an integer field
 * takes an integer literal only (`1.0` and `1e3` are doubles), and a null is an
 * error outside free values. In JSON, bin fields are base64 strings.
 *
 * [json] is the configuration for the generated `@Serializable` classes:
 * absent optionals (null) are not written and unknown keys are ignored. That
 * path is kotlinx's own: it does not apply every KoeWire rule (it reads a null
 * optional as absent), so frames from the wire go through [Frame].
 */
object KoeJson {
    /** Nesting deeper than this is rejected. */
    const val MAX_DEPTH = 256

    private val NUMBER = Regex("""-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?""")

    val json: Json = Json {
        explicitNulls = false
        ignoreUnknownKeys = true
    }

    /** Parses JSON text into a value. */
    fun read(text: String): KoeValue {
        checkDepth(text)
        val element = try {
            json.parseToJsonElement(text)
        } catch (e: SerializationException) {
            throw KoeWireException.Malformed("json: ${e.message}")
        }
        return fromElement(element, 0)
    }

    /** Writes a value as JSON text, map keys sorted, bin as base64. */
    fun write(value: KoeValue): String = json.encodeToString(JsonElement.serializer(), toElement(value))

    /**
     * kotlinx parses nested arrays recursively, so a hostile frame of many
     * `[` would overflow the stack: the nesting is checked before parsing.
     */
    private fun checkDepth(text: String) {
        var depth = 0
        var inString = false
        var escaped = false
        for (c in text) {
            when {
                escaped -> escaped = false
                inString -> when (c) {
                    '\\' -> escaped = true
                    '"' -> inString = false
                }
                c == '"' -> inString = true
                c == '[' || c == '{' -> if (++depth > MAX_DEPTH) throw KoeWireException.Malformed("json: nested too deep")
                c == ']' || c == '}' -> depth--
            }
        }
    }

    internal fun fromElement(e: JsonElement, depth: Int): KoeValue {
        if (depth > MAX_DEPTH) throw KoeWireException.Malformed("json: nested too deep")
        return when (e) {
            JsonNull -> KoeValue.Nil
            is JsonPrimitive -> primitive(e)
            is JsonArray -> KoeValue.Arr(e.map { fromElement(it, depth + 1) })
            is JsonObject -> KoeValue.Obj(e.mapValuesTo(LinkedHashMap()) { (_, v) -> fromElement(v, depth + 1) })
        }
    }

    private fun primitive(p: JsonPrimitive): KoeValue {
        val s = p.content
        if (p.isString) return KoeValue.Str(s)
        if (s == "true") return KoeValue.Bool(true)
        if (s == "false") return KoeValue.Bool(false)
        // kotlinx hands any unquoted token over as a literal: only JSON
        // numbers are values.
        if (!NUMBER.matches(s)) throw KoeWireException.Malformed("json: bad literal $s")
        // Integers stay integers; anything with a fraction or an exponent is a
        // double (1e3 is a double, so it is not read by an integer field).
        if (s.none { it == '.' || it == 'e' || it == 'E' }) {
            s.toLongOrNull()?.let { return KoeValue.Int(it) }
            s.toULongOrNull()?.let { return KoeValue.unsigned(it) }
        }
        return s.toDoubleOrNull()?.let { KoeValue.Double(it) }
            ?: throw KoeWireException.Malformed("json: bad literal $s")
    }

    @OptIn(ExperimentalSerializationApi::class) // JsonPrimitive(ULong)
    internal fun toElement(v: KoeValue): JsonElement = when (v) {
        KoeValue.Nil -> JsonNull
        is KoeValue.Bool -> JsonPrimitive(v.value)
        is KoeValue.Int -> JsonPrimitive(v.value)
        is KoeValue.UInt -> JsonPrimitive(v.value)
        is KoeValue.Double -> JsonPrimitive(v.value)
        is KoeValue.Str -> JsonPrimitive(v.value)
        is KoeValue.Bin -> JsonPrimitive(Base64.getEncoder().encodeToString(v.value))
        is KoeValue.Arr -> JsonArray(v.value.map { toElement(it) })
        is KoeValue.Obj -> JsonObject(v.value.keys.sorted().associateWith { toElement(v.value.getValue(it)) })
    }
}

/**
 * The kotlinx serializer of [KoeValue] (the `x-any` fields). JSON only: the
 * MessagePack path goes through `toValue()`/`fromValue()` and [Frame].
 */
object KoeValueSerializer : KSerializer<KoeValue> {
    @OptIn(ExperimentalSerializationApi::class)
    override val descriptor: SerialDescriptor =
        SerialDescriptor("ai.koecode.koewire.KoeValue", JsonElement.serializer().descriptor)

    override fun serialize(encoder: Encoder, value: KoeValue) {
        val json = encoder as? JsonEncoder
            ?: throw SerializationException("KoeValue serializes to JSON only; use Frame for MessagePack")
        json.encodeJsonElement(KoeJson.toElement(value))
    }

    override fun deserialize(decoder: Decoder): KoeValue {
        val json = decoder as? JsonDecoder
            ?: throw SerializationException("KoeValue deserializes from JSON only; use Frame for MessagePack")
        return KoeJson.fromElement(json.decodeJsonElement(), 0)
    }
}

/** The kotlinx serializer of the bin fields: a base64 string in JSON. */
object KoeBase64Serializer : KSerializer<ByteArray> {
    override val descriptor: SerialDescriptor =
        PrimitiveSerialDescriptor("ai.koecode.koewire.Base64", PrimitiveKind.STRING)

    override fun serialize(encoder: Encoder, value: ByteArray) {
        encoder.encodeString(Base64.getEncoder().encodeToString(value))
    }

    override fun deserialize(decoder: Decoder): ByteArray = try {
        Base64.getDecoder().decode(decoder.decodeString())
    } catch (e: IllegalArgumentException) {
        throw SerializationException("want base64 bytes: ${e.message}")
    }
}

/**
 * The kotlinx serializer of a generated string enum: the raw string, and a
 * value this version does not know is kept as `Unknown`.
 */
abstract class KoeStringEnumSerializer<E : Any>(
    serialName: String,
    private val parse: (String) -> E,
    private val raw: (E) -> String,
) : KSerializer<E> {
    override val descriptor: SerialDescriptor = PrimitiveSerialDescriptor(serialName, PrimitiveKind.STRING)

    override fun serialize(encoder: Encoder, value: E) {
        encoder.encodeString(raw(value))
    }

    override fun deserialize(decoder: Decoder): E = parse(decoder.decodeString())
}
