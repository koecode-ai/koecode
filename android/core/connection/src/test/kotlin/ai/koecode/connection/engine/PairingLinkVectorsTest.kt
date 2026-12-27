// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.tls.toHex
import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * The pairing links every client reads the same way (`protocol/schema/koewire/vectors/pairing-link.json`, never copied)
 * and the common corpus of Tailcat addresses (`tailcat-address.json`). Where this app answers otherwise, the
 * file says so and why, under `differences.kotlin`.
 */
class PairingLinkVectorsTest {
    private val dir = File(System.getProperty("koecode.vectorsDir") ?: error("koecode.vectorsDir not set (core/connection/build.gradle.kts)"))

    private fun read(name: String): JsonObject = Json.parseToJsonElement(File(dir, name).readText()).jsonObject

    /** What this client is expected to answer: its own entry under differences, or the common one. */
    private fun JsonObject.expected(key: String): JsonElement =
        getValue("differences").jsonObject["kotlin"]?.jsonObject?.getValue(key) ?: getValue(key)

    @Test
    fun builtInRelayNeedsNoDownload() {
        val link = read("pairing-link.json").getValue("links").jsonArray.map { it.jsonObject }
            .single { it.getValue("name").jsonPrimitive.content == "Built-in Europe relay, no LAN or name" }
        val address = resolveTailcatAddress(requireNotNull(PairingLink.parse(link.getValue("link").jsonPrimitive.content).tailcat))
        assertEquals("derp-eu.koecode.ai", address.regions.single().nodes.first().hostName)
        assertTrue(address.serverDiscoPublicKey != null && address.presharedKey != null)
    }

    private fun fields(link: PairingLink?): Map<String, Any?>? = link?.let {
        mapOf("hosts" to it.hosts, "port" to it.port, "fp" to it.spkiSha256.toHex(), "token" to it.token, "name" to it.name, "tc" to it.tailcat)
    }

    private fun fields(json: JsonElement): Map<String, Any?>? = if (json is JsonNull) null else json.jsonObject.let { o ->
        fun text(key: String) = o.getValue(key).let { if (it is JsonNull) null else it.jsonPrimitive.content }
        mapOf("hosts" to o.getValue("hosts").jsonArray.map { it.jsonPrimitive.content }, "port" to o.getValue("port").jsonPrimitive.int,
            "fp" to text("fp"), "token" to text("token"), "name" to text("name"), "tc" to text("tc"))
    }

    @Test
    fun `reads every shared link as the vectors say`() {
        val links = read("pairing-link.json").getValue("links").jsonArray.map { it.jsonObject }
        assertTrue(links.isNotEmpty())
        for (v in links) {
            val name = v.getValue("name").jsonPrimitive.content
            assertEquals(fields(v.expected("expect")), fields(PairingLink.parseOrNull(v.getValue("link").jsonPrimitive.content)), name)
        }
    }

    @Test
    fun `checks every shared address as the corpus says`() {
        val corpus = read("tailcat-address.json")
        assertEquals(corpus.getValue("max_length").jsonPrimitive.int, PairingLink.MAX_TAILCAT_LENGTH)
        val addresses = corpus.getValue("addresses").jsonArray.map { it.jsonObject }
        assertTrue(addresses.isNotEmpty())
        val wrong = addresses.filter { a ->
            val valid = runCatching { PairingLink.checkTailcat(a.getValue("tc").jsonPrimitive.content) }.isSuccess
            valid != a.expected("valid").jsonPrimitive.boolean
        }.map { it.getValue("name").jsonPrimitive.content }
        assertEquals(emptyList(), wrong)
    }

    @Test
    fun `the Tailcat address stays out of logs and errors`() {
        // The longest valid address of the corpus: its keys and, at the end, its preshared key.
        val tc = read("tailcat-address.json").getValue("addresses").jsonArray.map { it.jsonObject }
            .filter { it.expected("valid").jsonPrimitive.boolean }.map { it.getValue("tc").jsonPrimitive.content }.maxBy { it.length }
        fun link(address: String) = "koecode://pair?h=a&fp=${ByteArray(32).toHex()}&t=x&tc=$address"
        val logged = PairingLink.parse(link(tc)).toString()
        val error = assertFailsWith<IllegalArgumentException> { PairingLink.parse(link(tc.dropLast(9))) }.message.orEmpty()
        for (secret in listOf(tc.drop(2).take(12), tc.dropLast(9).takeLast(12))) {
            assertFalse(secret in logged)
            assertFalse(secret in error)
        }
    }
}
