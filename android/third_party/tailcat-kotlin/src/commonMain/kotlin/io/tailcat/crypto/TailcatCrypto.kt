// SPDX-License-Identifier: BSD-3-Clause
// Copyright (c) 2026 slopus & contributors; local changes Copyright © 2026 Think Big Labs S.L.

package io.tailcat.crypto

import io.tailcat.platform.secureRandom
import org.bouncycastle.crypto.InvalidCipherTextException
import org.bouncycastle.crypto.digests.Blake2sDigest
import org.bouncycastle.crypto.digests.SHA256Digest
import org.bouncycastle.crypto.engines.XSalsa20Engine
import org.bouncycastle.crypto.macs.HMac
import org.bouncycastle.crypto.macs.Poly1305
import org.bouncycastle.crypto.modes.ChaCha20Poly1305
import org.bouncycastle.crypto.params.AEADParameters
import org.bouncycastle.crypto.params.KeyParameter
import org.bouncycastle.crypto.params.ParametersWithIV
import org.bouncycastle.math.ec.rfc7748.X25519
import org.bouncycastle.util.Arrays as BC

/**
 * Tailcat's cryptography.
 *
 * Local change (VENDORED.md, "Cryptography"): upstream implemented every primitive by hand. X25519,
 * ChaCha20-Poly1305, BLAKE2s, HMAC, SHA-256, XSalsa20 and Poly1305 now come from BouncyCastle's light-weight
 * API, the same library the app already uses for its certificates. Only HChaCha20 and HSalsa20 are still our
 * own (BouncyCastle has no public API for them); both are fixed-schedule add-rotate-xor code, audited there.
 */
internal object TailcatCrypto {
    class CryptoException(message: String) : Exception(message)
    private fun fail(message: String): Nothing = throw CryptoException(message)
    private fun checkKey(key: ByteArray) { if (key.size != 32) fail("Invalid key length") }
    fun randomBytes(count: Int): ByteArray { require(count >= 0); return secureRandom(count).also { check(it.size == count) } }

    /** Compares in time that depends only on the lengths (BouncyCastle). */
    fun constantTimeEqual(a: ByteArray, b: ByteArray): Boolean = BC.constantTimeAreEqual(a, b)

    fun publicKey(privateKey: ByteArray): ByteArray {
        checkKey(privateKey)
        return ByteArray(X25519.POINT_SIZE).also { X25519.scalarMultBase(privateKey, 0, it, 0) }
    }

    /**
     * X25519 (RFC 7748). A low-order public key gives an all-zero secret, which is rejected (RFC 7748 §6.1):
     * a peer could otherwise force a known secret.
     */
    fun sharedSecret(privateKey: ByteArray, publicKey: ByteArray): ByteArray {
        checkKey(privateKey); checkKey(publicKey)
        val result = ByteArray(X25519.POINT_SIZE)
        if (!X25519.calculateAgreement(privateKey, 0, publicKey, 0, result, 0)) fail("Invalid low-order public key")
        return result
    }

    fun sha256(data: ByteArray): ByteArray = SHA256Digest().run {
        update(data, 0, data.size); ByteArray(digestSize).also { doFinal(it, 0) }
    }

    private fun hmac(mac: HMac, key: ByteArray, message: ByteArray): ByteArray {
        mac.init(KeyParameter(key)); mac.update(message, 0, message.size)
        return ByteArray(mac.macSize).also { mac.doFinal(it, 0) }
    }
    fun hmacSHA256(key: ByteArray, message: ByteArray): ByteArray = hmac(HMac(SHA256Digest()), key, message)
    /** HMAC over unkeyed BLAKE2s-256, as WireGuard's KDF uses it (64-byte block). */
    fun hmacBlake2s(key: ByteArray, message: ByteArray): ByteArray = hmac(HMac(Blake2sDigest()), key, message)

    fun blake2s(data: ByteArray, key: ByteArray = byteArrayOf(), digestLength: Int = 32): ByteArray {
        require(key.size <= 32 && digestLength in 1..32)
        val digest = Blake2sDigest(key.takeIf { it.isNotEmpty() }, digestLength, null, null)
        digest.update(data, 0, data.size)
        return ByteArray(digestLength).also { digest.doFinal(it, 0) }
    }

