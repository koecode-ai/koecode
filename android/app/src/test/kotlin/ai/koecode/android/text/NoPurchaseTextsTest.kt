// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.text

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/**
 * Google Play's payments policy, and the decision that no mobile app buys: the
 * Android app shows nothing that leads to paying. No text it packages in values/ or values-es/ (the table generated
 * from assets/texts, with its strings and each form of its plurals), nor any phrase the voice says, holds a price (any
 * amount with a currency or a period, and those KoeCode has used: 3.99, 34.99, 4.99 and 39.99, with any separator), a
 * trial, buying or subscribing («Get Pro», «Manage subscription», checkout, the portal),
 * or a web address that could sell (any address on KoeCode's domains, Stripe's, or a link carrying an activation code).
 *
 * One text may name one address: [DOWNLOAD_TEXT], on the pairing screen, says where to download KoeCode for the
 * computer, without which the app does nothing. It is about installing, not paying, and it is plain text: nothing on
 * that screen opens the web (FirstRunUiTest). Only the bare «koecode.ai» passes, only there, and the rest of that text
 * is checked like any other.
 */
class NoPurchaseTextsTest {

    @Test
    fun noTextHoldsAPriceOrASellingAddress() {
        val problems = AppTexts.FOLDERS.flatMap { folder ->
            AppTexts.texts(folder).mapNotNull { (name, text) -> purchaseHint(name, text)?.let { "$folder/$name: «$it» in «$text»" } }
        } + AppTexts.spoken().mapNotNull { (name, text) -> purchaseHint(text)?.let { "spoken.json/$name: «$it» in «$text»" } }
        if (problems.isNotEmpty()) {
            fail("Texts that lead to paying (Google Play's payments policy):\n" + problems.joinToString("\n") { "  $it" })
        }
    }

    @Test
    fun itReadsTheGeneratedTableWithItsPlurals() {
        AppTexts.FOLDERS.forEach { folder ->
            val names = AppTexts.texts(folder).map { it.first }
            assertTrue("$folder: no text of the generated table (${AppTexts.files(folder)})", "app_name" in names)
            assertTrue("$folder: no form of a plural (${AppTexts.files(folder)})", "processes_running[other]" in names)
        }
        assertTrue("no spoken phrase", AppTexts.spoken().any { it.first == "es/spoken_speak_now" })
    }

    @Test
    fun theCheckCatchesEveryPriceFormatAndTheAddresses() {
        listOf(
            "3,99 €", "3.99", "€3.99/month", "3'99", "3 , 99", "34,99 €", "34.99 EUR", "4,99", "\$39.99 a year",
            "https://koecode.ai/pro?code=ABCDE", "koecode.ai/pro", "Go to billing.koecode.ai", "www.koecode.com",
            "https://checkout.stripe.com/c/pay/x", "https://example.com/activate?code=ABCDEFGHJK",
            "12 € al mes", "\$5 per month", "9,50 EUR", "USD 2", "/month", "/year", "al año",
            "Start your free trial", "14-day trial", "Prueba gratis", "14 días de prueba", "periodo de prueba",
            "Get Pro", "Consigue Pro", "Hazte Pro", "Buy Pro", "Comprar", "Compra Pro", "Upgrade to Pro", "Purchase",
            "Subscribe", "Suscríbete", "Manage subscription", "Gestionar la suscripción", "Open the checkout", "Customer portal",
        ).forEach { assertTrue("should be caught: $it", purchaseHint(it) != null) }
    }

    @Test
    fun theCheckLeavesOrdinaryTextsAlone() {
        listOf(
            "http://localhost:4200 (optional)", "Version 13.99.1", "Session 3 of 99", "399 tokens", "Limit 5h: 34%",
            "Quedan 3 días", "Several engines at once",
            // The agent's subscription usage, and checking things.
            "Subscription usage", "Uso de la suscripción", "Comprobado ahora mismo", "Resets in 2 h · 5h",
            // The account, entering one that exists.
            "Sign in to an account with Pro", "Pro · renews on 3 Jan 2027", "Pro · se renueva el 3 ene 2027", "Prueba la voz",
        ).forEach { assertFalse("should not be caught: $it", purchaseHint(it) != null) }
    }

