// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package ai.koecode.koewire

import java.io.IOException
import java.math.BigInteger
import java.nio.ByteBuffer
import java.nio.charset.CharacterCodingException
import java.nio.charset.CodingErrorAction
import org.msgpack.core.MessageFormat
import org.msgpack.core.MessagePack
import org.msgpack.core.MessagePackException
import org.msgpack.core.MessageUnpacker
import org.msgpack.core.MessagePacker
import org.msgpack.value.ValueType

/**
 * MessagePack ⇄ [KoeValue] over `org.msgpack:msgpack-core`, with the KoeWire rules
 * of schema/koewire/README.md «Encoding».
 *
 * Reading keeps every value with its MessagePack kind (str stays [KoeValue.Str],
 * bin stays [KoeValue.Bin]) so the field converters can be strict. Every
 * integer width is accepted (and normalised, see [KoeValue]), float32 is read
 * as a double, map keys must be str, and ext values (which the protocol never
 * uses) are read as [KoeValue.Nil], so an unknown field that carries one is
 * ignored like any other (in a typed field it is a nil, hence an error).
 * Declared lengths are checked against the bytes left, so a hostile frame
 * cannot make it allocate more than its own size.
 *
 * Writing: integers in their shortest form, doubles as float64, [KoeValue.Bin]
 * as bin, and map keys sorted so the output is deterministic.
 */
object KoeMsgPack {
    /** Nesting deeper than this is rejected, so a hostile frame cannot exhaust the stack. */
    const val MAX_DEPTH = 256

    /** Reads exactly one value; trailing bytes are an error. */
    fun read(bytes: ByteArray): KoeValue {
        try {
            MessagePack.newDefaultUnpacker(bytes).use { u ->
                val v = Reader(u, bytes.size.toLong()).value(0)
                if (u.hasNext()) throw malformed("${bytes.size - u.totalReadBytes} trailing bytes")
                return v
            }
        } catch (e: KoeWireException) {
            throw e
        } catch (e: MessagePackException) {
            throw malformed(e.message ?: e.javaClass.simpleName)
        } catch (e: IOException) {
            throw malformed(e.message ?: e.javaClass.simpleName)
        }
    }

    /** Writes one value. */
    fun write(value: KoeValue): ByteArray =
        MessagePack.newDefaultBufferPacker().use { p ->
            pack(p, value)
            p.toByteArray()
        }

    private fun malformed(detail: String) = KoeWireException.Malformed("msgpack: $detail")

    private class Reader(private val u: MessageUnpacker, private val size: Long) {
        private val utf8 = Charsets.UTF_8.newDecoder()
            .onMalformedInput(CodingErrorAction.REPORT)
            .onUnmappableCharacter(CodingErrorAction.REPORT)

        private val left: Long get() = size - u.totalReadBytes

        private fun take(n: Int): ByteArray {
            if (n < 0 || n > left) throw malformed("unexpected end")
            return u.readPayload(n)
        }

        private fun text(b: ByteArray): String = try {
            utf8.decode(ByteBuffer.wrap(b)).toString()
        } catch (e: CharacterCodingException) {
            throw malformed("string is not UTF-8")
        }

        fun value(depth: Int): KoeValue {
            if (depth > MAX_DEPTH) throw malformed("nested too deep")
            if (!u.hasNext()) throw malformed("unexpected end")
            val format = u.nextFormat
            return when (format.valueType) {
                ValueType.NIL -> { u.unpackNil(); KoeValue.Nil }
                ValueType.BOOLEAN -> KoeValue.Bool(u.unpackBoolean())
                ValueType.INTEGER ->
                    if (format == MessageFormat.UINT64) {
                        val b = u.unpackBigInteger()
                        KoeValue.unsigned(b.toLong().toULong())
                    } else {
                        KoeValue.Int(u.unpackLong())
                    }
                ValueType.FLOAT -> KoeValue.Double(u.unpackDouble())
                ValueType.STRING -> KoeValue.Str(text(take(u.unpackRawStringHeader())))
                ValueType.BINARY -> KoeValue.Bin(take(u.unpackBinaryHeader()))
                ValueType.ARRAY -> {
                    val n = u.unpackArrayHeader()
                    // Every element takes at least one byte: do not trust the count.
                    if (n < 0 || n > left) throw malformed("unexpected end")
                    val out = ArrayList<KoeValue>(n)
                    repeat(n) { out.add(value(depth + 1)) }
                    KoeValue.Arr(out)
                }
                ValueType.MAP -> {
                    val n = u.unpackMapHeader()
                    if (n < 0 || n > left / 2) throw malformed("unexpected end")
                    val out = LinkedHashMap<String, KoeValue>(n * 2)
                    repeat(n) {
                        val key = (value(depth + 1) as? KoeValue.Str)?.value
                            ?: throw malformed("map key is not a string")
                        out[key] = value(depth + 1)
                    }
                    KoeValue.Obj(out)
                }
                ValueType.EXTENSION -> {
                    val h = u.unpackExtensionTypeHeader()
                    take(h.length)
                    KoeValue.Nil
                }
                null -> throw malformed("reserved byte")
            }
        }
    }

    private fun pack(p: MessagePacker, v: KoeValue) {
        when (v) {
            KoeValue.Nil -> p.packNil()
            is KoeValue.Bool -> p.packBoolean(v.value)
            is KoeValue.Int -> p.packLong(v.value)
            is KoeValue.UInt -> p.packBigInteger(BigInteger(v.value.toString()))
            is KoeValue.Double -> p.packDouble(v.value)
            is KoeValue.Str -> {
                val b = v.value.toByteArray(Charsets.UTF_8)
                p.packRawStringHeader(b.size)
                p.writePayload(b)
            }
            is KoeValue.Bin -> {
                p.packBinaryHeader(v.value.size)
                p.writePayload(v.value)
            }
            is KoeValue.Arr -> {
                p.packArrayHeader(v.value.size)
                v.value.forEach { pack(p, it) }
            }
            is KoeValue.Obj -> {
                p.packMapHeader(v.value.size)
                for (k in v.value.keys.sorted()) {
                    val b = k.toByteArray(Charsets.UTF_8)
                    p.packRawStringHeader(b.size)
                    p.writePayload(b)
                    pack(p, v.value.getValue(k))
                }
            }
        }
    }
}
