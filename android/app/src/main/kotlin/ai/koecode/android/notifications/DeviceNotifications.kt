// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.android.R
import ai.koecode.android.device.DeviceNotices
import ai.koecode.android.device.browserIntent
import ai.koecode.android.navigation.AppLink
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import android.app.PendingIntent
import android.content.Context
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import java.util.concurrent.atomic.AtomicInteger

/**
 * What the engine's device calls ask to open ([ai.koecode.android.device.DeviceRpcs]) while Android does not let the
 * app open it from the background (a session, a link, a page), as a notification that opens it with a tap. It decides
 * no alert. Without the notifications permission nothing is posted, and the call is answered all the same.
 */
class DeviceNotifications(
    private val context: Context,
    private val logger: ConnectionLogger,
) : DeviceNotices {
    private val manager = NotificationManagerCompat.from(context)

    /** Each link is its own, as the iPhone's (one id each). */
    private val ids = AtomicInteger(FIRST_ID)

    override fun sessionAsked(link: AppLink.Session, sessionName: String?) {
        val name = sessionName?.takeIf { it.isNotBlank() } ?: context.getString(R.string.device_session_asked_unnamed)
        val builder = base(NotificationChannels.ATTENTION, attention = true, tap = openLink(context, link))
            .setContentTitle(context.getString(R.string.device_session_asked_title, name))
            .setContentText(context.getString(R.string.device_session_asked_text_tap))
        // One per session: asked again, it is the same.
        post("$TAG/session/${link.engineId}/${link.sessionId}", SESSION_ID, builder, "session_asked")
    }

    override fun urlAsked(url: String) {
        val builder = base(NotificationChannels.ATTENTION, attention = true, tap = PendingIntent.getActivity(context, 0, browserIntent(url), PENDING_INTENT_FLAGS))
            .setContentTitle(context.getString(R.string.device_url_asked_title))
            .setContentText(url)
        post(TAG, ids.incrementAndGet(), builder, "url_asked")
    }

    override fun pageOpened(link: AppLink.Web, pageName: String) {
        val builder = base(NotificationChannels.ATTENTION, attention = true, tap = openLink(context, link))
            .setContentTitle(context.getString(R.string.device_page_opened_title, pageName))
            .setContentText(context.getString(R.string.device_page_opened_text))
        // One per session: the newest page replaces the one before.
        post("$TAG/web/${link.engineId}/${link.sessionId}", SESSION_ID, builder, "page_opened")
    }

    private fun base(channel: String, attention: Boolean, tap: PendingIntent): NotificationCompat.Builder =
        notification(context, channel, attention, tap)

    private fun post(tag: String, id: Int, builder: NotificationCompat.Builder, what: String) {
        if (manager.notifyIfAllowed(tag, id, builder.build(), logger, KIND)) {
            logger.log("notification_posted", "kind" to KIND, "what" to what)
        }
    }

    private companion object {
        const val TAG = "device"
        const val KIND = "Device"
        const val SESSION_ID = 1
        const val FIRST_ID = 1_000
    }
}
