// SPDX-License-Identifier: BSD-3-Clause
// Copyright © 2026 Think Big Labs S.L.

package io.tailcat

import io.tailcat.crypto.NaClBox
import io.tailcat.crypto.TailcatCrypto as C
import kotlin.test.*

/**
 * Local change (VENDORED.md, "Cryptography"): known-answer tests from the specifications for every primitive
 * the fork uses, on top of upstream's CryptoTest. Each vector was also checked against Go's x/crypto and
 * Python's hashlib when it was added.
 */
class CryptoVectorsTest {
    private fun h(s: String): ByteArray {
        val clean = s.filterNot { it.isWhitespace() }
        return ByteArray(clean.length / 2) { clean.substring(it * 2, it * 2 + 2).toInt(16).toByte() }
    }
    private fun eq(expected: String, actual: ByteArray) = assertContentEquals(h(expected), actual)
    private fun flipped(bytes: ByteArray, bit: Int) = bytes.copyOf().also { it[bit / 8] = (it[bit / 8].toInt() xor (1 shl (bit % 8))).toByte() }

    private val sunscreen = "Ladies and Gentlemen of the class of '99: If I could offer you only one tip for the future, sunscreen would be it.".encodeToByteArray()

    // RFC 7748 §5.2: two single scalar multiplications, the second with the high bit of u set (ignored).
    @Test fun x25519Rfc7748ScalarMultiplication() {
        eq("c3da55379de9c6908e94ea4df28d084f32eccf03491c71f754b4075577a28552",
            C.sharedSecret(h("a546e36bf0527c9d3b16154b82465edd62144c0ac1fc5a18506a2244ba449ac4"), h("e6db6867583030db3594c1a424b15f7c726624ec26b3353b10a903a6d0ab1c4c")))
        eq("95cbde9476e8907d7aade45cb4b873f88b595a68799fa152e6f8f7647aac7957",
            C.sharedSecret(h("4b66e9d4d1b4673c5ad22691957d6af5c11b6421e0ea01d42ca4169e7918ba0d"), h("e5210f12786811d3f4b7959d0538ae2c31dbe7106fc03c3efc4cd549c715a493")))
    }

    // RFC 7748 §5.2: k = u = 9, then k, u = X25519(k, u), k; after 1 and after 1,000 iterations.
    @Test fun x25519Rfc7748Iterations() {
        var k = ByteArray(32).also { it[0] = 9 }; var u = k.copyOf()
        for (i in 1..1000) {
            val next = C.sharedSecret(k, u); u = k; k = next
            if (i == 1) eq("422c8e7a6227d7bca1350b3e2bb7279f7897b87bb6854b783c60e80311ae3079", k)
        }
        eq("684cf59ba83309552800ef566f2f4d3c1c3887c49360e3875f2eb94d99532c51", k)
    }

    // RFC 7748 §6.1: Alice and Bob's key pairs and their shared secret.
    @Test fun x25519Rfc7748DiffieHellman() {
        val alice = h("77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a")
        val bob = h("5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb")
        eq("8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a", C.publicKey(alice))
        eq("de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f", C.publicKey(bob))
        eq("4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742", C.sharedSecret(alice, C.publicKey(bob)))
        eq("4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742", C.sharedSecret(bob, C.publicKey(alice)))
    }

    // Points of small order (and their encodings with the ignored high bit set) give an all-zero secret,
    // which is rejected, so a peer cannot force a known secret (RFC 7748 §6.1).
    @Test fun x25519RejectsLowOrderPoints() {
        val alice = h("77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a")
        val lowOrder = listOf(
            "0000000000000000000000000000000000000000000000000000000000000000",
            "0100000000000000000000000000000000000000000000000000000000000000",
            "e0eb7a7c3b41b8ae1656e3faf19fc46ada098deb9c32b1fd866205165f49b800",
            "5f9c95bca3508c24b1d0b1559c83ef5b04445cc4581c8e86d8224eddd09f1157",
            "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
            "edffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
            "eeffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f")
        for (point in lowOrder.map(::h) + lowOrder.map { h(it).also { p -> p[31] = (p[31].toInt() or 0x80).toByte() } }) {
            assertFailsWith<C.CryptoException> { C.sharedSecret(alice, point) }
            assertFailsWith<C.CryptoException> { NaClBox.seal(sunscreen, ByteArray(24), point, alice) }
        }
        assertFailsWith<C.CryptoException> { C.sharedSecret(alice, ByteArray(31)) }
    }

