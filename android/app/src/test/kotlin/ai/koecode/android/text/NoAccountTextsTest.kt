// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.text

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/**
 * The phone enters an account that exists and nothing more: its texts may sign
 * in with an address and a code, show the account and sign out, but no app text of values/ or values-es/, nor any
 * phrase the voice says, invites to open or create an account, lists the account's devices to remove one, or signs an
 * engine in or out. The engine's texts are out of its reach: the build generates them from assets/texts, which holds a
 * text for every code.
 */
class NoAccountTextsTest {

    @Test
    fun noAppTextOpensAnAccountOrFreesADevice() {
        val problems = AppTexts.FOLDERS.flatMap { folder ->
            AppTexts.texts(folder)
                .mapNotNull { (name, text) -> accountHint(text)?.let { "$folder/$name: «$it» in «$text»" } }
        } + AppTexts.spoken().mapNotNull { (name, text) -> accountHint(text)?.let { "spoken.json/$name: «$it» in «$text»" } }
        if (problems.isNotEmpty()) {
            fail("Texts that open an account or manage its devices, which the phone never shows:\n" + problems.joinToString("\n") { "  $it" })
        }
    }

    @Test
    fun theCheckCatchesTheseTextsInBothLanguages() {
        listOf(
            "Create an account", "Sign up", "Sign up for Pro", "Open an account", "New account",
            "Crea una cuenta", "Crear cuenta", "Regístrate", "Abrir una cuenta", "Nueva cuenta",
            "Remove this device", "Devices of the account", "Quitar este dispositivo", "Dispositivos de la cuenta",
            "Sign out on this engine", "Add another engine to your account", "Cerrar sesión en este motor",
            "Añadir otro motor a tu cuenta",
        ).forEach { assertTrue("should be caught: $it", accountHint(it) != null) }
    }

    @Test
    fun theCheckLeavesSigningInAndTheAppsOwnTextsAlone() {
        listOf(
            // Settings › Account: entering an account that exists.
            "Sign in to an account with Pro", "Inicia sesión en una cuenta con Pro", "Email address", "Correo electrónico",
            "We sent a 6-digit code to ana@example.com.", "Sign out everywhere", "Cerrar sesión en todas partes",
            "This account is signed in on as many apps as it allows. Sign out of one, or free one from KoeCode on a Mac or computer, then send another code.",
            // The agent's subscription and its own sign-in on the engine's computer.
            "Account", "Cuenta", "Not signed in", "Sin sesión iniciada",
            "%1\$s is not signed in. Sign in with its own command on the engine's computer, then choose it again.",
            // Pairing and the engines.
            "Add an engine", "Show another engine", "Ver otro motor", "Pair an engine to get started",
            // Pro on this phone: another engine of its own, once it entered an account with Pro (a common text).
            "To add another engine, sign in to an account with Pro in Settings › Account, or remove the engine you have first.",
            "Para añadir otro motor, inicia sesión con una cuenta con Pro en Ajustes › Cuenta.",
        ).forEach { assertFalse("should not be caught: $it", accountHint(it) != null) }
    }

    private companion object {
        /** Opening an account: the phone only enters one that exists. */
        val OPEN_ACCOUNT = Regex(
            """\b(create|open)\s+(an?\s+|your\s+)?account|\bsign[\s-]*up\b|\bnew\s+account|\bregístr\w*|""" +
                """\b(crea|crear|abre|abrir)\s+(una\s+|tu\s+)?cuenta|\bnueva\s+cuenta""",
            RegexOption.IGNORE_CASE,
        )

        /** The account's device list with «Remove»: only a computer frees an installation. */
        val DEVICE_LIST = Regex(
            """\bremove\s+(this\s+)?device|\bdevices\s+of\s+the\s+account|\bquitar\s+(este\s+)?dispositivo|\bdispositivos\s+de\s+la\s+cuenta""",
            RegexOption.IGNORE_CASE,
        )

        /** Signing an engine in or out: an engine never signs in to an account. */
        val ENGINE_SIGN_IN = Regex(
            """\b(sign|log)(ed|ing)?[\s-]*(in|out)\s+(on|to|of|from|in)\s+(this|that|the|an?|each|every)\s+engine""" +
                """|\b(inici\w*|cerr\w*|cierr\w*)\s+(la\s+)?sesión\s+(en|de)\s+(este|ese|el|un|cada)\s+motor""",
            RegexOption.IGNORE_CASE,
        )

        /**
         * The account's engine list: adding one more engine to it. Pairing another engine with this phone is not it:
         * with Pro, the phone has several (pairing_error_several_engines_pro_phone says how).
         */
        val ANOTHER_ENGINE = Regex(
            """\badd\s+another\s+engine\s+to\s+(the|your|this|an?)\s+account|\bañad\w*\s+otro\s+motor\s+a\s+(la|tu|esta|una)\s+cuenta""",
            RegexOption.IGNORE_CASE,
        )

        fun accountHint(text: String): String? =
            listOf(OPEN_ACCOUNT, DEVICE_LIST, ENGINE_SIGN_IN, ANOTHER_ENGINE).firstNotNullOfOrNull { it.find(text) }?.value
    }
}