    /** ChaCha20-Poly1305 (RFC 8439). BouncyCastle checks the tag in constant time before releasing anything. */
    fun seal(plaintext: ByteArray, key: ByteArray, nonce: ByteArray, authenticating: ByteArray = byteArrayOf()): ByteArray {
        checkKey(key); if (nonce.size != 12) fail("Invalid nonce length")
        return aead(true, plaintext, key, nonce, authenticating)
    }
    fun open(ciphertext: ByteArray, key: ByteArray, nonce: ByteArray, authenticating: ByteArray = byteArrayOf()): ByteArray {
        checkKey(key); if (nonce.size != 12) fail("Invalid nonce length"); if (ciphertext.size < TAG) fail("Authentication failed")
        return aead(false, ciphertext, key, nonce, authenticating)
    }
    private fun aead(encrypt: Boolean, input: ByteArray, key: ByteArray, nonce: ByteArray, aad: ByteArray): ByteArray {
        val cipher = ChaCha20Poly1305()
        cipher.init(encrypt, AEADParameters(KeyParameter(key), TAG * 8, nonce, aad))
        val output = ByteArray(cipher.getOutputSize(input.size))
        try {
            val written = cipher.processBytes(input, 0, input.size, output, 0)
            val total = written + cipher.doFinal(output, written)
            return if (total == output.size) output else output.copyOf(total)
        } catch (_: InvalidCipherTextException) {
            output.fill(0)
            fail("Authentication failed")
        }
    }

    /** XChaCha20-Poly1305 (draft-irtf-cfrg-xchacha): HChaCha20 subkey, then RFC 8439 with the last 8 nonce bytes. */
    fun xSeal(plaintext: ByteArray, key: ByteArray, nonce: ByteArray, authenticating: ByteArray = byteArrayOf()): ByteArray {
        checkKey(key); if (nonce.size != 24) fail("Invalid nonce length")
        return seal(plaintext, hChaCha(key, nonce.copyOf(16)), ByteArray(4) + nonce.copyOfRange(16, 24), authenticating)
    }
    fun xOpen(ciphertext: ByteArray, key: ByteArray, nonce: ByteArray, authenticating: ByteArray = byteArrayOf()): ByteArray {
        checkKey(key); if (nonce.size != 24) fail("Invalid nonce length")
        return open(ciphertext, hChaCha(key, nonce.copyOf(16)), ByteArray(4) + nonce.copyOfRange(16, 24), authenticating)
    }

    /** One-time Poly1305 (RFC 8439 §2.5) with a 32-byte key r‖s, as NaCl's secretbox uses it. */
    internal fun poly1305(message: ByteArray, key: ByteArray): ByteArray {
        checkKey(key)
        val mac = Poly1305(); mac.init(KeyParameter(key)); mac.update(message, 0, message.size)
        return ByteArray(TAG).also { mac.doFinal(it, 0) }
    }

    /** An XSalsa20 stream cipher (BouncyCastle) at keystream byte 0. */
    internal fun xsalsa20(key: ByteArray, nonce: ByteArray): XSalsa20Engine {
        checkKey(key); if (nonce.size != 24) fail("Invalid nonce length")
        return XSalsa20Engine().also { it.init(true, ParametersWithIV(KeyParameter(key), nonce)) }
    }
    internal fun crypt(engine: XSalsa20Engine, input: ByteArray): ByteArray =
        ByteArray(input.size).also { engine.processBytes(input, 0, input.size, it, 0) }

