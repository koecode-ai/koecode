// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.tls.toHex
import java.util.Base64
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

class PairingLinkTest {
    private val pin = ByteArray(32) { (it * 7).toByte() }

    @Test
    fun `reads every field of an engine's link`() {
        val link = PairingLink.parse("koecode://pair?h=192.168.1.10%2Cdev-box.ts.net&p=8767&fp=${pin.toHex()}&t=tok%2Ben&n=dev%20box")
        assertEquals(listOf("192.168.1.10", "dev-box.ts.net"), link.hosts)
        assertEquals(8767, link.port)
        assertContentEquals(pin, link.spkiSha256)
        assertEquals("tok+en", link.token)
        assertEquals("dev box", link.name)
    }

    @Test
    fun `the fingerprint may be base64, and the port defaults to 8765`() {
        val b64 = Base64.getEncoder().encodeToString(pin)
        val link = PairingLink.parse("koecode://pair?h=10.0.2.2&fp=$b64&t=x")
        assertContentEquals(pin, link.spkiSha256)
        assertEquals(PairingLink.DEFAULT_PORT, link.port)
        assertNull(link.name)
        val url = Base64.getUrlEncoder().withoutPadding().encodeToString(pin)
        assertContentEquals(pin, PairingLink.parse("KOECODE://PAIR?h=a,b&fp=$url&t=x").spkiSha256)
    }

    @Test
    fun `bad links say what is wrong`() {
        val fp = pin.toHex()
        for (bad in listOf(
            "https://pair?h=a&fp=$fp&t=x",
            "koecode://session/a/b",
            "koecode://pair?fp=$fp&t=x",
            "koecode://pair?h=a&t=x",
            "koecode://pair?h=a&fp=abcd&t=x",
            "koecode://pair?h=a&fp=$fp",
            "koecode://pair?h=a&p=99999&fp=$fp&t=x",
            "koecode://pair?h=a&p=port&fp=$fp&t=x",
            "not a link",
        )) {
            assertFailsWith<IllegalArgumentException>(bad) { PairingLink.parse(bad) }
            assertNull(PairingLink.parseOrNull(bad))
        }
    }

    @Test
    fun `the token stays out of logs`() {
        val link = PairingLink.parse("koecode://pair?h=a&fp=${pin.toHex()}&t=secret")
        assertEquals(false, "secret" in link.toString())
    }
}
