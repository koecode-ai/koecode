// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import android.content.Context
import com.google.android.gms.tasks.Task
import com.google.android.play.core.appupdate.AppUpdateInfo
import com.google.android.play.core.appupdate.AppUpdateManagerFactory
import com.google.android.play.core.install.model.UpdateAvailability
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

internal class StoreUpdate(private val context: Context, private val scope: CoroutineScope) {
    private val preferences by lazy { context.getSharedPreferences("storeUpdate", Context.MODE_PRIVATE) }
    private val candidate = MutableStateFlow<Int?>(null)
    val pending = candidate.asStateFlow()

    fun check() {
        scope.launch {
            val now = System.currentTimeMillis()
            synchronized(this@StoreUpdate) {
                if (!due(now, preferences.getLong("attempt", 0))) return@launch
                preferences.edit().putLong("attempt", now).apply()
                candidate.value = null
            }
            // Play may be missing, or the install may not belong to this Play account.
            try {
                AppUpdateManagerFactory.create(context).appUpdateInfo.addOnCompleteListener { result ->
                    if (preferences.getLong("attempt", 0) == now) {
                        candidate.value = offeredVersion(
                            result,
                            BuildConfig.VERSION_CODE,
                            preferences.getInt("acknowledged", 0),
                        )
                    }
                }
            } catch (_: RuntimeException) {
                // A later foreground entry can try again.
            }
        }
    }

    fun acknowledge(version: Int) {
        if (candidate.compareAndSet(version, null)) {
            preferences.edit().putInt("acknowledged", version).apply()
        }
    }

    companion object {
        fun due(now: Long, last: Long) = now - last >= 86_400_000L

        fun offeredVersion(result: Task<AppUpdateInfo>, installed: Int, acknowledged: Int): Int? {
            if (!result.isSuccessful) return null
            val info = result.result
            return newerVersion(info.updateAvailability(), info.availableVersionCode(), installed, acknowledged)
        }

        fun newerVersion(status: Int, available: Int, installed: Int, acknowledged: Int): Int? =
            available.takeIf { status == UpdateAvailability.UPDATE_AVAILABLE && it > installed && it > acknowledged }
    }
}
