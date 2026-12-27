// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.R
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.webkit.MimeTypeMap
import androidx.core.content.FileProvider
import java.io.File

/**
 * The app's own `FileProvider`, for «Abrir con…»: it shares only the viewer's copies (`res/xml/viewer_paths.xml`,
 * the cache's `viewer` folder, named by the provider's meta-data in the manifest), each read-only and for its own
 * `content://` URI to the app the user picks.
 */
class ViewerFileProvider : FileProvider() {
    companion object {
        /** The provider's authority: the application id's, as the manifest declares it. */
        fun authority(context: Context): String = "${context.packageName}.viewer"

        /** [copy] (a file in the viewer's copies) as the URI another app reads. */
        fun uriOf(context: Context, copy: File): Uri = getUriForFile(context, authority(context), copy)

        /**
         * «Abrir con…» on [copy]: the system's chooser for `ACTION_VIEW` of its type (by its extension,
         * `application/octet-stream` when unknown), the app chosen reading it only. False when no app on this device
         * opens that type (nothing is opened).
         */
        fun open(context: Context, copy: File): Boolean {
            val type = mimeTypeOf(copy.name) { MimeTypeMap.getSingleton().getMimeTypeFromExtension(it) }
            val view = Intent(Intent.ACTION_VIEW)
                .setDataAndType(uriOf(context, copy), type)
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            if (context.packageManager.queryIntentActivities(view, PackageManager.MATCH_DEFAULT_ONLY).isEmpty()) return false
            val chooser = Intent.createChooser(view, context.getString(R.string.files_open_with))
            if (context !is android.app.Activity) chooser.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            return try {
                context.startActivity(chooser)
                true
            } catch (e: ActivityNotFoundException) {
                false
            }
        }
    }
}
