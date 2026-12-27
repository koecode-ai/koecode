// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.pairing

import java.security.MessageDigest
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec
import org.bouncycastle.math.ec.rfc7748.X25519
import org.bouncycastle.math.ec.rfc7748.X25519Field

/**
 * CPACE-X25519-SHA512 of draft-irtf-cfrg-cpace-21, the pieces the PIN exchange needs ([PinExchange]), as
 * the engine's `engine/internal/cpace/cpace.go`. The scalar multiplication and
 * the field arithmetic are BouncyCastle's (`rfc7748`), the hashes and the HMAC the JCA's: nothing here is
 * a curve or a field written by hand. The shared vectors (`protocol/schema/koewire/vectors/pairing-pin.json`) check it.
 */
internal object CPace {
    const val FIELD_SIZE = 32
    private const val HASH_BLOCK_SIZE = 128

    val DSI = "CPace255".toByteArray(Charsets.US_ASCII)
    private val DSI_ISK = "CPace255_ISK".toByteArray(Charsets.US_ASCII)
    private val MAC_LABEL = "CPaceMac".toByteArray(Charsets.US_ASCII)

    /** The Montgomery coefficient A = 486662 of Curve25519. */
    private val CURVE_A = X25519Field.create().also { X25519Field.decode(byteArrayOf(0x06, 0x6d, 0x07) + ByteArray(29), 0, it) }

    /** `prepend_len`: [data] after its length in LEB128. */
    fun prependLen(data: ByteArray): ByteArray {
        val out = java.io.ByteArrayOutputStream(data.size + 3)
        var n = data.size
        do {
            out.write(if (n < 128) n else (n and 0x7f) or 0x80)
            n = n ushr 7
        } while (n != 0)
        out.write(data)
        return out.toByteArray()
    }

    /** `lv_cat`: each part after its length. */
    fun lvCat(vararg parts: ByteArray): ByteArray = parts.fold(ByteArray(0)) { acc, part -> acc + prependLen(part) }

    /** `generator_string(DSI, PRS, CI, sid, s_in_bytes)`, with its zero padding. */
    fun generatorString(dsi: ByteArray, prs: ByteArray, ci: ByteArray, sid: ByteArray, sInBytes: Int = HASH_BLOCK_SIZE): ByteArray {
        val zpad = maxOf(0, sInBytes - 1 - prependLen(prs).size - prependLen(dsi).size)
        return lvCat(dsi, prs, ByteArray(zpad), ci, sid)
    }

    /** The first 32 bytes of SHA-512 of the generator string: the field element Elligator2 maps. */
    fun hashGeneratorString(prs: ByteArray, ci: ByteArray, sid: ByteArray): ByteArray =
        sha512(generatorString(DSI, prs, ci, sid)).copyOf(FIELD_SIZE)

    /** `decodeUCoordinate` (RFC 7748: bit 255 masked) and back, canonical: the draft's «decoded field element». */
    fun decodeEncode(u: ByteArray): ByteArray {
        val e = X25519Field.create()
        X25519Field.decode(u, 0, e)
        return encode(e)
    }

    /** `calculate_generator`: Elligator2 of the hashed generator string. */
    fun calculateGenerator(prs: ByteArray, ci: ByteArray, sid: ByteArray): ByteArray {
        val r = X25519Field.create()
        X25519Field.decode(hashGeneratorString(prs, ci, sid), 0, r)
        return encode(elligator2(r))
    }

    /**
     * `map_to_curve_elligator2_curve25519`, the u coordinate only (RFC 9380 §6.7.1, as the engine's):
     * v = −A / (1 + 2r²); v when v³ + Av² + v is a square, −v − A otherwise. Constant time.
     */
    private fun elligator2(r: IntArray): IntArray {
        val one = X25519Field.create().also { X25519Field.one(it) }
        val den = X25519Field.create()
        X25519Field.sqr(r, den)
        X25519Field.add(den, den, den)
        X25519Field.add(den, one, den)
        val v = X25519Field.create()
        X25519Field.inv(den, v)
        X25519Field.mul(v, CURVE_A, v)
        X25519Field.negate(v, v)

        // gx = v·(v² + A·v + 1)
        val gx = X25519Field.create()
        X25519Field.sqr(v, gx)
        val av = X25519Field.create()
        X25519Field.mul(CURVE_A, v, av)
        X25519Field.add(gx, av, gx)
        X25519Field.add(gx, one, gx)
        X25519Field.mul(gx, v, gx)

        val other = X25519Field.create()
        X25519Field.negate(v, other)
        X25519Field.sub(other, CURVE_A, other)
        // other := v where gx is a square.
        X25519Field.cmov(isSquareMask(gx), v, 0, other, 0)
        return other
    }

