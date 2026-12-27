// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package ai.koecode.koewire

import kotlinx.serialization.Serializable

/**
 * A free MessagePack/JSON value of protocol KoeWire: the `x-any` fields of the
 * schema, the fields of an unknown message, and the middle step of the codecs.
 * [Nil] is a value only inside free values: a typed field sent as nil is a
 * read error in KoeWire (absent fields are omitted).
 *
 * Integers are normalised: every integer that fits in a Long is [Int],
 * whatever width it came in; only a uint64 above Long.MAX_VALUE is [UInt]
 * (build integers with [unsigned] to keep that rule).
 */
@Serializable(with = KoeValueSerializer::class)
sealed class KoeValue {
    data object Nil : KoeValue()

    data class Bool(val value: Boolean) : KoeValue()

    data class Int(val value: Long) : KoeValue()

    /** A uint64 above Long.MAX_VALUE; build it with [KoeValue.unsigned]. */
    class UInt internal constructor(val value: ULong) : KoeValue() {
        override fun equals(other: Any?): Boolean = other is UInt && other.value == value
        override fun hashCode(): kotlin.Int = value.hashCode()
        override fun toString(): String = "UInt($value)"
    }

    data class Double(val value: kotlin.Double) : KoeValue()

    data class Str(val value: String) : KoeValue()

    /** MessagePack bin (base64 text in JSON). Compared by content. */
    class Bin(val value: ByteArray) : KoeValue() {
        override fun equals(other: Any?): Boolean = other is Bin && other.value.contentEquals(value)
        override fun hashCode(): kotlin.Int = value.contentHashCode()
        override fun toString(): String = "Bin(${value.size} bytes)"
    }

    data class Arr(val value: List<KoeValue>) : KoeValue()

    data class Obj(val value: Map<String, KoeValue>) : KoeValue()

    val isNil: Boolean get() = this is Nil

    /** The map, or null when this is not a map. */
    val asMap: Map<String, KoeValue>? get() = (this as? Obj)?.value

    /** The array, or null when this is not an array. */
    val asList: List<KoeValue>? get() = (this as? Arr)?.value

    /** The string, or null when this is not a string. */
    val asString: String? get() = (this as? Str)?.value

    /** The field of a map; null when this is not a map or has no such key. */
    operator fun get(key: String): KoeValue? = asMap?.get(key)

    /** The value as a short text, for logs. */
    val kindName: String
        get() = when (this) {
            Nil -> "null"
            is Bool -> "bool"
            is Int, is UInt -> "integer"
            is Double -> "double"
            is Str -> "string"
            is Bin -> "binary"
            is Arr -> "array"
            is Obj -> "map"
        }

    companion object {
        /** An unsigned integer: [Int] when it fits in a Long, [UInt] otherwise. */
        fun unsigned(value: ULong): KoeValue =
            if (value <= Long.MAX_VALUE.toULong()) Int(value.toLong()) else UInt(value)

        /**
         * Builds a value from plain Kotlin values, for tests and literals: null,
         * Boolean, any integer type, Float/Double, String, ByteArray, List, Map
         * with String keys, or a KoeValue.
         */
        fun of(v: Any?): KoeValue = when (v) {
            null -> Nil
            is KoeValue -> v
            is Boolean -> Bool(v)
            is Byte -> Int(v.toLong())
            is Short -> Int(v.toLong())
            is kotlin.Int -> Int(v.toLong())
            is Long -> Int(v)
            is ULong -> unsigned(v)
            is Float -> Double(v.toDouble())
            is kotlin.Double -> Double(v)
            is String -> Str(v)
            is ByteArray -> Bin(v)
            is List<*> -> Arr(v.map { of(it) })
            is Map<*, *> -> Obj(v.entries.associate { (k, e) ->
                require(k is String) { "KoeValue.of: map key $k is not a String" }
                k to of(e)
            })
            else -> throw IllegalArgumentException("KoeValue.of: unsupported ${v::class}")
        }

        /** A map value from pairs: `KoeValue.obj("a" to 1, "b" to "x")`. */
        fun obj(vararg pairs: Pair<String, Any?>): KoeValue = Obj(pairs.associate { (k, v) -> k to of(v) })
    }
}
