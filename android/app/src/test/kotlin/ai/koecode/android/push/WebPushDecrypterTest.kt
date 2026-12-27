// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Test

/** RFC 8291's example (§5 and Appendix A), and what is refused. */
class WebPushDecrypterTest {
    private val rfcKeys = SoftwarePushKeys(
        privateKey(b64("q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94")),
        b64("BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"),
        mapOf("other" to ByteArray(16) { 7 }, "rfc" to b64("BTBZMqHH6r4Tts7J_aSIgg")),
    )

    /** §5's message body, as the RFC prints it. */
    private val rfcMessage = b64(
        "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27ml" +
            "mlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPT" +
            "pK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN",
    )

    private val rfcPlaintext = "When I grow up, I want to be a watermelon"

    private fun plain(result: WebPushDecrypter.Result): String =
        (result as WebPushDecrypter.Result.Plain).bytes.decodeToString()

    @Test
    fun `the RFC's example decrypts to its plaintext, opened by the secret of the engine that wrote it`() {
        val opened = WebPushDecrypter.decrypt(rfcMessage, rfcKeys) as WebPushDecrypter.Result.Plain
        assertEquals(rfcPlaintext, opened.bytes.decodeToString())
        assertEquals("rfc", opened.engineId)
    }

    @Test
    fun `the test encrypter with the RFC's salt and sender key gives the RFC's message`() {
        val sender = privateKey(b64("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw")) to
            b64("BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8")
        val message = WebPushTestEncrypter.encrypt(rfcPlaintext.toByteArray(), rfcKeys, "rfc", salt = b64("DGv6ra1nlYgDCS1FRnbzlw"), sender = sender)
        assertArrayEquals(rfcMessage, message)
    }

    @Test
    fun `a round trip with fresh keys and padding zeros after the delimiter`() {
        val keys = SoftwarePushKeys.random("e1", "e2")
        val text = "{\"v\":1,\"id\":\"a\"} — ünïcode"
        val opened = WebPushDecrypter.decrypt(WebPushTestEncrypter.encrypt(text.toByteArray(), keys, "e2"), keys) as WebPushDecrypter.Result.Plain
        assertEquals(text, opened.bytes.decodeToString())
        assertEquals("e2", opened.engineId)
    }

    @Test
    fun `what is not for these keys, changed or cut is refused`() {
        val refused = { body: ByteArray, keys: PushKeys -> (WebPushDecrypter.decrypt(body, keys) as WebPushDecrypter.Result.Refused).failure }
        assertEquals("another install's keys", WebPushDecrypter.Failure.Authentication, refused(rfcMessage, SoftwarePushKeys.random("rfc")))
        val otherAuth = SoftwarePushKeys(privateKey(b64("q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94")), rfcKeys.publicKey, mapOf("rfc" to ByteArray(16)))
        assertEquals("another auth secret", WebPushDecrypter.Failure.Authentication, refused(rfcMessage, otherAuth))
        val forgotten = SoftwarePushKeys(privateKey(b64("q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94")), rfcKeys.publicKey, rfcKeys.auths()).also { it.forget("rfc") }
        assertEquals("an engine whose secret was forgotten (unpaired)", WebPushDecrypter.Failure.Authentication, refused(rfcMessage, forgotten))
        val flipped = rfcMessage.copyOf().also { it[it.size - 1] = (it[it.size - 1].toInt() xor 1).toByte() }
        assertEquals(WebPushDecrypter.Failure.Authentication, refused(flipped, rfcKeys))
        assertEquals(WebPushDecrypter.Failure.Malformed, refused(rfcMessage.copyOf(90), rfcKeys))
        val badKeyId = rfcMessage.copyOf().also { it[21] = 0x05 }
        assertEquals("a key id that is not a P-256 point", WebPushDecrypter.Failure.Malformed, refused(badKeyId, rfcKeys))
        val offCurve = rfcMessage.copyOf().also { body ->
            // The sender's key replaced by (1, 1), not a point of P-256.
            for (i in 22 until 86) body[i] = 0
            body[53] = 1
            body[85] = 1
        }
        assertEquals("a key id off the curve", WebPushDecrypter.Failure.Malformed, refused(offCurve, rfcKeys))
        val badIdLength = rfcMessage.copyOf().also { it[20] = 64 }
        assertEquals(WebPushDecrypter.Failure.Malformed, refused(badIdLength, rfcKeys))
        val smallRecord = rfcMessage.copyOf().also { it[16] = 0; it[17] = 0; it[18] = 0; it[19] = 20 }
        assertEquals("more than one record", WebPushDecrypter.Failure.Malformed, refused(smallRecord, rfcKeys))
    }

    @Test
    fun `the padding must end the last record`() {
        val keys = SoftwarePushKeys.random("e1")
        val decrypt = { body: ByteArray -> WebPushDecrypter.decrypt(body, keys) }
        assertEquals("zeros after the delimiter", "x", plain(decrypt(WebPushTestEncrypter.encrypt("x".toByteArray(), keys, "e1", zeros = 30))))
        assertEquals("an empty plaintext", "", plain(decrypt(WebPushTestEncrypter.encrypt(ByteArray(0), keys, "e1"))))
        val notLast = decrypt(WebPushTestEncrypter.encrypt("x".toByteArray(), keys, "e1", delimiter = 1))
        assertEquals(WebPushDecrypter.Result.Refused(WebPushDecrypter.Failure.Padding), notLast)
        val none = decrypt(WebPushTestEncrypter.encrypt(ByteArray(0), keys, "e1", delimiter = null, zeros = 4))
        assertEquals(WebPushDecrypter.Result.Refused(WebPushDecrypter.Failure.Padding), none)
    }
}
