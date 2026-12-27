// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package ai.koecode.koewire

import java.util.Base64

/** An error of the codec. Two errors are equal when their kind and text are. */
sealed class KoeWireException(message: String) : Exception(message) {
    /** The bytes are neither a MessagePack map nor a JSON object. */
    class NotAFrame : KoeWireException("koewire: not a MessagePack map or JSON object")

    /** The frame has no `type` string. */
    class NoType : KoeWireException("koewire: frame without type")

    /** The frame's `seq` is not an integer of at least 1. */
    class BadSeq(val type: String) : KoeWireException("koewire: $type: seq is not an integer >= 1")

    /** The MessagePack or JSON is broken. */
    class Malformed(val detail: String) : KoeWireException("koewire: $detail")

    /** A field could not be read; path is dotted from the message (`sessions.3.state`). */
    class Field(val path: String, val reason: String) : KoeWireException("koewire: $path: $reason")

    override fun equals(other: Any?): Boolean =
        other is KoeWireException && other.javaClass == javaClass && other.message == message

    override fun hashCode(): Int = message.hashCode()

    override fun toString(): String = message ?: javaClass.simpleName
}

/** A type of the schema that converts to [KoeValue]: the generated messages, defs and rpc params/results. */
interface KoeValueConvertible {
    /** The value to write: absent optionals are left out. */
    fun toValue(): KoeValue
}

/** The companion of a generated type: reads it from a [KoeValue]. */
interface KoeReadable<T : KoeValueConvertible> {
    /**
     * Reads the value with the strict rules of schema/koewire/README.md «Encoding».
     * The value's wire encoding is unknown here (it may come from the free
     * `params`/`result` of an rpc, of a MessagePack or a JSON frame), so a bin
     * field takes MessagePack bin or a base64 string; [Frame.decode] is
     * stricter and takes only the form of the frame's encoding.
     */
    fun fromValue(value: KoeValue): T
}

/** How bin fields are written in the value being read. */
internal enum class KoeBinForm {
    /** A MessagePack frame: bin only. */
    MsgPack,

    /** A JSON frame: base64 string only. */
    Json,

    /** A free value (rpc params/result) whose frame encoding is unknown: either. */
    Either,
}

/** What a converter knows about the frame being read. */
class KoeContext internal constructor(
    /** Dotted path of the value being read, for errors. */
    val path: String,
    /** How bin fields are written. */
    internal val bin: KoeBinForm,
) {
    /** True when the frame came as JSON text: bin fields are base64 strings. */
    val json: Boolean get() = bin == KoeBinForm.Json

    internal fun appending(key: String) = KoeContext(if (path.isEmpty()) key else "$path.$key", bin)

    internal fun fail(reason: String) = KoeWireException.Field(path.ifEmpty { "(value)" }, reason)

    companion object {
        /** The context of `fromValue`: a value of unknown encoding (see [KoeReadable.fromValue]). */
        internal val root = KoeContext("", KoeBinForm.Either)

        /** The context of a frame's fields. */
        internal fun frame(json: Boolean) = KoeContext("", if (json) KoeBinForm.Json else KoeBinForm.MsgPack)
    }
}

/** Reads one field value into a Kotlin type. */
internal typealias KoeConv<T> = (KoeValue, KoeContext) -> T

/** The text of a field sent as nil: KoeWire omits absent fields instead. */
internal const val NULL_NOT_ALLOWED = "null is not allowed: omit the field"

/** The fields of one object being read; generated types read through it. */
class KoeReader internal constructor(value: KoeValue, internal val context: KoeContext) {
    internal val fields: Map<String, KoeValue> =
        (value as? KoeValue.Obj)?.value ?: throw context.fail("want map, got ${value.kindName}")

    /** A required field: absent is an error, and so is nil. */
    internal fun <T> req(key: String, conv: KoeConv<T>): T {
        val ctx = context.appending(key)
        val v = fields[key] ?: throw ctx.fail("required field missing")
        if (v.isNil) throw ctx.fail(NULL_NOT_ALLOWED)
        return conv(v, ctx)
    }

    /** An optional field: absent is null; nil is an error. */
    internal fun <T> opt(key: String, conv: KoeConv<T>): T? {
        val v = fields[key] ?: return null
        val ctx = context.appending(key)
        if (v.isNil) throw ctx.fail(NULL_NOT_ALLOWED)
        return conv(v, ctx)
    }
}

