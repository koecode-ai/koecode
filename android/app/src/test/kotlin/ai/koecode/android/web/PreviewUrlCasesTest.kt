// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.connection.tunnel.Loopback
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Test

/**
 * The URL the preview loads for each agent's URL of the common table of loopback URL cases
 * (`assets/loopback/url-cases.json`, read where it is): the family «proxy», the URL as it is but a wildcard host as
 * `localhost`. The classifier and the `CONNECT` are checked in core:connection (`LoopbackUrlCasesTest`).
 */
class PreviewUrlCasesTest {
    @Test
    fun thePreviewLoadsEachRowsUrlOfTheProxyFamily() {
        val path = System.getProperty("koecode.loopbackUrlCases")
        assertNotNull("koecode.loopbackUrlCases is not set", path)
        val cases = Json.parseToJsonElement(File(path!!).readText()).jsonObject.getValue("cases").jsonArray
        val counts = HashMap<String, Int>()
        for (element in cases) {
            val item = element.jsonObject
            val url = item.getValue("url").jsonPrimitive.content.replace("{alias}", ALIAS)
            counts.merge(item.getValue("kind").jsonPrimitive.content, 1, Int::plus)
            assertEquals(url, item.getValue("loopback").jsonPrimitive.boolean, Loopback.isLoopbackUrl(url))
            val expected = when (val loads = item["loads"]) {
                null -> url
                is JsonNull -> continue
                is JsonObject -> loads["proxy"]?.jsonPrimitive?.contentOrNull?.replace("{alias}", ALIAS) ?: continue
                else -> error("$url: loads")
            }
            assertEquals(url, expected, previewUrl(url))
        }
        assertEquals(COUNTS, counts)
    }

    private companion object {
        /** How many rows of each kind the table has: removing a row fails here too. */
        val COUNTS = mapOf("loopback" to 19, "rebinding" to 6, "port" to 3, "outside" to 10)

        /** `{alias}` of the table: the Mac's alias of a test engine. */
        const val ALIAS = "e-6f1c2b9a-0d3e-8f5a-9b7c-1e2d3c4b5a69.localhost"
    }
}
