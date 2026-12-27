// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.pairing

import ai.koecode.connection.tls.hexToBytes
import ai.koecode.connection.tls.toHex
import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * The shared vectors of the PIN exchange (`protocol/schema/koewire/vectors/pairing-pin.json`, vendored from the daemon;
 * Gradle passes its path): the draft's appendix B.1, the low-order shares, the generators through both
 * Elligator2 branches and whole exchanges, the right one and the ones with a wrong PIN or a machine in
 * the middle. Kotlin must give exactly the engine's bytes.
 */
class PinExchangeVectorsTest {
    private val vectors: JsonObject = run {
        val path = System.getProperty("koecode.pinVectors") ?: error("koecode.pinVectors not set (core/connection/build.gradle.kts)")
        Json.parseToJsonElement(File(path).readText()).jsonObject
    }

    private fun JsonObject.hex(key: String): ByteArray = getValue(key).jsonPrimitive.content.hexToBytes()

    private fun JsonObject.str(key: String): String = getValue(key).jsonPrimitive.content

    private fun assertHex(expected: ByteArray, actual: ByteArray?, what: String) = assertEquals(expected.toHex(), actual?.toHex(), what)

    @Test
    fun `the file is the protocol of the engine`() {
        assertEquals(PinExchange.PROTOCOL, vectors.str("protocol"))
        assertEquals("CPACE-X25519-SHA512 draft-irtf-cfrg-cpace-21", vectors.str("cpace"))
    }

    @Test
    fun `the draft's appendix B1`() {
        val d = vectors.getValue("draft").jsonObject
        val prs = d.hex("prs")
        val ci = d.hex("ci")
        val sid = d.hex("sid")
        assertHex(d.hex("generator_string"), CPace.generatorString(CPace.DSI, prs, ci, sid), "generator_string")
        assertHex(d.hex("hash_generator_string"), CPace.hashGeneratorString(prs, ci, sid), "hash_generator_string")
        assertHex(d.hex("decoded_field_element"), CPace.decodeEncode(d.hex("hash_generator_string")), "decoded_field_element")
        val g = CPace.calculateGenerator(prs, ci, sid)
        assertHex(d.hex("generator"), g, "generator")
        val ya = CPace.scalarMultVfy(d.hex("ya"), g)
        val yb = CPace.scalarMultVfy(d.hex("yb"), g)
        assertHex(d.hex("share_a"), ya, "share_a")
        assertHex(d.hex("share_b"), yb, "share_b")
        val k = CPace.scalarMultVfy(d.hex("ya"), yb!!)
        assertHex(d.hex("k"), k, "K by A")
        assertHex(d.hex("k"), CPace.scalarMultVfy(d.hex("yb"), ya!!), "K by B")
        assertHex(d.hex("isk_ir"), CPace.isk(sid, k!!, ya, d.hex("ada"), yb, d.hex("adb")), "ISK_IR")
    }

    @Test
    fun `a low-order share is refused by both sides`() {
        val shares = vectors.getValue("low_order_shares").jsonArray.map { it.jsonPrimitive.content.hexToBytes() }
        assertTrue(shares.isNotEmpty())
        val cert = byteArrayOf(1, 2, 3)
        for (share in shares) {
            assertNull(CPace.scalarMultVfy(ByteArray(32) { 0x55 }, share), "K for ${share.toHex()}")
            assertFailsWith<PinExchange.InvalidShareException>("engine with ${share.toHex()}") {
                PinExchange.Responder("123456", cert, cert, ByteArray(PinExchange.SID_SIZE), share)
            }
            val client = PinExchange.Initiator("123456", cert, cert)
            assertFailsWith<PinExchange.InvalidShareException>("client with ${share.toHex()}") { client.confirm(share) }
            assertTrue(client.used, "abandoned after a low-order share")
        }
    }

    @Test
    fun `scalar_mult_vfy on every point of B1_10`() {
        val v = vectors.getValue("scalar_mult_vfy").jsonObject
        val scalar = v.hex("scalar")
        for (case in v.getValue("cases").jsonArray.map { it.jsonObject }) {
            val expected = case.str("result")
            val actual = CPace.scalarMultVfy(scalar, case.hex("u"))
            assertEquals(expected.ifEmpty { null }, actual?.toHex(), "u = ${case.str("u")}")
        }
    }

    @Test
    fun `generators through both Elligator2 branches`() {
        val generators = vectors.getValue("generators").jsonArray.map { it.jsonObject }
        assertTrue(generators.any { it.getValue("gx1_is_square").jsonPrimitive.boolean })
        assertTrue(generators.any { !it.getValue("gx1_is_square").jsonPrimitive.boolean })
        for (g in generators) {
            assertHex(g.hex("generator"), CPace.calculateGenerator(g.hex("prs"), g.hex("ci"), g.hex("sid")), "generator of sid ${g.str("sid")}")
        }
    }