    // RFC 8439 §2.5.2: Poly1305.
    @Test fun poly1305Rfc8439() {
        eq("a8061dc1305136c6c22b8baf0c0127a9",
            C.poly1305("Cryptographic Forum Research Group".encodeToByteArray(), h("85d6be7857556d337f4452fe42d506a80103808afb0db2fd4abff6af4149f51b")))
    }

    // RFC 8439 §2.8.2: ChaCha20-Poly1305; every single-bit change of the tag, the body or the AAD is rejected.
    @Test fun chacha20Poly1305Rfc8439() {
        val key = h("808182838485868788898a8b8c8d8e8f909192939495969798999a9b9c9d9e9f")
        val nonce = h("070000004041424344454647"); val aad = h("50515253c0c1c2c3c4c5c6c7")
        val sealed = C.seal(sunscreen, key, nonce, aad)
        eq("d31a8d34648e60db7b86afbc53ef7ec2a4aded51296e08fea9e2b5a736ee62d63dbea45e8ca9671282fafb69da92728b" +
            "1a71de0a9e060b2905d6a5b67ecd3b3692ddbd7f2d778b8c9803aee328091b58fab324e4fad675945585808b4831d7bc" +
            "3ff4def08e4b7a9de576d26586cec64b61161ae10b594f09e26a7e902ecbd0600691", sealed)
        assertContentEquals(sunscreen, C.open(sealed, key, nonce, aad))
        for (bit in (sealed.size - 16) * 8 until sealed.size * 8) assertFailsWith<C.CryptoException> { C.open(flipped(sealed, bit), key, nonce, aad) }
        for (bit in listOf(0, 7, 300)) assertFailsWith<C.CryptoException> { C.open(flipped(sealed, bit), key, nonce, aad) }
        for (bit in aad.indices.map { it * 8 }) assertFailsWith<C.CryptoException> { C.open(sealed, key, nonce, flipped(aad, bit)) }
        assertFailsWith<C.CryptoException> { C.open(sealed.copyOf(15), key, nonce, aad) }
        assertFailsWith<C.CryptoException> { C.open(sealed, key, h("070000004041424344454648"), aad) }
        // An empty message is just its tag.
        assertContentEquals(byteArrayOf(), C.open(C.seal(byteArrayOf(), key, nonce), key, nonce))
    }

    // draft-irtf-cfrg-xchacha-03 §2.2.1 (HChaCha20) and §A.3.1 (XChaCha20-Poly1305).
    @Test fun xchacha20Poly1305Draft() {
        eq("82413b4227b27bfed30e42508a877d73a0f9e4d58a74a853c12ec41326d3ecdc",
            C.hChaCha(h("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"), h("000000090000004a0000000031415927")))
        val key = h("808182838485868788898a8b8c8d8e8f909192939495969798999a9b9c9d9e9f")
        val nonce = h("404142434445464748494a4b4c4d4e4f5051525354555657"); val aad = h("50515253c0c1c2c3c4c5c6c7")
        val sealed = C.xSeal(sunscreen, key, nonce, aad)
        eq("bd6d179d3e83d43b9576579493c0e939572a1700252bfaccbed2902c21396cbb731c7f1b0b4aa6440bf3a82f4eda7e39" +
            "ae64c6708c54c216cb96b72e1213b4522f8c9ba40db5d945b11b69b982c1bb9e3f3fac2bc369488f76b2383565d3fff9" +
            "21f9664c97637da9768812f615c68b13b52ec0875924c1c7987947deafd8780acf49", sealed)
        assertContentEquals(sunscreen, C.xOpen(sealed, key, nonce, aad))
        for (bit in (sealed.size - 16) * 8 until sealed.size * 8) assertFailsWith<C.CryptoException> { C.xOpen(flipped(sealed, bit), key, nonce, aad) }
        assertFailsWith<C.CryptoException> { C.xOpen(sealed, key, flipped(nonce, 0), aad) }
    }