    /** −1 (all bits) when [x] is a square in the field (zero included), 0 otherwise: Euler's criterion, x^((p−1)/2). */
    private fun isSquareMask(x: IntArray): Int {
        val legendre = powPminus1d2(x)
        X25519Field.normalize(legendre)
        return X25519Field.isOne(legendre) or X25519Field.isZero(legendre)
    }

    /** x^(2^254 − 10) = x^((p − 1)/2), with the usual addition chain of 2^250 − 1. */
    private fun powPminus1d2(x: IntArray): IntArray {
        fun sqrN(a: IntArray, n: Int): IntArray = X25519Field.create().also { out ->
            X25519Field.copy(a, 0, out, 0)
            repeat(n) { X25519Field.sqr(out, out) }
        }
        fun mul(a: IntArray, b: IntArray): IntArray = X25519Field.create().also { X25519Field.mul(a, b, it) }

        val x2 = sqrN(x, 1)
        val x9 = mul(sqrN(x2, 2), x)
        val x11 = mul(x9, x2)
        val e5 = mul(sqrN(x11, 1), x9) // 2^5 − 1
        val e10 = mul(sqrN(e5, 5), e5)
        val e20 = mul(sqrN(e10, 10), e10)
        val e40 = mul(sqrN(e20, 20), e20)
        val e50 = mul(sqrN(e40, 10), e10)
        val e100 = mul(sqrN(e50, 50), e50)
        val e200 = mul(sqrN(e100, 100), e100)
        val e250 = mul(sqrN(e200, 50), e50)
        val x6 = mul(x2, sqrN(x2, 1))
        return mul(sqrN(e250, 4), x6) // 2^254 − 16 + 6
    }

    private fun encode(e: IntArray): ByteArray {
        X25519Field.normalize(e)
        return ByteArray(FIELD_SIZE).also { X25519Field.encode(e, it, 0) }
    }

    /**
     * `scalar_mult_vfy`: X25519([y], [point]) (RFC 7748, [y] clamped), or null when the result is the
     * neutral element (32 zero bytes), on which a party aborts.
     */
    fun scalarMultVfy(y: ByteArray, point: ByteArray): ByteArray? {
        if (y.size != FIELD_SIZE || point.size != FIELD_SIZE) return null
        val k = ByteArray(FIELD_SIZE)
        return if (X25519.calculateAgreement(y, 0, point, 0, k, 0)) k else null
    }

    /** `ISK = SHA-512(lv_cat(DSI‖"_ISK", sid, K) ‖ transcript_ir(Ya, ADa, Yb, ADb))`. */
    fun isk(sid: ByteArray, k: ByteArray, ya: ByteArray, ada: ByteArray, yb: ByteArray, adb: ByteArray): ByteArray =
        sha512(lvCat(DSI_ISK, sid, k) + lvCat(ya, ada) + lvCat(yb, adb))

    /** `mac_key = SHA-512("CPaceMac" ‖ sid ‖ ISK)` (§10.4). */
    fun macKey(sid: ByteArray, isk: ByteArray): ByteArray = sha512(MAC_LABEL + sid + isk)

    /** A confirmation tag: `HMAC-SHA-512(mac_key, lv_cat(Y, AD))`. */
    fun tag(macKey: ByteArray, y: ByteArray, ad: ByteArray = ByteArray(0)): ByteArray =
        Mac.getInstance("HmacSHA512").run {
            init(SecretKeySpec(macKey, "HmacSHA512"))
            doFinal(lvCat(y, ad))
        }

    fun sha512(data: ByteArray): ByteArray = MessageDigest.getInstance("SHA-512").digest(data)

    fun sha256(data: ByteArray): ByteArray = MessageDigest.getInstance("SHA-256").digest(data)
}
