// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.device

import ai.koecode.android.navigation.AppLink
import ai.koecode.android.navigation.intent
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri

/*
 * The Android side of [DeviceSystem.kt]'s interfaces, each a few lines over the system service it wraps.
 * [ai.koecode.android.notifications.DeviceNotifications] is the notifications' one.
 */

/** The system clipboard. */
class AndroidClipboard(private val context: Context) : Clipboard {
    override fun copy(text: String) {
        context.getSystemService(ClipboardManager::class.java)?.setPrimaryClip(ClipData.newPlainText(CLIP_LABEL, text))
    }

    private companion object {
        const val CLIP_LABEL = "KoeCode"
    }
}

/** [url] in the system browser (or the app that takes it), in a task of its own. */
fun browserIntent(url: String): Intent = Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)

/** The system browser, from the app's context (a new task). */
class AndroidBrowser(private val context: Context, private val logger: ConnectionLogger) : Browser {
    override fun open(url: String): Boolean = try {
        context.startActivity(browserIntent(url))
        true
    } catch (e: ActivityNotFoundException) {
        logger.log("device_open_url_failed", "error" to e.javaClass.simpleName)
        false
    }
}

/**
 * Opens a link in MainActivity as a notification's tap does ([AppLink.intent]): the navigation
 * takes it from there. Only in the foreground: from the background Android blocks it.
 */
class ActivityLinks(private val context: Context) : LinkOpener {
    override fun open(link: AppLink) {
        context.startActivity(link.intent(context))
    }
}
