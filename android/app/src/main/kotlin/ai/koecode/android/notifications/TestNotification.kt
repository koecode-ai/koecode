// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.android.R
import android.content.Context
import android.content.Intent
import android.provider.Settings
import androidx.core.app.NotificationManagerCompat

/**
 * «Enviar una notificación de prueba» (Settings › Notificaciones): a local notification on the attention
 * channel, with its channel sound, posted whether or not the engines are connected. False when Android does
 * not allow notifications (the caller then leads the user to allow them).
 */
fun postTestNotification(context: Context): Boolean {
    val manager = NotificationManagerCompat.from(context)
    if (!manager.areNotificationsEnabled() ||
        manager.getNotificationChannel(NotificationChannels.ATTENTION)?.importance == NotificationManagerCompat.IMPORTANCE_NONE
    ) return false
    val notification = notification(context, NotificationChannels.ATTENTION, attention = true, tap = openApp(context))
        .setContentTitle(context.getString(R.string.app_name))
        .setContentText(context.getString(R.string.notifications_test_text))
        .build()
    return try {
        @Suppress("MissingPermission") // checked just above: notifications are enabled
        manager.notify(TEST_TAG, TEST_ID, notification)
        true
    } catch (_: SecurityException) {
        false
    }
}

/** The app's notification page of Android's settings (where a denied permission is given back). */
fun notificationSettingsIntent(context: Context): Intent =
    Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
        .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)

/** Android owns each channel’s sound once it has been created. */
fun channelSettingsIntent(context: Context, channel: String): Intent =
    Intent(Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS)
        .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
        .putExtra(Settings.EXTRA_CHANNEL_ID, channel)

private const val TEST_TAG = "test"
private const val TEST_ID = 1