    @Test
    fun `whole exchanges, right and wrong`() {
        val exchanges = vectors.getValue("exchanges").jsonArray.map { it.jsonObject }
        val names = exchanges.map { it.str("name") }
        assertTrue(names.containsAll(listOf("ok", "wrong_pin", "mitm_server_certificate", "mitm_client_certificate")), "$names")
        for (e in exchanges) {
            val name = e.str("name")
            val sid = e.hex("sid")
            val c = e.getValue("client").jsonObject
            val b = e.getValue("engine").jsonObject

            val ciA = PinExchange.channelId(c.hex("server_certificate"), c.hex("client_certificate"))
            assertHex(c.hex("ci"), ciA, "$name: client CI")
            assertHex(c.hex("generator"), CPace.calculateGenerator(c.str("pin").toByteArray(), ciA, sid), "$name: client generator")
            val client = PinExchange.Initiator.of(c.str("pin"), ciA, sid, c.hex("ya"))
            assertHex(c.hex("share"), client.share, "$name: Ya")
            assertHex(sid, client.sessionId, "$name: sid")

            val ciB = PinExchange.channelId(b.hex("server_certificate"), b.hex("client_certificate"))
            assertHex(b.hex("ci"), ciB, "$name: engine CI")
            val engine = PinExchange.Responder.of(b.str("pin"), ciB, sid, client.share, b.hex("yb"))
            assertHex(b.hex("share"), engine.share, "$name: Yb")
            assertHex(b.hex("k"), engine.k, "$name: engine K")
            assertHex(b.hex("isk"), engine.isk, "$name: engine ISK")
            assertHex(b.hex("mac_key"), engine.macKey, "$name: engine mac_key")

            val ta = client.confirm(engine.share)
            assertHex(c.hex("k"), client.k, "$name: client K")
            assertHex(c.hex("isk"), client.isk, "$name: client ISK")
            assertHex(c.hex("mac_key"), client.macKey, "$name: client mac_key")
            assertHex(c.hex("confirmation"), ta, "$name: Ta")
            assertHex(c.hex("expected_confirmation"), CPace.tag(client.macKey!!, engine.share), "$name: Tb the client expects")
            assertHex(b.hex("expected_confirmation"), CPace.tag(engine.macKey!!, client.share), "$name: Ta the engine expects")

            val tb = engine.verify(ta)
            assertEquals(e.getValue("engine_accepts").jsonPrimitive.boolean, tb != null, "$name: engine accepts")
            val sentTb = b.hex("confirmation")
            if (tb != null) assertHex(sentTb, tb, "$name: Tb")
            assertEquals(e.getValue("client_accepts").jsonPrimitive.boolean, client.verify(sentTb), "$name: client accepts")
            assertTrue(client.used && engine.used, "$name: both wiped")
            assertNull(client.k)
            assertNull(engine.macKey)
        }
    }

    @Test
    fun `a fresh exchange with the same PIN and certificates pairs, with other shares each time`() {
        val server = byteArrayOf(9, 8, 7)
        val device = byteArrayOf(1, 2, 3)
        val first = PinExchange.Initiator("042137", server, device)
        val second = PinExchange.Initiator("042137", server, device)
        assertFalse(first.share.contentEquals(second.share))
        assertFalse(first.sessionId.contentEquals(second.sessionId))
        val engine = PinExchange.Responder("042137", server, device, first.sessionId, first.share)
        val tb = assertNotNull(engine.verify(first.confirm(engine.share)))
        assertTrue(first.verify(tb))
        assertEquals("Initiator(…)", second.toString())
    }

    @Test
    fun `a party is used once`() {
        val cert = byteArrayOf(4)
        val client = PinExchange.Initiator("000000", cert, cert)
        val engine = PinExchange.Responder("000000", cert, cert, client.sessionId, client.share)
        client.confirm(engine.share)
        assertFailsWith<IllegalStateException> { client.confirm(engine.share) }
        assertFalse(client.verify(ByteArray(64)))
        assertFailsWith<IllegalStateException> { client.verify(ByteArray(64)) }
        assertNull(engine.verify(ByteArray(64)))
        assertFailsWith<IllegalStateException> { engine.verify(ByteArray(64)) }
        assertFailsWith<PinExchange.InvalidShareException> {
            PinExchange.Responder("000000", cert, cert, ByteArray(15), client.share)
        }
    }
}
