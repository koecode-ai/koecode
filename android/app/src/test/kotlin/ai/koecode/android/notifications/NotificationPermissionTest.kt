// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The notifications permission: when Android is asked, and how a change of it reaches the app. */
class NotificationPermissionTest {
    private var enabled = false
    private val asked = MutableStateFlow(false)

    private fun permission(sdk: Int) = NotificationPermission({ enabled }, asked, { asked.value = true }, sdk)

    @Test
    fun `Android is asked once, whatever the answer`() = runTest {
        val permission = permission(sdk = 33)
        assertEquals(NotificationPermissionState.NotAsked, permission.state.first())
        assertTrue(permission.claimRequest())
        assertEquals(NotificationPermissionState.Denied, permission.state.first())
        assertFalse(permission.claimRequest())
    }

    @Test
    fun `Android is not asked before 13 nor when notifications are allowed`() = runTest {
        assertFalse(permission(sdk = 32).claimRequest())
        val permission = permission(sdk = 33)
        // Allowed in Android's settings since it was last read.
        enabled = true
        assertFalse(permission.claimRequest())
        assertFalse(asked.value)
    }

    @Test
    fun `what the user changes is told once it is read again`() = runTest {
        val permission = permission(sdk = 33)
        enabled = true
        assertFalse(permission.allowed.value)
        assertTrue(permission.refresh())
        assertTrue(permission.allowed.value)
        assertEquals(NotificationPermissionState.Granted, permission.state.first())
    }
}
