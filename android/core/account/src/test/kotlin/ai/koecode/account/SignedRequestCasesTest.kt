// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import ai.koecode.account.testing.SoftwareInstallationKey
import java.security.KeyFactory
import java.security.Signature
import java.security.spec.X509EncodedKeySpec
import java.util.Base64
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long

/** The string an installation key signs is the one of every row of `assets/pro/request-cases.json` (contract point 3). */
class SignedRequestCasesTest {
    private val table = Json.parseToJsonElement(proCases("request-cases.json").readText()).jsonObject

    @Test
    fun everyCaseSignsTheTablesString() {
        val identity = table.getValue("identity").jsonObject
        val spki = Base64.getDecoder().decode(identity.getValue("spki").jsonPrimitive.content)
        assertEquals(identity.getValue("fingerprint").jsonPrimitive.content, sha256(spki).toHex())
        val cases = table.getValue("cases").jsonArray.map { it.jsonObject }
        assertTrue(cases.isNotEmpty())
        for (case in cases) {
            fun text(name: String) = case.getValue(name).jsonPrimitive.content
            val signed = SignedRequest.stringToSign(
                text("audience"), text("method"), text("path_query"), text("body").toByteArray(), case.getValue("timestamp").jsonPrimitive.long,
                text("nonce"), identity.getValue("fingerprint").jsonPrimitive.content,
            )
            assertEquals(text("string_to_sign"), String(signed), text("name"))
            assertEquals(text("string_to_sign_sha256"), sha256(signed).toHex(), text("name"))
        }
    }

    @Test
    fun theHeadersCarryAVerifiableSignature() {
        val key = SoftwareInstallationKey()
        val headers = SignedRequest.headers(key, "billing.test", "POST", "/v1/app/account", ByteArray(0), 1_795_000_000)
        assertEquals(listOf("KoeCode-Identity", "KoeCode-Timestamp", "KoeCode-Nonce", "KoeCode-Signature"), headers.keys.toList())
        assertEquals(22, headers.getValue("KoeCode-Nonce").length)
        val public = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(Base64.getDecoder().decode(headers.getValue("KoeCode-Identity"))))
        val message = SignedRequest.stringToSign("billing.test", "POST", "/v1/app/account", ByteArray(0), 1_795_000_000, headers.getValue("KoeCode-Nonce"), key.fingerprint)
        val ok = Signature.getInstance("SHA256withECDSA").run {
            initVerify(public)
            update(message)
            verify(Base64.getDecoder().decode(headers.getValue("KoeCode-Signature")))
        }
        assertTrue(ok)
    }
}
