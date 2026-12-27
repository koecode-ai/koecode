// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** When the chat bar's Return sends: the rules of every client. */
class ChatBarRulesTest {
    private fun sends(
        shift: Boolean = false,
        alt: Boolean = false,
        ctrl: Boolean = false,
        meta: Boolean = false,
        composing: Boolean = false,
        onScreen: Boolean = false,
    ) = ChatBarRules.sendsOnReturn(shift, alt, ctrl, meta, composing, onScreen)

    @Test
    fun `a hardware keyboard's Return alone sends`() {
        assertTrue(sends())
    }

    @Test
    fun `Shift or Alt with it breaks the line`() {
        assertFalse(sends(shift = true))
        assertFalse(sends(alt = true))
    }

    @Test
    fun `Ctrl or Meta with it never sends`() {
        assertFalse(sends(ctrl = true))
        assertFalse(sends(meta = true))
    }

    @Test
    fun `a Return that confirms an input method's composition does not send`() {
        assertFalse(sends(composing = true))
    }

    @Test
    fun `the on-screen keyboard's Return breaks the line`() {
        assertFalse(sends(onScreen = true))
    }
}
