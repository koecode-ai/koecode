// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import android.Manifest
import android.annotation.SuppressLint
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch

/** The notifications permission as the app sees it, with what a button about it does. */
enum class NotificationPermissionState {
    /** Notifications are allowed. */
    Granted,

    /** Android 13+, never asked by the app: the button asks Android. */
    NotAsked,

    /** Denied, or blocked in Android's settings (always so on Android 12, which never asks): the button opens them. */
    Denied,
    ;

    companion object {
        /** The first Android that asks the user for notifications (13, Tiramisu). */
        private const val FIRST_SDK = 33

        /** [enabled]: Android lets the app post notifications now; [askedBefore]: the app asked once already. */
        fun of(sdk: Int, enabled: Boolean, askedBefore: Boolean): NotificationPermissionState = when {
            enabled -> Granted
            sdk >= FIRST_SDK && !askedBefore -> NotAsked
            else -> Denied
        }
    }
}

/**
 * The one owner of the notifications permission: whether Android lets the app post, and whether the app asked. Android
 * tells nobody when the user changes it, so [refresh] reads it again after its dialog, on each return to the app and
 * before each use; [allowed] then tells whoever depends on it (the push channel, the alerts in force).
 */
class NotificationPermission(
    /** Whether Android lets the app post notifications now. */
    private val enabled: () -> Boolean,
    /** The app asked Android once already, whatever the answer. */
    asked: Flow<Boolean>,
    private val setAsked: suspend () -> Unit,
    sdk: Int = Build.VERSION.SDK_INT,
) {
    private val _allowed = MutableStateFlow(enabled())

    /** Whether Android let the app post notifications when it was last read. */
    val allowed: StateFlow<Boolean> = _allowed.asStateFlow()

    val state: Flow<NotificationPermissionState> =
        combine(allowed, asked) { allowed, asked -> NotificationPermissionState.of(sdk, allowed, asked) }.distinctUntilChanged()

    /** Reads it again, for [allowed], and returns it. */
    fun refresh(): Boolean = enabled().also { _allowed.value = it }

    /** Whether Android is to be asked now; from here on it counts as asked, so it never is a second time. */
    suspend fun claimRequest(): Boolean {
        refresh()
        if (state.first() != NotificationPermissionState.NotAsked) return false
        setAsked()
        return true
    }
}

/** Asks Android for the notifications permission, the one time the app may ([NotificationPermission.claimRequest]). */
@Stable
class NotificationPermissionRequest internal constructor(private val onRequest: () -> Unit) {
    fun request() = onRequest()
}

/** The request of a screen; [onResult] runs once Android answers, or at once when there is nothing to ask. */
@SuppressLint("InlinedApi") // Asked only where Android asks for it.
@Composable
fun rememberNotificationPermissionRequest(permission: NotificationPermission, onResult: () -> Unit = {}): NotificationPermissionRequest {
    val scope = rememberCoroutineScope()
    val finish by rememberUpdatedState(onResult)
    // Android's answer is the user's: a «no» is respected (the notifier checks before every post).
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        permission.refresh()
        finish()
    }
    return remember(permission) {
        NotificationPermissionRequest {
            scope.launch { if (permission.claimRequest()) launcher.launch(Manifest.permission.POST_NOTIFICATIONS) else finish() }
        }
    }
}