    @Test
    fun onlyTheDownloadTextNamesTheBareAddress() {
        val download = AppTexts.FOLDERS.map { folder -> AppTexts.texts(folder).single { it.first == DOWNLOAD_TEXT }.second }
        download.forEach { text ->
            assertTrue("$DOWNLOAD_TEXT names the address: «$text»", "koecode.ai" in text)
            assertFalse("should not be caught: $text", purchaseHint(DOWNLOAD_TEXT, text) != null)
            assertTrue("should be caught in another text: $text", purchaseHint("welcome_connect_install", text) != null)
        }
        listOf(
            "koecode.ai/", "koecode.ai/pro", "koecode.ai?from=app", "koecode.ai#pro", "koecode.ai:443", "https://koecode.ai",
            "billing.koecode.ai", "koecode.ai.example.com", "koecode.com", "koecode.ai or koecode.ai/pro",
            "koecode.ai, 3,99 €", "Get Pro at koecode.ai", "Compra Pro en koecode.ai",
        ).forEach { assertTrue("should be caught in $DOWNLOAD_TEXT: $it", purchaseHint(DOWNLOAD_TEXT, it) != null) }
    }

    private companion object {
        /** The only text that may name [DOWNLOAD_ADDRESS]. */
        const val DOWNLOAD_TEXT = "welcome_connect_download"

        /** «koecode.ai» alone: no scheme, subdomain, longer domain, port, path, query nor fragment. */
        val DOWNLOAD_ADDRESS = Regex("""(?<![\w./@-])koecode\.ai(?![\w/?#:@-]|\.\w)""")

        /** The prices, whole numbers not glued to other digits, with any separator between euros and cents. */
        val PRICE = Regex("""(?<![\d.,])(3|4|34|39)\s*[.,'’]\s*99(?!\d)""")

        /** KoeCode's web domains, Stripe's and an activation code passed in a link. */
        val PRO_ADDRESS = Regex("""koecode\.(ai|com|app|dev|io|net|org)\b|stripe\.com|[?&]code=""", RegexOption.IGNORE_CASE)

        /** Any amount with a currency, or a period of billing. */
        val AMOUNT = Regex(
            """[€$£]\s*\d|\d\s*(€|\$|£|eur\b|usd\b|gbp\b)|\b(eur|usd|gbp)\s*\d|/\s*(month|year|mes|año)\b|""" +
                """\b(per|a)\s+(month|year)\b|\bal\s+(mes|año)\b|\bmonthly\b|\byearly\b|\bmensual\b|\banual\b""",
            RegexOption.IGNORE_CASE,
        )

        /** A trial, buying, subscribing, or the pages of paying. */
        val BUYING = Regex(
            """\btrial\b|prueba\s+gratis|\bd[ií]as\s+de\s+prueba|periodo\s+de\s+prueba|\bget\s+pro\b|\bconsigue\s+pro\b|""" +
                """\bhazte\s+pro\b|\bbuy\b|\bpurchase|\bcompr(a|ar|as|e)\b|\bupgrade\b|\bsubscribe\b|\bsuscr[ií]b\w*|""" +
                """manage\s+(your\s+|the\s+)?subscription|gestionar\s+(la\s+|tu\s+)?suscripción|\bcheckout\b|\bportal\b""",
            RegexOption.IGNORE_CASE,
        )

        /** The format markers of a resource (`%1$s`, `%2$d`), which are no amount. */
        val MARKER = Regex("""%\d+\$[-#+ 0,(]*\d*(\.\d+)?[a-zA-Z]""")

        /** [purchaseHint] of the resource [name], with the address its text may hold set aside. */
        fun purchaseHint(name: String, text: String): String? =
            purchaseHint(if (name == DOWNLOAD_TEXT) DOWNLOAD_ADDRESS.replace(text, "") else text)

        fun purchaseHint(text: String): String? {
            val plain = MARKER.replace(text, "")
            if (plain == "On trial") return null // Existing plan status, never an offer.
            return (PRICE.find(plain) ?: PRO_ADDRESS.find(plain) ?: AMOUNT.find(plain) ?: BUYING.find(plain))?.value
        }
    }
}
