// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.connection.identity.IdentityDefaults
import javax.security.auth.x500.X500Principal

/** The subject of the client certificate: `CN=KoeCode-<device name>`, whatever the name holds. */
object IdentitySubject {
    /** Longest name kept: the X.509 upper bound for a CN is 64 characters. */
    private const val MAX_COMMON_NAME = 64

    fun of(deviceName: String): X500Principal {
        val name = deviceName.trim().ifEmpty { "Android" }
        val commonName = IdentityDefaults.commonName(name).take(MAX_COMMON_NAME).trimEnd()
        return X500Principal("CN=${escape(commonName)}")
    }

    /** RFC 2253 escaping, so a name with `,`, `+`, `=`, quotes… stays one CN. */
    internal fun escape(value: String): String = buildString {
        value.forEachIndexed { i, c ->
            val special = c in ",+\"\\<>;=" || (i == 0 && (c == '#' || c == ' ')) || (i == value.lastIndex && c == ' ')
            if (special) append('\\')
            append(c)
        }
    }
}
