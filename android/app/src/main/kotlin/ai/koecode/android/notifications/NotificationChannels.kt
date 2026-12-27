// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.android.R
import android.content.Context
import android.media.AudioAttributes
import android.net.Uri
import androidx.core.app.NotificationChannelCompat
import androidx.core.app.NotificationManagerCompat

/**
 * The app's notification channels, with localized titles. Created (and
 * renamed, when the language changes) at every start of the process: creating an existing channel only
 * updates its name and description, never the importance the user chose.
 */
object NotificationChannels {
    /**
     * Waiting alerts: the engine's alerts of family `needs_you` (a permission, a question, a block, a plan that needs the
     * user) and Koe's escalations. High: heads-up, with its actions. The id is the one of earlier versions, so the
     * importance the user chose stays.
     */
    const val ATTENTION = "attention"

    /** Other alerts: the alerts of family `informs_you` (a turn ended, a plan finished, a message of Koe's). Default importance. */
    const val TURNS = "turns"

    /**
     * «Modo voz»: the ongoing notification of the voice service, with its controls. Low: silent, no icon in
     * the status bar; it must never sound over the voice itself.
     */
    const val VOICE = "voice"

    fun ensure(context: Context) {
        val channels = listOf(
            channel(context, ATTENTION, NotificationManagerCompat.IMPORTANCE_HIGH, R.string.notice_waiting, R.string.notification_channel_attention_description, R.raw.notice_chime),
            channel(context, TURNS, NotificationManagerCompat.IMPORTANCE_DEFAULT, R.string.notice_other_channel, R.string.notification_channel_turns_description, R.raw.notice_soft),
            channel(context, VOICE, NotificationManagerCompat.IMPORTANCE_LOW, R.string.voice_mode, R.string.notification_channel_voice_description),
        )
        val manager = NotificationManagerCompat.from(context)
        manager.createNotificationChannelsCompat(channels)
    }

    // Channel URIs survive app upgrades. Use the resource name, never its build-dependent numeric ID.
    fun tone(context: Context, resource: Int): Uri =
        Uri.parse("android.resource://${context.packageName}/raw/${context.resources.getResourceEntryName(resource)}")

    private fun channel(context: Context, id: String, importance: Int, name: Int, description: Int, sound: Int? = null) =
        NotificationChannelCompat.Builder(id, importance)
            .setName(context.getString(name))
            .setDescription(context.getString(description))
            .apply {
                if (sound != null) {
                    setSound(tone(context, sound), AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_NOTIFICATION).build())
                }
            }
            .setShowBadge(id != VOICE)
            .build()
}
