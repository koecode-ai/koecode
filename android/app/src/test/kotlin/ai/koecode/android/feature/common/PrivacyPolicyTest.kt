// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import org.junit.Assert.assertEquals
import org.junit.Test

class PrivacyPolicyTest {
    @Test
    fun usesEnglishOutsideSpanish() {
        for ((language, page) in listOf("es" to "privacy-es", "en" to "privacy-en", "fr" to "privacy-en")) {
            assertEquals("https://koecode.ai/$page", privacyPolicyUrl(language))
        }
    }
}
