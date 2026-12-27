// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.state.SessionRef
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class VisibleSessionTest {

    private val ref = SessionRef("e1", "s1")

    @Test
    fun hidingAnotherSessionKeepsTheOneOnScreen() {
        val visible = VisibleSession()
        visible.show(ref)
        visible.show(SessionRef("e1", "s2"))
        visible.hide(ref)
        assertEquals(SessionRef("e1", "s2"), visible.ref.value)
        visible.hide(SessionRef("e1", "s2"))
        assertNull(visible.ref.value)
    }
}