/**
 * The converters the generated code uses (one per kind of the schema), with
 * the strict rules of schema/koewire/README.md «Encoding»: every value has exactly
 * the type the schema gives it.
 */
internal object KC {
    /** A str; a bin is an error. */
    val string: KoeConv<String> = { v, ctx ->
        (v as? KoeValue.Str)?.value ?: throw ctx.fail("want string, got ${v.kindName}")
    }

    /**
     * Any integer width and signedness (MessagePack writes the shortest form);
     * JSON: an integer literal. A uint64 above Long.MAX_VALUE, a float and a
     * bool are errors.
     */
    val int: KoeConv<Long> = { v, ctx ->
        when (v) {
            is KoeValue.Int -> v.value
            is KoeValue.UInt -> throw ctx.fail("integer ${v.value} does not fit in int64")
            else -> throw ctx.fail("want integer, got ${v.kindName}")
        }
    }

    /** A float or an integer. */
    val double: KoeConv<Double> = { v, ctx ->
        when (v) {
            is KoeValue.Double -> v.value
            is KoeValue.Int -> v.value.toDouble()
            is KoeValue.UInt -> v.value.toDouble()
            else -> throw ctx.fail("want number, got ${v.kindName}")
        }
    }

    /** A bool only (0 and 1 are integers, an error). */
    val bool: KoeConv<Boolean> = { v, ctx ->
        (v as? KoeValue.Bool)?.value ?: throw ctx.fail("want boolean, got ${v.kindName}")
    }

    /**
     * A bin field: MessagePack bin in a MessagePack frame, a base64 string in a
     * JSON frame, and either in a value of unknown encoding ([KoeReadable.fromValue]).
     */
    val bytes: KoeConv<ByteArray> = { v, ctx ->
        when {
            v is KoeValue.Bin && ctx.bin != KoeBinForm.Json -> v.value
            v is KoeValue.Str && ctx.bin != KoeBinForm.MsgPack -> try {
                Base64.getDecoder().decode(v.value)
            } catch (e: IllegalArgumentException) {
                throw ctx.fail("want base64 bytes")
            }
            else -> throw ctx.fail("want bytes, got ${v.kindName}")
        }
    }

    /** A free value, kept as it is (nil included). */
    val any: KoeConv<KoeValue> = { v, _ -> v }

    fun <E> array(elem: KoeConv<E>): KoeConv<List<E>> = { v, ctx ->
        val a = (v as? KoeValue.Arr)?.value ?: throw ctx.fail("want array, got ${v.kindName}")
        a.mapIndexed { i, e -> elem(e, ctx.appending(i.toString())) }
    }

    fun <E> map(elem: KoeConv<E>): KoeConv<Map<String, E>> = { v, ctx ->
        val m = (v as? KoeValue.Obj)?.value ?: throw ctx.fail("want map, got ${v.kindName}")
        m.mapValuesTo(LinkedHashMap()) { (k, e) -> elem(e, ctx.appending(k)) }
    }

    fun <S> obj(read: (KoeReader) -> S): KoeConv<S> = { v, ctx -> read(KoeReader(v, ctx)) }

    /** A named string enum; values it does not know are kept as `Unknown`. */
    fun <E> enumeration(parse: (String) -> E): KoeConv<E> = { v, ctx -> parse(string(v, ctx)) }
}

/**
 * Equality that compares ByteArrays by content, also inside lists and maps:
 * the generated classes with bin fields use it in `equals`.
 */
internal fun koeDeepEquals(a: Any?, b: Any?): Boolean = when {
    a is ByteArray && b is ByteArray -> a.contentEquals(b)
    a is List<*> && b is List<*> -> a.size == b.size && a.indices.all { koeDeepEquals(a[it], b[it]) }
    a is Map<*, *> && b is Map<*, *> ->
        a.size == b.size && a.all { (k, v) -> b.containsKey(k) && koeDeepEquals(v, b[k]) }
    else -> a == b
}

/** The hash that matches [koeDeepEquals]. */
internal fun koeDeepHash(a: Any?): Int = when (a) {
    null -> 0
    is ByteArray -> a.contentHashCode()
    is List<*> -> a.fold(1) { h, e -> 31 * h + koeDeepHash(e) }
    is Map<*, *> -> a.entries.sumOf { (k, v) -> k.hashCode() xor koeDeepHash(v) }
    else -> a.hashCode()
}