    // RFC 7693 Appendix C ("abc") and Appendix E (the self-test over digest sizes, input sizes and keys).
    @Test fun blake2sRfc7693() {
        eq("508c5e8c327c14e2e1a72ba34eeb452f37458b209ed63a294d999b4c86675982", C.blake2s("abc".encodeToByteArray()))
        fun sequence(length: Int, seed: Int): ByteArray {
            var a = 0xDEAD4BAD.toInt() * seed; var b = 1
            return ByteArray(length) { val t = a + b; a = b; b = t; (t ushr 24).toByte() }
        }
        var all = byteArrayOf()
        for (digestLength in listOf(16, 20, 28, 32)) for (inputLength in listOf(0, 3, 64, 65, 255, 1024)) {
            val input = sequence(inputLength, inputLength)
            all += C.blake2s(input, digestLength = digestLength)
            all += C.blake2s(input, sequence(digestLength, digestLength), digestLength)
        }
        eq("6a411f08ce25adcdfb02aba641451cec53c598b24f4fc787fbdc88797f4c1dfe", C.blake2s(all))
    }

    // NaCl's own box test (tests/box.c, box2.c and core1.c): Alice to Bob with RFC 7748's keys.
    @Test fun naclBox() {
        val aliceSecret = h("77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a")
        val bobSecret = h("5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb")
        // crypto_box_beforenm: HSalsa20 of the shared secret with a zero nonce.
        eq("1b27556473e985d462cd51197a9a46c76009549eac6474f206c4ee0844f68389",
            C.hsalsa(C.sharedSecret(aliceSecret, C.publicKey(bobSecret)), ByteArray(16)))
        val nonce = h("69696ee955b62b73cd62bda875fc73d68219e0036b7a0b37")
        val message = h("be075fc53c81f2d5cf141316ebeb0c7b5228c52a4c62cbd44b66849b64244ffce5ecbaaf33bd751a1ac728d45e6c6129" +
            "6cdc3c01233561f41db66cce314adb310e3be8250c46f06dceea3a7fa1348057e2f6556ad6b1318a024a838f21af1fde04" +
            "8977eb48f59ffd4924ca1c60902e52f0a089bc76897040e082f937763848645e0705")
        val boxed = NaClBox.seal(message, nonce, C.publicKey(bobSecret), aliceSecret)
        eq("f3ffc7703f9400e52a7dfb4b3d3305d98e993b9f48681273c29650ba32fc76ce48332ea7164d96a4476fb8c531a1186a" +
            "c0dfc17c98dce87b4da7f011ec48c97271d2c20f9b928fe2270d6fb863d51738b48eeee314a7cc8ab932164548e526ae9" +
            "0224368517acfeabd6bb3732bc0e9da99832b61ca01b6de56244a9e88d5f9b37973f622a43d14a6599b1f654cb45a74e355a5", boxed)
        assertContentEquals(message, NaClBox.open(boxed, nonce, C.publicKey(aliceSecret), bobSecret))
        // The tag is the first 16 bytes: any one-bit change, or a change of the body, is rejected.
        for (bit in 0 until 128) assertFailsWith<C.CryptoException> { NaClBox.open(flipped(boxed, bit), nonce, C.publicKey(aliceSecret), bobSecret) }
        assertFailsWith<C.CryptoException> { NaClBox.open(flipped(boxed, 200), nonce, C.publicKey(aliceSecret), bobSecret) }
        assertFailsWith<C.CryptoException> { NaClBox.open(boxed.copyOf(15), nonce, C.publicKey(aliceSecret), bobSecret) }
    }

    @Test fun constantTimeEqual() {
        assertTrue(C.constantTimeEqual(h("00ff10"), h("00ff10")))
        assertFalse(C.constantTimeEqual(h("00ff10"), h("00ff11")))
        assertFalse(C.constantTimeEqual(h("00ff10"), h("00ff")))
        assertTrue(C.constantTimeEqual(byteArrayOf(), byteArrayOf()))
    }
}
