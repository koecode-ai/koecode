// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.android.MainActivity
import ai.koecode.android.R
import ai.koecode.android.navigation.AppLink
import ai.koecode.android.navigation.intent
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import android.app.Notification
import android.app.PendingIntent
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat

/**
 * The flags of every PendingIntent of the notifications: immutable (nothing outside the app may change
 * it), and updated in place, so a notification posted again carries the newest intent.
 */
const val PENDING_INTENT_FLAGS = PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT

/**
 * What every notification of the app has: its icon, its [tap], gone once tapped, its time, and its weight:
 * high and a reminder with [attention], default and a status without.
 */
fun notification(context: Context, channel: String, attention: Boolean, tap: PendingIntent): NotificationCompat.Builder =
    NotificationCompat.Builder(context, channel)
        .setSmallIcon(R.drawable.ic_notification)
        .setContentIntent(tap)
        .setAutoCancel(true)
        .setShowWhen(true)
        .setPriority(if (attention) NotificationCompat.PRIORITY_HIGH else NotificationCompat.PRIORITY_DEFAULT)
        .setCategory(if (attention) NotificationCompat.CATEGORY_REMINDER else NotificationCompat.CATEGORY_STATUS)

/**
 * The ongoing notification of a foreground service (the voice's, [ai.koecode.android.voice.voiceNotification]):
 * its icon and [tap], quiet, low and never gone with a tap or a swipe. The caller adds its title, text and
 * buttons.
 */
fun ongoingNotification(context: Context, channel: String, tap: PendingIntent): NotificationCompat.Builder =
    NotificationCompat.Builder(context, channel)
        .setSmallIcon(R.drawable.ic_notification)
        .setContentIntent(tap)
        .setOngoing(true)
        .setOnlyAlertOnce(true)
        .setSilent(true)
        .setShowWhen(false)
        .setPriority(NotificationCompat.PRIORITY_LOW)
        .setCategory(NotificationCompat.CATEGORY_SERVICE)
        .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)

/**
 * A tap that only brings the app up, as it was left (no session asked): the launcher's own intent, so
 * an app already open comes to the front unchanged.
 */
fun openApp(context: Context): PendingIntent {
    val intent = Intent.makeMainActivity(ComponentName(context, MainActivity::class.java))
        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    return PendingIntent.getActivity(context, 0, intent, PENDING_INTENT_FLAGS)
}

/** A notification's tap (or Abrir): the session's chat or page, through its link (MainActivity takes it like any other). */
fun openLink(context: Context, link: AppLink): PendingIntent =
    PendingIntent.getActivity(context, 0, link.intent(context), PENDING_INTENT_FLAGS)

/**
 * Posts [notification] when notifications are allowed; true if it was posted. Not allowed (or the
 * permission withdrawn between the check and the post): nothing is posted, and the refusal is logged with
 * [kind]. The one place that calls `notify`, for the session notifications and the ongoing one alike.
 */
fun NotificationManagerCompat.notifyIfAllowed(
    tag: String?,
    id: Int,
    notification: Notification,
    logger: ConnectionLogger,
    kind: String,
): Boolean {
    if (!areNotificationsEnabled()) return false
    return try {
        @Suppress("MissingPermission") // checked just above: notifications are enabled
        notify(tag, id, notification)
        true
    } catch (e: SecurityException) {
        logger.log("notification_not_allowed", "kind" to kind, "error" to e.javaClass.simpleName)
        false
    }
}
