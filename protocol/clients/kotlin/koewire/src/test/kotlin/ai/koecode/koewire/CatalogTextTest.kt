// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package ai.koecode.koewire

import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull

/**
 * [CatalogText], generated from `texts.yaml`: a received [Text] becomes the
 * typed case of its code when the code is known and its arguments fit, and
 * [CatalogText.Unknown] with the text as it came otherwise.
 */
class CatalogTextTest {
    private val fixturesDir = File(System.getProperty("koewire.fixturesDir") ?: "../../../schema/koewire/fixtures").canonicalFile
    private val notFound = Text(code = "plan_error_plan_not_found", text = "That plan no longer exists.")
    private val notRunning = Text(code = "plan_error_plan_not_launched", text = "The plan is no longer running.")

    private fun held(reason: KoeValue?, agent: KoeValue?): Text = Text(
        code = "alert_plan_agent_held",
        args = listOfNotNull(reason?.let { "reason" to it }, agent?.let { "agent" to it }).toMap(),
        text = "Codex is held: That plan no longer exists.",
    )

    /** The detail of fixture `rpc_result@<variant>`. */
    private fun fixtureDetail(variant: String): Text {
        val frame = Frame.decode(File(fixturesDir, "rpc_result@$variant.msgpack").readBytes())
        val result = assertIs<RpcResult>(frame.message, variant)
        return assertNotNull(result.error?.detail, "$variant: no error detail")
    }

    @Test
    fun knownCode() {
        val t = held(notFound.toValue(), KoeValue.Str("Codex"))
        val c = t.toCatalog()
        assertEquals(
            CatalogText.AlertPlanAgentHeld(
                reason = CatalogText.PlanErrorPlanNotFound,
                agent = "Codex",
            ),
            c,
        )
        assertEquals(c, CatalogText.of(t))
        assertEquals("alert_plan_agent_held", c.code)
        assertEquals("{agent} is held: {reason}", c.englishTemplate)
        assertEquals(CatalogText.PlanErrorPlanNotLaunched, notRunning.toCatalog())
        assertEquals("The plan is no longer running.", CatalogText.PlanErrorPlanNotLaunched.englishTemplate)
    }

    @Test
    fun catalogLists() {
        // Sorted, and holding the codes these tests use (the catalog grows).
        assertEquals(CatalogText.knownCodes.sorted(), CatalogText.knownCodes)
        assertTrue(
            CatalogText.knownCodes.containsAll(
                listOf(
                    "alert_plan_agent_held", "plan_error_no_steps", "plan_error_plan_not_launched",
                    "plan_error_plan_not_found",
                ),
            ),
        )
        assertEquals(CatalogText.knownCodes.toSet(), CatalogText.englishTemplates.keys)
    }

    @Test
    fun unknownCodeFromFixture() {
        val d = fixtureDetail("error_detail_unknown")
        val c = d.toCatalog()
        assertEquals(CatalogText.Unknown(d), c)
        assertEquals("update_error_from_a_newer_engine", c.code)
        assertNull(c.englishTemplate)
        val kept = assertIs<CatalogText.Unknown>(c).text
        assertEquals("Update 9.1.0 failed 3 times: a reason this client does not know", kept.text)
        assertEquals("9.1.0", kept.argString("version"))
    }

    @Test
    fun nestedUnknownCode() {
        val review = Text(code = "sample_review", text = "Review")
        val c = held(review.toValue(), KoeValue.Str("Codex")).toCatalog()
        assertEquals(
            CatalogText.AlertPlanAgentHeld(
                reason = CatalogText.Unknown(review),
                agent = "Codex",
            ),
            c,
        )
    }

    @Test
    fun argumentsThatDoNotFit() {
        // A string where the catalog says text.
        val asString = held(KoeValue.Str("That plan no longer exists."), KoeValue.Str("Codex"))
        assertEquals(CatalogText.Unknown(asString), asString.toCatalog())
        // A missing argument.
        val missing = held(notFound.toValue(), null)
        assertEquals(CatalogText.Unknown(missing), missing.toCatalog())
        // No args at all.
        val none = Text(code = "alert_plan_agent_held", text = "x")
        assertEquals(CatalogText.Unknown(none), none.toCatalog())
        // A map that is not a text.
        val notText = held(KoeValue.Obj(mapOf("x" to KoeValue.Int(1))), KoeValue.Str("Codex"))
        assertEquals(CatalogText.Unknown(notText), notText.toCatalog())
        // An argument the catalog does not declare is ignored.
        val base = held(notFound.toValue(), KoeValue.Str("Codex"))
        val extra = base.copy(args = base.args.orEmpty() + ("task" to KoeValue.Int(1)))
        assertEquals(
            CatalogText.AlertPlanAgentHeld(
                reason = CatalogText.PlanErrorPlanNotFound,
                agent = "Codex",
            ),
            extra.toCatalog(),
        )
    }

    /** The arguments of every code as `texts.yaml` declares them, read from its flow-style `args: { name: kind, … }` lines (what koegen accepts there). */
    private fun catalogArguments(): Map<String, List<CatalogTextArgument>> {
        val kinds = CatalogTextArgumentKind.entries.associateBy { it.wire }
        val out = linkedMapOf<String, List<CatalogTextArgument>>()
        var code: String? = null
        for (line in File(fixturesDir.parentFile, "texts.yaml").readLines()) {
            if (line.startsWith("#") || line.isBlank()) continue
            if (!line.startsWith(" ") && line.endsWith(":")) {
                code = line.dropLast(1)
                out[code] = emptyList()
                continue
            }
            val trimmed = line.trim()
            val c = code ?: continue
            if (!trimmed.startsWith("args:")) continue
            out[c] = trimmed.removePrefix("args:").trim(' ', '{', '}').split(",").map { pair ->
                val (name, kind) = pair.split(":").map { it.trim() }
                CatalogTextArgument(name, assertNotNull(kinds[kind], "$c: kind $kind"))
            }
        }
        return out
    }

    /** The generated table gives each code's argument names and kinds, in order, exactly as `texts.yaml` declares them, and they are the template's placeholders. */
    @Test
    fun argumentsMatchTheCatalog() {
        val want = catalogArguments()
        assertEquals(CatalogText.knownCodes.toSet(), want.keys)
        assertEquals(want, CatalogText.arguments)
        assertEquals(
            listOf(
                CatalogTextArgument("agent", CatalogTextArgumentKind.STRING),
                CatalogTextArgument("timeout", CatalogTextArgumentKind.DURATION_MS),
                CatalogTextArgument("error", CatalogTextArgumentKind.STRING),
            ),
            CatalogText.arguments["agent_start_timeout"],
        )
        assertEquals(emptyList(), CatalogText.arguments["plan_error_plan_not_launched"])
        for ((code, args) in CatalogText.arguments) {
            val template = assertNotNull(CatalogText.englishTemplates[code])
            for (arg in args) assertTrue(template.contains("{${arg.name}}"), "$code: ${arg.name} not in $template")
        }
    }
}
