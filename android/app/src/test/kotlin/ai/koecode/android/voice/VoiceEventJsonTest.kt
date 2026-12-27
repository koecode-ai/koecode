// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Test

class VoiceEventJsonTest {
    private enum class Kind { Ready }

    @Test
    fun anEventIsOneJsonObjectWithItsNameAndClockFirst() {
        val line = VoiceEventJson.line("utterance", 1234, linkedMapOf("index" to 1, "text" to "haz \"commit\"\n"))

        assertEquals("""{"ev":"utterance","mono":1234,"index":1,"text":"haz \"commit\"\n"}""", line)
    }

    @Test
    fun valuesKeepTheirJsonTypesAndTheRestIsText() {
        val parsed = Json.parseToJsonElement(
            VoiceEventJson.line(
                "routes",
                5,
                linkedMapOf(
                    "missing" to null,
                    "on" to true,
                    "rate" to 0.5,
                    "nan" to Double.NaN,
                    "kind" to Kind.Ready,
                    "inputs" to listOf("mic", "bt"),
                    "nested" to mapOf("a" to 1),
                    "other" to StringBuilder("x"),
                ),
            ),
        ) as JsonObject

        assertEquals(JsonNull, parsed["missing"])
        assertEquals("true", parsed["on"]!!.jsonPrimitive.content)
        assertEquals("0.5", parsed["rate"]!!.jsonPrimitive.content)
        assertEquals("NaN", parsed["nan"]!!.jsonPrimitive.content)
        assertEquals("Ready", parsed["kind"]!!.jsonPrimitive.content)
        assertEquals(2, (parsed["inputs"] as JsonArray).size)
        assertEquals("1", (parsed["nested"] as JsonObject)["a"]!!.jsonPrimitive.content)
        assertEquals("x", parsed["other"]!!.jsonPrimitive.content)
    }

    @Test
    fun fieldsCannotOverwriteTheEventNorTheClock() {
        val parsed = Json.parseToJsonElement(VoiceEventJson.line("tone", 7, mapOf("ev" to "fake", "mono" to 0))) as JsonObject

        assertEquals("tone", parsed["ev"]!!.jsonPrimitive.content)
        assertEquals("7", parsed["mono"]!!.jsonPrimitive.content)
    }
}
