// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import com.google.android.gms.tasks.Tasks
import com.google.android.play.core.install.model.UpdateAvailability
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException

class StoreUpdateTest {
    @Test
    fun onlyAvailableNewerCodesAreShown() {
        val available = UpdateAvailability.UPDATE_AVAILABLE
        assertEquals(10, StoreUpdate.newerVersion(available, 10, 9, 0))
        for (code in listOf(9, 8, -1)) assertNull(StoreUpdate.newerVersion(available, code, 9, 0))
        for (status in listOf(UpdateAvailability.UNKNOWN, UpdateAvailability.UPDATE_NOT_AVAILABLE, 999)) {
            assertNull(StoreUpdate.newerVersion(status, 10, 9, 0))
        }
    }

    @Test
    fun onlyAnAcknowledgedVersionStopsBeingOffered() {
        val available = UpdateAvailability.UPDATE_AVAILABLE
        assertEquals(10, StoreUpdate.newerVersion(available, 10, installed = 8, acknowledged = 9))
        assertNull(StoreUpdate.newerVersion(available, 10, installed = 8, acknowledged = 10))
        assertEquals(11, StoreUpdate.newerVersion(available, 11, installed = 8, acknowledged = 10))
    }

    @Test
    fun offlinePlayRequestIsSilent() {
        assertNull(StoreUpdate.offeredVersion(Tasks.forException(IOException()), 9, 0))
    }

    @Test
    fun attemptsAreAtLeastOneDayApart() {
        assertFalse(StoreUpdate.due(86_400_000, 1))
        assertTrue(StoreUpdate.due(86_400_001, 1))
    }
}
