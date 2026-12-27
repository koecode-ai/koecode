// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.terminal

import android.os.Build
import org.junit.Assert.assertEquals
import org.junit.Test

class TerminalCopyTest {
    @Test
    fun `a terminal on screen copies, and says so only where the system does not`() {
        assertEquals(TerminalCopy.CopiedWithNotice, TerminalCopy.of("text", focused = true, sdk = Build.VERSION_CODES.S))
        assertEquals(TerminalCopy.CopiedWithNotice, TerminalCopy.of("text", focused = true, sdk = Build.VERSION_CODES.S_V2))
        assertEquals(TerminalCopy.Copied, TerminalCopy.of("text", focused = true, sdk = Build.VERSION_CODES.TIRAMISU))
    }

    @Test
    fun `a terminal without the focus, or nothing to copy, leaves the clipboard alone`() {
        assertEquals(TerminalCopy.Refused, TerminalCopy.of("text", focused = false, sdk = Build.VERSION_CODES.TIRAMISU))
        assertEquals(TerminalCopy.Refused, TerminalCopy.of("", focused = true, sdk = Build.VERSION_CODES.TIRAMISU))
        assertEquals(TerminalCopy.Refused, TerminalCopy.of(null, focused = true, sdk = Build.VERSION_CODES.S))
    }
}
