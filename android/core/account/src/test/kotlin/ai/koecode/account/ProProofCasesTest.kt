// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import kotlinx.serialization.json.longOrNull

/**
 * The rule for «has Pro» is the shared table `assets/pro/proof-cases.json`, read where it is: every proof gets the
 * table's verdict and reason, and every row of the app's states its state (contract points 1 and 2).
 */
class ProProofCasesTest {
    private val table = Json.parseToJsonElement(proCases("proof-cases.json").readText()).jsonObject

    @Test
    fun theConstantsAreTheTables() {
        assertEquals(table.getValue("skew_seconds").jsonPrimitive.long, ProProof.SKEW)
        assertEquals(table.getValue("pro_kind").jsonPrimitive.content, ProProof.PRO_KIND)
        assertEquals(listOf(ProProof.MULTI_ENGINE, ProProof.PUSH), table.getValue("features").jsonArray.map { it.jsonPrimitive.content })
        assertEquals(ProProof.TEST_ONLY_KEY_ID, ProProof.PinnedKey.parse(table.getValue("test_only_key").jsonPrimitive.content)?.kid)
        assertEquals(table.getValue("reasons").jsonArray.map { it.jsonPrimitive.content }.toSet(), ProProof.Reason.entries.map { it.code }.toSet())
        assertEquals(table.getValue("state_names").jsonArray.map { it.jsonPrimitive.content }.toSet(), ProState.entries.map { it.code }.toSet())
    }

    @Test
    fun everyProofGetsTheTablesVerdict() {
        val rows = table.getValue("proofs").jsonArray.map { it.jsonObject }
        assertTrue(rows.isNotEmpty())
        for (row in rows) {
            val checked = ProProof.check(
                envelope = row.text("envelope"),
                installation = row.text("installation"),
                keys = row.getValue("keys").jsonArray.mapNotNull { ProProof.PinnedKey.parse(it.jsonPrimitive.content) },
                allowTestKey = row.getValue("allow_test_key").jsonPrimitive.boolean,
                now = row.getValue("now").jsonPrimitive.long,
                feature = row.text("feature"),
            )
            val name = row.text("name")
            assertEquals(row.text("verdict"), checked.verdict.name, name)
            val reason = row["reason"]?.jsonPrimitive?.takeIf { it.isString }?.content
            assertEquals(reason, (checked.verdict as? ProProof.Verdict.Invalid)?.reason?.code, name)
        }
    }

    @Test
    fun everyStateRowGetsItsState() {
        for (row in table.getValue("states").jsonArray.map { it.jsonObject }) {
            val proof = when (row.text("proof")) {
                "valid" -> ProProof.Verdict.Valid
                "expired" -> ProProof.Verdict.Expired
                "invalid" -> ProProof.Verdict.Invalid(ProProof.Reason.Malformed)
                else -> null
            }
            val inputs = ProState.Inputs(
                signedIn = row.getValue("signed_in").jsonPrimitive.boolean,
                proof = proof,
                reached = row.getValue("reached").jsonPrimitive.boolean,
                serverTime = row["server_time"]?.jsonPrimitive?.longOrNull ?: 0,
                now = row.getValue("now").jsonPrimitive.long,
            )
            assertEquals(row.text("state"), ProState.of(inputs).code, row.text("name"))
        }
    }

    private fun JsonObject.text(name: String) = getValue(name).jsonPrimitive.content
}

/** A file of `assets/pro`, where it is (`koecode.proCases`, set by Gradle). */
fun proCases(name: String): File = File(System.getProperty("koecode.proCases") ?: "../../../assets/pro", name)
