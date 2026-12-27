// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import javax.naming.ldap.LdapName
import org.junit.Assert.assertEquals
import org.junit.Test

class IdentitySubjectTest {
    private fun commonName(deviceName: String): String =
        LdapName(IdentitySubject.of(deviceName).name).rdns.single { it.type == "CN" }.value as String

    @Test
    fun plainName() {
        assertEquals("KoeCode-Pixel 9", commonName("Pixel 9"))
    }

    @Test
    fun specialCharactersStayInOneCommonName() {
        assertEquals("KoeCode-Zoë's Pixel, \"9\" + <x>=y; \\z", commonName("Zoë's Pixel, \"9\" + <x>=y; \\z"))
    }

    @Test
    fun blankNameAndTrailingSpaces() {
        assertEquals("KoeCode-Android", commonName("   "))
        assertEquals("KoeCode-Pixel", commonName(" Pixel  "))
    }

    @Test
    fun longNamesAreCutToSixtyFourCharacters() {
        assertEquals(64, commonName("x".repeat(100)).length)
    }
}
