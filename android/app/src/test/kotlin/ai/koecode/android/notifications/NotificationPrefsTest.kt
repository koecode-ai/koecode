// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.android.settings.AppSettings
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import java.io.File
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

@OptIn(ExperimentalCoroutinesApi::class)
class NotificationPrefsTest {

    @get:Rule
    val folder = TemporaryFolder()

    @Test
    fun permissionStates() {
        // Allowed, on any Android.
        assertEquals(NotificationPermissionState.Granted, NotificationPermissionState.of(33, enabled = true, askedBefore = false))
        assertEquals(NotificationPermissionState.Granted, NotificationPermissionState.of(31, enabled = true, askedBefore = false))
        // Android 13+, never asked: the button asks.
        assertEquals(NotificationPermissionState.NotAsked, NotificationPermissionState.of(33, enabled = false, askedBefore = false))
        // Asked and refused: the button opens Android's settings.
        assertEquals(NotificationPermissionState.Denied, NotificationPermissionState.of(33, enabled = false, askedBefore = true))
        // Android 12 never asks: blocked in its settings.
        assertEquals(NotificationPermissionState.Denied, NotificationPermissionState.of(32, enabled = false, askedBefore = false))
    }

    @Test
    fun retiredVoiceSettingIsDeletedAtStart() = runTest(UnconfinedTestDispatcher()) {
        val store = PreferenceDataStoreFactory.create(scope = backgroundScope, produceFile = { File(folder.root, "retired.preferences_pb") })
        store.edit { it[booleanPreferencesKey("voice_auto_activate")] = true }
        AppSettings(store).dropRetired()
        val left = store.data.first().asMap().keys.map { it.name }
        assertTrue(left.isEmpty())
    }
}