    // HChaCha20 and HSalsa20, our own. Audit (VENDORED.md): only 32-bit add, rotate by constants and xor on a
    // fixed schedule; every array index is a constant or a loop counter; no branch or lookup on key, nonce or
    // state. Kotlin Int arithmetic wraps and does not trap, so the time is the same for every input.
    private const val TAG = 16
    private fun u(x: Byte): Int = x.toInt() and 255
    private fun load32(b: ByteArray, i: Int): Int = u(b[i]) or (u(b[i+1]) shl 8) or (u(b[i+2]) shl 16) or (u(b[i+3]) shl 24)
    private fun put32(b: ByteArray, i: Int, x: Int) { for (j in 0..3) b[i+j] = (x ushr (j*8)).toByte() }
    private fun words(words: IntArray): ByteArray = ByteArray(words.size*4).also { out -> for (i in words.indices) put32(out,i*4,words[i]) }
    private fun rotl(x: Int, n: Int): Int = (x shl n) or (x ushr (32-n))
    private val sigmaConstants = intArrayOf(0x61707865,0x3320646e,0x79622d32,0x6b206574)
    private fun chachaRounds(state: IntArray) {
        fun q(a: Int,b: Int,c: Int,d: Int) {
            state[a]+=state[b]; state[d]=rotl(state[d] xor state[a],16); state[c]+=state[d]; state[b]=rotl(state[b] xor state[c],12)
            state[a]+=state[b]; state[d]=rotl(state[d] xor state[a],8); state[c]+=state[d]; state[b]=rotl(state[b] xor state[c],7)
        }
        repeat(10) { q(0,4,8,12); q(1,5,9,13); q(2,6,10,14); q(3,7,11,15); q(0,5,10,15); q(1,6,11,12); q(2,7,8,13); q(3,4,9,14) }
    }
    /** HChaCha20 (draft-irtf-cfrg-xchacha §2.2): 20 rounds, no feed-forward, words 0–3 and 12–15. */
    internal fun hChaCha(key: ByteArray,nonce: ByteArray): ByteArray {
        checkKey(key); require(nonce.size==16)
        val state=sigmaConstants+IntArray(8) { load32(key,it*4) }+IntArray(4) { load32(nonce,it*4) }; chachaRounds(state)
        return words(intArrayOf(0,1,2,3,12,13,14,15).map { state[it] }.toIntArray()).also { state.fill(0) }
    }
    private fun salsaState(key: ByteArray,nonce: ByteArray): IntArray = intArrayOf(sigmaConstants[0],load32(key,0),load32(key,4),load32(key,8),load32(key,12),sigmaConstants[1],load32(nonce,0),load32(nonce,4),load32(nonce,8),load32(nonce,12),sigmaConstants[2],load32(key,16),load32(key,20),load32(key,24),load32(key,28),sigmaConstants[3])
    private fun salsaRounds(x: IntArray) {
        fun q(a: Int,b: Int,c: Int,d: Int) { x[b]=x[b] xor rotl(x[a]+x[d],7); x[c]=x[c] xor rotl(x[b]+x[a],9); x[d]=x[d] xor rotl(x[c]+x[b],13); x[a]=x[a] xor rotl(x[d]+x[c],18) }
        repeat(10) { q(0,4,8,12); q(5,9,13,1); q(10,14,2,6); q(15,3,7,11); q(0,1,2,3); q(5,6,7,4); q(10,11,8,9); q(15,12,13,14) }
    }
    /** HSalsa20 (Bernstein, "Extending the Salsa20 nonce"): 20 rounds, no feed-forward, words 0,5,10,15,6–9. */
    internal fun hsalsa(key: ByteArray,nonce: ByteArray): ByteArray {
        checkKey(key); require(nonce.size==16)
        val x=salsaState(key,nonce); salsaRounds(x)
        return words(intArrayOf(0,5,10,15,6,7,8,9).map { x[it] }.toIntArray()).also { x.fill(0) }
    }
}

/** NaCl `crypto_box` (curve25519xsalsa20poly1305), as Tailscale's disco and DERP handshake use it. */
internal object NaClBox {
    private const val TAG = 16
    fun publicKey(privateKey: ByteArray): ByteArray = TailcatCrypto.publicKey(privateKey)
    /** `crypto_box_beforenm`: HSalsa20 of the X25519 secret with a zero nonce, then XSalsa20 with `nonce`. */
    private fun stream(nonce: ByteArray,publicKey: ByteArray,privateKey: ByteArray): XSalsa20Engine {
        val shared = TailcatCrypto.sharedSecret(privateKey,publicKey)
        val key = TailcatCrypto.hsalsa(shared,ByteArray(16)); shared.fill(0)
        return TailcatCrypto.xsalsa20(key,nonce).also { key.fill(0) }
    }
    fun seal(message: ByteArray,nonce: ByteArray,publicKey: ByteArray,privateKey: ByteArray): ByteArray {
        val engine = stream(nonce,publicKey,privateKey)
        // secretbox: the first 32 keystream bytes are the one-time Poly1305 key, the rest encrypts the message.
        val polyKey = TailcatCrypto.crypt(engine,ByteArray(32))
        val ciphertext = TailcatCrypto.crypt(engine,message)
        return TailcatCrypto.poly1305(ciphertext,polyKey).also { polyKey.fill(0) }+ciphertext
    }
    /** The tag is checked in constant time before anything is decrypted. */
    fun open(message: ByteArray,nonce: ByteArray,publicKey: ByteArray,privateKey: ByteArray): ByteArray {
        if (message.size<TAG) throw TailcatCrypto.CryptoException("Authentication failed")
        val engine = stream(nonce,publicKey,privateKey)
        val polyKey = TailcatCrypto.crypt(engine,ByteArray(32))
        val ciphertext = message.copyOfRange(TAG,message.size)
        val tag = TailcatCrypto.poly1305(ciphertext,polyKey).also { polyKey.fill(0) }
        if (!TailcatCrypto.constantTimeEqual(tag,message.copyOf(TAG))) throw TailcatCrypto.CryptoException("Authentication failed")
        return TailcatCrypto.crypt(engine,ciphertext)
    }
}
